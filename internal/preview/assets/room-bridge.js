/*
 * Local multiplayer room bridge for `hearthroom game preview --serve --players N`.
 * Loaded synchronously right after game-sdk.js ONLY when multiplayer preview is enabled.
 *
 * Connects to the same-origin SharedWorker and attaches `window.sdk.room` +
 * `capabilities().rooms = true` BEFORE any card `<script type="module">` runs.
 */
(function () {
  const cfg = window.__HR_GAME_PREVIEW_CONFIG__ || {};
  if (!cfg.multiplayer || typeof window.__HR_GAME_PREVIEW_ATTACH_ROOM__ !== 'function') return;

  const params = new URLSearchParams(location.search);
  const inviteCode = (params.get('room') || '').trim().toUpperCase() || null;
  const isSpectator = params.get('spectator') === '1';
  let playerId = (params.get('player') || '').trim();
  if (!playerId) {
    if (inviteCode) {
      const guestKey = 'hr-mp-guest-id:' + (cfg.cardKey || 'card');
      try {
        playerId = sessionStorage.getItem(guestKey) || ('g_' + Math.random().toString(36).slice(2, 7));
        sessionStorage.setItem(guestKey, playerId);
      } catch {
        playerId = 'g_' + Math.random().toString(36).slice(2, 7);
      }
    } else {
      playerId = '1';
    }
  }
  const playerName = (params.get('name') || (playerId.startsWith('g_') ? ('Guest_' + playerId.slice(2)) : (isSpectator ? 'Spec' + playerId : 'P' + playerId))).trim();
  const ROOM_KEY_RE = /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/;
  const hasOwn = (obj, k) => Object.prototype.hasOwnProperty.call(obj, k);
  const workerName = 'hr-mp-preview';

  function makeClientError(e) {
    const err = new Error((e && (e.message || e.code)) || 'NETWORK');
    err.code = (e && e.code) || 'NETWORK';
    if (e && e.data !== undefined) err.data = clone(e.data);
    return err;
  }

  function clone(v) {
    if (v === undefined) return undefined;
    return typeof structuredClone === 'function' ? structuredClone(v) : JSON.parse(JSON.stringify(v));
  }

  if (typeof SharedWorker !== 'function') {
    const msg = 'Local multiplayer preview requires SharedWorker support in this browser.';
    console.error('[game-preview] ' + msg);
    const fail = () => { throw makeClientError({ code: 'NOT_SUPPORTED', message: msg }); };
    const failAsync = () => Promise.reject(makeClientError({ code: 'NOT_SUPPORTED', message: msg }));
    window.__HR_GAME_PREVIEW_ATTACH_ROOM__({
      pending: fail, create: failAsync, join: failAsync, next: failAsync, info: fail,
      connection: fail, members: fail, limits: fail, now: fail, link: fail, open: failAsync,
      spectate: failAsync, leave: failAsync, update: failAsync, remove: failAsync, end: failAsync,
      send: failAsync, forward: failAsync, messages: failAsync,
      data: { get: fail, keys: fail, version: fail, set: failAsync, remove: failAsync, write: failAsync },
      lead: { get: fail, claim: failAsync, release: failAsync, pass: failAsync },
      ai: { status: fail, running: fail, paying: fail, run: failAsync, ask: failAsync },
    }, { rooms: false, roomAi: () => false });
    return;
  }

  let emitEvent = () => {};
  let reqSeq = 0;
  let clockOffsetMs = 0;
  const pendingCalls = new Map();

  let state = {
    pending: inviteCode ? 'invite' : null,
    info: null,
    members: [],
    connection: 'closed',
    lead: { id: null, term: 0, self: false },
    limits: {
      capacity: null, spectators: null, textChars: null, messageBytes: null,
      keptMessages: null, keptBytes: null, valueBytes: null, dataBytes: null,
      dataKeys: null, nesting: null, changesPerWrite: null,
      perSecond: null, burst: null, leadPerSecond: null, leadBurst: null,
      maxExternalLinks: null, textPerWindow: null, textWindowMs: null,
      leadTextPerWindow: null, leadTextWindowMs: null,
      maxConsecutiveRepeat: null, repeatWindowMs: null,
    },
    link: null,
    data: {},
    versions: {},
    visited: false,
    roomAi: false,
    aiStatus: 'off',
    aiRunning: [],
  };

  function applyMirror(nextState, nextClock) {
    if (typeof nextClock === 'number') clockOffsetMs = nextClock;
    if (!nextState) return;
    state = {
      ...state,
      pending: nextState.pending ?? null,
      info: nextState.info ?? null,
      members: Array.isArray(nextState.members) ? nextState.members : [],
      connection: nextState.connection ?? 'closed',
      lead: nextState.lead ?? { id: null, term: 0, self: false },
      limits: nextState.limits ?? state.limits,
      link: nextState.link ?? null,
      data: nextState.data ?? {},
      versions: nextState.versions ?? {},
      visited: Boolean(nextState.visited),
      roomAi: Boolean(nextState.roomAi),
      aiStatus: nextState.aiStatus ?? 'off',
      aiRunning: Array.isArray(nextState.aiRunning) ? nextState.aiRunning : [],
    };
  }

  function handleIncoming(msg) {
    if (!msg || typeof msg !== 'object') return;
    if (msg.t === 'room:clock') {
      if (typeof msg.clockOffsetMs === 'number') clockOffsetMs = msg.clockOffsetMs;
      return;
    }
    if (msg.t === 'room:sync') {
      applyMirror(msg.state, msg.clockOffsetMs);
      return;
    }
    if (msg.t === 'room:ev') {
      applyMirror(msg.state, msg.clockOffsetMs);
      if (msg.event) emitEvent(msg.event, clone(msg.payload));
      return;
    }
    if (msg.t === 'room:res') {
      applyMirror(msg.state, msg.clockOffsetMs);
      const p = pendingCalls.get(msg.id);
      if (!p) return;
      pendingCalls.delete(msg.id);
      if (msg.ok) p.resolve(clone(msg.value));
      else p.reject(makeClientError(msg.error));
    }
  }

  const worker = new SharedWorker(cfg.multiplayer.workerUrl || '/__hr_preview/room-worker.mjs', {
    type: 'module',
    name: workerName,
  });
  const port = worker.port;
  port.onmessage = (e) => handleIncoming(e.data);
  port.start();
  const sendToHub = (msg) => port.postMessage(msg);
  let sentBye = false;
  const byeHub = () => {
    if (sentBye) return;
    sentBye = true;
    try { port.postMessage({ t: 'player:bye' }); } catch {}
  };

  sendToHub({ t: 'player:hello', playerId, name: playerName, invite: inviteCode, spectator: isSpectator });
  window.addEventListener('pagehide', byeHub);
  window.addEventListener('beforeunload', byeHub);

  function call(path, args, opts) {
    const signal = opts && opts.signal ? opts.signal : null;
    if (signal && signal.aborted) {
      return Promise.reject(makeClientError({ code: 'INVALID_ARGS', message: 'signal is already aborted' }));
    }
    return new Promise((resolve, reject) => {
      const id = 'c_' + (++reqSeq);
      const onAbort = signal ? () => {
        try { sendToHub({ t: 'room:abort', id }); } catch {}
      } : null;
      const cleanup = () => {
        if (signal && onAbort) signal.removeEventListener('abort', onAbort);
      };
      if (signal && onAbort) signal.addEventListener('abort', onAbort, { once: true });
      pendingCalls.set(id, {
        resolve: (v) => { cleanup(); resolve(v); },
        reject: (e) => { cleanup(); reject(e); },
      });
      sendToHub({ t: 'room:call', id, path, args: args || [], abortable: Boolean(signal) });
    });
  }

  function requireVisited() {
    if (!state.visited) throw makeClientError({ code: 'NOT_IN_ROOM', message: 'NOT_IN_ROOM' });
  }

  function requireInRoom() {
    if (!state.info) throw makeClientError({ code: 'NOT_IN_ROOM', message: 'NOT_IN_ROOM' });
    return state.info;
  }

  function assertRoomKey(key) {
    if (typeof key !== 'string' || !ROOM_KEY_RE.test(key)) {
      throw makeClientError({ code: 'INVALID_ARGS', message: 'key must be 1-64 letters, digits, ".", "_" or "-", starting with a letter or digit' });
    }
    return key;
  }

  const roomApi = {
    pending: () => state.pending,
    create: (options) => call('create', [options]),
    join: (options) => {
      const opts = options && typeof options === 'object' ? { ...options } : {};
      if (opts.spectator === undefined && isSpectator) opts.spectator = true;
      return call('join', [opts]);
    },
    next: (options) => call('next', options === undefined ? [] : [options]),
    info: () => (state.info ? clone(state.info) : null),
    connection: () => state.connection,
    members: () => clone(state.members),
    limits: () => clone(state.limits),
    now: () => Date.now() + clockOffsetMs,
    link: () => {
      const info = requireInRoom();
      const u = new URL(location.origin + '/');
      u.searchParams.set('room', info.code);
      u.searchParams.set('theme', params.get('theme') || cfg.theme || 'dark');
      u.searchParams.set('lang', params.get('lang') || cfg.locale || 'zh-Hant');
      return u.toString();
    },
    open: (panel, memberId) => call('open', memberId === undefined ? [panel] : [panel, memberId]),
    spectate: (on) => call('spectate', [on]),
    leave: () => call('leave', []),
    update: (options) => call('update', [options]),
    remove: (memberId) => call('remove', [memberId]),
    end: () => call('end', []),
    send: (options) => call('send', [options]),
    forward: (seq, to) => call('forward', [seq, to]),
    messages: (options) => call('messages', options === undefined ? [] : [options]),
    data: {
      get: (key) => {
        requireVisited();
        const k = assertRoomKey(key);
        return hasOwn(state.data, k) ? clone(state.data[k]) : undefined;
      },
      keys: () => {
        requireVisited();
        return Object.keys(state.data).sort();
      },
      version: (key) => {
        requireVisited();
        const k = assertRoomKey(key);
        return hasOwn(state.versions, k) ? state.versions[k] : null;
      },
      set: (key, value, options) => call('data.set', options === undefined ? [key, value] : [key, value, options]),
      remove: (key, options) => call('data.remove', options === undefined ? [key] : [key, options]),
      write: (changes) => call('data.write', [changes]),
    },
    lead: {
      get: () => {
        requireInRoom();
        return clone(state.lead);
      },
      claim: () => call('lead.claim', []),
      release: () => call('lead.release', []),
      pass: (memberId) => call('lead.pass', [memberId]),
    },
    ai: {
      status: () => state.aiStatus,
      running: () => clone(state.aiRunning),
      paying: () => false,
      run: (context, vars, options) => {
        const opts = options && typeof options === 'object' ? { ...options } : {};
        const signal = opts.signal || null;
        delete opts.signal;
        return call('ai.run', [context, vars, opts], { signal });
      },
      ask: () => Promise.reject(makeClientError({ code: 'NOT_SUPPORTED', message: 'room.ai.ask is not simulated in local preview' })),
    },
  };

  emitEvent = window.__HR_GAME_PREVIEW_ATTACH_ROOM__(roomApi, { roomAi: () => Boolean(state.roomAi) });
})();
