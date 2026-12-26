/**
 * Transport-agnostic local multiplayer fake-room hub for `hearthroom game preview --players N`.
 * Wraps the lightweight local room simulator (`room-local.mjs`) so multiple browser tabs or
 * side-by-side iframes can share one simulated room.
 *
 * Each browser tab gets its own window (`accountPerson.window(...)`) so reloading a page
 * starts with `pending() === 'rejoin'` (requiring the card to call `join()`) and opening a
 * second tab for the same player replaces the old tab (`connection() === 'replaced'`).
 *
 * Dev-tool only: `inspect()` returns the exact room data/members/messages each player received
 * so card authors can verify hidden-information isolation locally.
 */

const ROOM_EVENTS = ['room:change', 'room:message', 'room:data', 'room:lead', 'room:end', 'room:ai'];
const MAX_RECENT_MESSAGES = 60;
const MAX_AI_CALLS = 40;
const DEFAULT_LIMITS = Object.freeze({
  capacity: null,
  spectators: null,
  textChars: null,
  messageBytes: null,
  keptMessages: null,
  keptBytes: null,
  valueBytes: null,
  dataBytes: null,
  dataKeys: null,
  nesting: null,
  changesPerWrite: null,
  perSecond: null,
  burst: null,
  leadPerSecond: null,
  leadBurst: null,
  maxExternalLinks: null,
  textPerWindow: null,
  textWindowMs: null,
  leadTextPerWindow: null,
  leadTextWindowMs: null,
  maxConsecutiveRepeat: null,
  repeatWindowMs: null,
});

/** Default zero-credit mock room AI for local multiplayer preview. */
function defaultMockRoomAi({ context, instance, step, retry, tool }) {
  if (tool) {
    return { toolCall: { name: tool, args: {} } };
  }
  const scope = instance ? `${context}/${instance}` : context;
  return {
    text: `[mock-ai:${scope}] ${step}${retry ? ` (retry:${retry})` : ''}`,
  };
}

const clone = (v) => (v === undefined ? v : JSON.parse(JSON.stringify(v)));

function serializeError(err) {
  return {
    code: err?.code || 'NETWORK',
    message: err?.message || String(err || 'error'),
    ...(err?.data ? { data: clone(err.data) } : {}),
  };
}

function readWindowSnapshot(winEntry) {
  const person = winEntry.person;
  const room = person.sdk.room;
  let info = null;
  let members = [];
  let connection = 'closed';
  let lead = { id: null, term: 0, self: false };
  let pending = null;
  let limits = { ...DEFAULT_LIMITS };
  let link = null;
  let roomAi = false;
  let aiStatus = 'off';
  let aiRunning = [];
  const data = {};
  const versions = {};

  try { pending = room.pending(); } catch { pending = null; }
  try { info = room.info(); } catch { info = null; }
  if (info) winEntry.visited = true;
  try { members = room.members(); } catch { members = []; }
  try { connection = room.connection(); } catch { connection = 'closed'; }
  try { limits = room.limits(); } catch { limits = { ...DEFAULT_LIMITS }; }
  try {
    const gotLead = room.lead.get();
    if (gotLead) lead = gotLead;
  } catch { lead = { id: null, term: 0, self: false }; }
  if (info) {
    try { link = room.link(); } catch { link = info.code; }
  }
  try { roomAi = Boolean(person.sdk.capabilities?.().roomAi); } catch { roomAi = false; }
  try { if (room.ai && typeof room.ai.status === 'function') aiStatus = room.ai.status(); } catch { aiStatus = 'off'; }
  try { if (room.ai && typeof room.ai.running === 'function') aiRunning = room.ai.running(); } catch { aiRunning = []; }

  if (info || winEntry.visited) {
    let keys = [];
    try {
      keys = typeof room.data?.keys === 'function' ? room.data.keys() : [];
    } catch {
      keys = [];
    }
    for (const k of keys) {
      try {
        const val = room.data.get(k);
        if (val !== undefined) {
          data[k] = val;
          versions[k] = room.data.version(k);
        }
      } catch { /* ignore unreadable key */ }
    }
  }

  return {
    pending,
    info,
    members,
    connection,
    lead,
    limits,
    link,
    visited: Boolean(winEntry.visited),
    roomAi,
    aiStatus,
    aiRunning: clone(aiRunning),
    data,
    versions,
    recentMessages: clone(winEntry.recentMessages),
  };
}

/**
 * Creates a shared local multiplayer room hub around `createLocalRooms`.
 */
export function createRoomHub(createLocalRooms, options = {}) {
  if (typeof createLocalRooms !== 'function') {
    throw new TypeError('createRoomHub requires createLocalRooms function');
  }

  let aiCalls = [];
  const makeEngine = () => {
    const baseAi = options.ai === false ? null : (typeof options.ai === 'function' ? options.ai : defaultMockRoomAi);
    const wrappedAi = baseAi
      ? async (req) => {
          aiCalls.push({
            context: req?.context ?? '',
            instance: req?.instance ?? '',
            step: req?.step ?? '',
            retry: req?.retry ?? null,
            at: Date.now() + clockOffsetMs,
          });
          if (aiCalls.length > MAX_AI_CALLS) aiCalls.splice(0, aiCalls.length - MAX_AI_CALLS);
          return await baseAi(req);
        }
      : undefined;
    return createLocalRooms({
      ...(Number.isFinite(options.now) ? { now: options.now } : {}),
      ...(wrappedAi ? { ai: wrappedAi } : {}),
    });
  };
  let rooms = makeEngine();
  let clockOffsetMs = 0;
  let version = 1;
  let portSeq = 0;
  const players = new Map();
  const controlPorts = new Set();
  const inFlightAborts = new Map();

  function safePost(port, msg) {
    try { port.postMessage(msg); } catch { /* port closed */ }
  }

  /** Pick the most representative window for control-panel display/actions. */
  function primaryWindow(slot) {
    let reconnecting = null;
    let latest = null;
    for (const winEntry of slot.windows.values()) {
      latest = winEntry;
      let conn = 'closed';
      try { conn = winEntry.person.sdk.room.connection(); } catch { conn = 'closed'; }
      if (conn === 'online') return winEntry;
      if (conn === 'reconnecting') reconnecting = winEntry;
    }
    return reconnecting || latest || slot.headlessWindow;
  }

  function activeRoomCodes() {
    const codes = new Set();
    for (const slot of players.values()) {
      for (const winEntry of [slot.headlessWindow, ...slot.windows.values()]) {
        const code = winEntry?.person?.sdk?.room?.info?.()?.code;
        if (code) codes.add(code);
      }
    }
    return [...codes];
  }

  function broadcastControlState() {
    if (controlPorts.size === 0) return;
    const summary = inspect();
    for (const port of [...controlPorts]) {
      safePost(port, { t: 'control:state', state: summary });
    }
  }

  function pushWindowState(winEntry, event = null, payload = null) {
    if (!winEntry.port) return;
    const snap = readWindowSnapshot(winEntry);
    safePost(winEntry.port, {
      t: event ? 'room:ev' : 'room:sync',
      event,
      payload,
      state: snap,
      clockOffsetMs,
    });
  }

  function syncPlayerWindows(slot) {
    for (const winEntry of slot.windows.values()) pushWindowState(winEntry);
  }

  function syncAllPlayers() {
    for (const slot of players.values()) syncPlayerWindows(slot);
  }

  function makeWindowEntry(slot, port, person, { spectator = false } = {}) {
    const winEntry = {
      slot,
      port,
      person,
      disconnected: false,
      visited: false,
      defaultSpectator: Boolean(spectator),
      recentMessages: [],
    };
    attachWindowListeners(winEntry, person);
    return winEntry;
  }

  function attachWindowListeners(winEntry, person) {
    for (const ev of ROOM_EVENTS) {
      person.sdk.on(ev, (payload) => {
        if (winEntry.person !== person) return;
        if (ev === 'room:message') {
          winEntry.recentMessages.push(clone(payload));
          if (winEntry.recentMessages.length > MAX_RECENT_MESSAGES) {
            winEntry.recentMessages.splice(0, winEntry.recentMessages.length - MAX_RECENT_MESSAGES);
          }
        } else if (ev === 'room:end') {
          winEntry.recentMessages = [];
          const info = person.sdk.room.info();
          if (!info && winEntry.slot.lastRoomCode) {
            // Check whether this account still has any active room via probe window
            const probe = winEntry.slot.accountPerson.window();
            if (probe.sdk.room.pending() !== 'rejoin') winEntry.slot.lastRoomCode = null;
          }
        }
        pushWindowState(winEntry, ev, clone(payload));
        broadcastControlState();
      });
    }
  }

  function createFreshPersonWindow(slot, invite) {
    // If this account is already in the same room (e.g. page reload with ?room=CODE still in URL),
    // omit `invite` so room-local.mjs yields pending() === 'rejoin' rather than 'invite'.
    const cleanInvite = invite ? String(invite).trim().toUpperCase() : null;
    if (cleanInvite && cleanInvite !== slot.lastRoomCode) {
      return slot.accountPerson.window({ invite: cleanInvite });
    }
    const win = slot.accountPerson.window();
    if (win.sdk.room.pending() === 'rejoin') return win;
    if (cleanInvite) return slot.accountPerson.window({ invite: cleanInvite });
    return win;
  }

  function ensurePlayer(playerId, { name, invite, spectator } = {}) {
    const id = String(playerId || '1');
    let slot = players.get(id);
    if (slot) {
      if (typeof spectator === 'boolean') slot.defaultSpectator = spectator;
      return slot;
    }
    const displayName = (name && String(name).trim()) || `P${id}`;
    const accountPerson = rooms.person(displayName);
    slot = {
      playerId: id,
      name: displayName,
      accountPerson,
      defaultSpectator: Boolean(spectator),
      lastRoomCode: null,
      mutedTargets: [],
      windows: new Map(),
      headlessWindow: null,
    };
    const headlessPerson = invite ? accountPerson.window({ invite }) : accountPerson.window();
    slot.headlessWindow = makeWindowEntry(slot, null, headlessPerson, { spectator });
    players.set(id, slot);
    broadcastControlState();
    return slot;
  }

  async function invokeMethod(winEntry, path, args = [], signal = null) {
    const room = winEntry.person.sdk.room;
    let target = room;
    let fn = null;
    const callArgs = [...args];

    if (path.startsWith('data.')) {
      target = room.data;
      fn = room.data?.[path.slice(5)];
    } else if (path.startsWith('lead.')) {
      target = room.lead;
      fn = room.lead?.[path.slice(5)];
    } else if (path.startsWith('ai.')) {
      target = room.ai;
      fn = room.ai?.[path.slice(3)];
    } else {
      fn = room[path];
    }
    if (typeof fn !== 'function') {
      const e = new Error(`Method not supported: ${path}`);
      e.code = 'NOT_SUPPORTED';
      throw e;
    }

    if (path === 'join') {
      const opts = callArgs[0] && typeof callArgs[0] === 'object' ? { ...callArgs[0] } : {};
      if (opts.spectator === undefined && winEntry.defaultSpectator) opts.spectator = true;
      callArgs[0] = opts;
    }
    if (path === 'ai.run' && signal) {
      const runOpts = callArgs[2] && typeof callArgs[2] === 'object' ? { ...callArgs[2], signal } : { signal };
      callArgs[2] = runOpts;
    }

    const result = await fn.apply(target, callArgs);

    if (path === 'create' || path === 'join' || path === 'next') {
      winEntry.visited = true;
      winEntry.disconnected = false;
      const code = room.info()?.code || result?.code || null;
      if (code) winEntry.slot.lastRoomCode = code;
    } else if (path === 'leave' || path === 'end') {
      const probe = winEntry.slot.accountPerson.window();
      if (probe.sdk.room.pending() !== 'rejoin') winEntry.slot.lastRoomCode = null;
    }
    return result;
  }

  async function settle() {
    await rooms.settle();
  }

  function inspect() {
    const list = [];
    for (const slot of players.values()) {
      const winEntry = primaryWindow(slot);
      const snap = readWindowSnapshot(winEntry);
      list.push({
        playerId: slot.playerId,
        name: slot.name,
        disconnected: Boolean(winEntry.disconnected || snap.connection === 'reconnecting'),
        connectedPorts: slot.windows.size,
        mutedTargets: [...slot.mutedTargets],
        ...snap,
      });
    }
    list.sort((a, b) => a.playerId.localeCompare(b.playerId, undefined, { numeric: true }));
    const codes = activeRoomCodes();
    return {
      devToolNotice: '開發工具：顯示每位玩家實際收到的資料（本機模擬，正式以私人試玩卡為準）',
      version,
      clockOffsetMs,
      now: Date.now() + clockOffsetMs,
      roomCodes: codes,
      roomAi: Boolean(rooms.ai),
      aiCalls: clone(aiCalls),
      players: list,
    };
  }

  function targetCodesFor(payload) {
    if (payload?.code) return [String(payload.code)];
    return activeRoomCodes();
  }

  async function controlAction(action, payload = {}) {
    switch (action) {
      case 'inspect':
        return inspect();
      case 'ensurePlayer': {
        const slot = ensurePlayer(payload.playerId, { name: payload.name, invite: payload.invite, spectator: payload.spectator });
        syncPlayerWindows(slot);
        return inspect();
      }
      case 'disconnect': {
        const slot = players.get(String(payload.playerId));
        const winEntry = slot && primaryWindow(slot);
        if (winEntry && !winEntry.disconnected && winEntry.person.sdk.room.connection() === 'online') {
          winEntry.disconnected = true;
          winEntry.person.disconnect();
          await rooms.settle();
          syncAllPlayers();
          broadcastControlState();
        }
        return inspect();
      }
      case 'connect': {
        const slot = players.get(String(payload.playerId));
        const winEntry = slot && primaryWindow(slot);
        if (winEntry && winEntry.disconnected) {
          winEntry.disconnected = false;
          winEntry.person.connect();
          await rooms.settle();
          syncAllPlayers();
          broadcastControlState();
        }
        return inspect();
      }
      case 'reload': {
        const slot = players.get(String(payload.playerId));
        const winEntry = slot && primaryWindow(slot);
        if (winEntry && typeof winEntry.person.reload === 'function') {
          const fresh = winEntry.person.reload();
          winEntry.person = fresh;
          winEntry.disconnected = false;
          winEntry.recentMessages = [];
          attachWindowListeners(winEntry, fresh);
          await rooms.settle();
          syncAllPlayers();
          broadcastControlState();
        }
        return inspect();
      }
      case 'passLead': {
        const targetSlot = players.get(String(payload.playerId));
        const targetWin = targetSlot && primaryWindow(targetSlot);
        const targetMemberId = targetWin?.person.sdk.room.info()?.self;
        if (!targetMemberId) {
          const e = new Error('Target player is not in a room');
          e.code = 'NOT_IN_ROOM';
          throw e;
        }
        const targetCode = targetWin.person.sdk.room.info()?.code;
        let actorWin = null;
        for (const s of players.values()) {
          for (const w of [s.headlessWindow, ...s.windows.values()]) {
            if (!w || w.disconnected) continue;
            const info = w.person.sdk.room.info();
            if (!info || info.code !== targetCode || w.person.sdk.room.connection() !== 'online') continue;
            if (w.person.sdk.room.lead.get()?.self) {
              actorWin = w;
              break;
            }
          }
          if (actorWin) break;
        }
        if (!actorWin) {
          const e = new Error('No online lead available to pass lead');
          e.code = 'CONFLICT';
          throw e;
        }
        await actorWin.person.sdk.room.lead.pass(targetMemberId);
        await rooms.settle();
        syncAllPlayers();
        broadcastControlState();
        return inspect();
      }
      case 'mute': {
        const viewer = players.get(String(payload.playerId));
        const targetIds = Array.isArray(payload.targets) ? payload.targets.map(String) : [];
        if (viewer) {
          viewer.mutedTargets = targetIds;
          const targetPersons = targetIds
            .map((id) => players.get(id)?.accountPerson)
            .filter(Boolean);
          primaryWindow(viewer).person.mute(targetPersons);
          await rooms.settle();
          syncPlayerWindows(viewer);
          broadcastControlState();
        }
        return inspect();
      }
      case 'advance': {
        const ms = Number(payload.ms);
        if (Number.isFinite(ms) && ms > 0) {
          clockOffsetMs += ms;
          rooms.advance(ms);
          await rooms.settle();
          for (const slot of players.values()) {
            for (const winEntry of slot.windows.values()) {
              safePost(winEntry.port, { t: 'room:clock', clockOffsetMs });
              pushWindowState(winEntry);
            }
          }
          broadcastControlState();
        }
        return inspect();
      }
      case 'endRoom': {
        const codes = new Set(targetCodesFor(payload));
        let endedAny = false;
        for (const slot of players.values()) {
          for (const w of [slot.headlessWindow, ...slot.windows.values()]) {
            const info = w?.person?.sdk?.room?.info?.();
            if (!info || !codes.has(info.code) || info.host !== info.self || w.person.sdk.room.connection() !== 'online') continue;
            await w.person.sdk.room.end();
            endedAny = true;
            codes.delete(info.code);
          }
        }
        if (!endedAny) {
          const e = new Error('No active room host available to end the room');
          e.code = 'NOT_IN_ROOM';
          throw e;
        }
        await rooms.settle();
        syncAllPlayers();
        broadcastControlState();
        return inspect();
      }
      case 'aiStatus': {
        const status = String(payload.status || 'ready');
        for (const code of targetCodesFor(payload)) rooms.ai.setStatus(code, status);
        await rooms.settle();
        syncAllPlayers();
        broadcastControlState();
        return inspect();
      }
      case 'aiPauseIdle': {
        for (const code of targetCodesFor(payload)) rooms.ai.setPaused(code, true);
        await rooms.settle();
        syncAllPlayers();
        broadcastControlState();
        return inspect();
      }
      case 'aiResume': {
        for (const code of targetCodesFor(payload)) rooms.ai.setPaused(code, false);
        await rooms.settle();
        syncAllPlayers();
        broadcastControlState();
        return inspect();
      }
      case 'aiFailNext': {
        const reason = String(payload.reason || 'upstream_error');
        for (const code of targetCodesFor(payload)) rooms.ai.setNext(code, { status: 'failed', reason });
        broadcastControlState();
        return inspect();
      }
      case 'aiSetNext': {
        for (const code of targetCodesFor(payload)) rooms.ai.setNext(code, payload.reply);
        broadcastControlState();
        return inspect();
      }
      case 'textRefuse': {
        const what = String(payload.what || payload.reason || 'words');
        const times = Number.isSafeInteger(Number(payload.times ?? payload.count))
          ? Math.max(1, Number(payload.times ?? payload.count))
          : 1;
        rooms.text.refuse(what, times);
        broadcastControlState();
        return inspect();
      }
      case 'reset': {
        const hadRoomByPort = new Set();
        for (const ac of inFlightAborts.values()) {
          try { ac.abort(); } catch { /* ignore */ }
        }
        inFlightAborts.clear();
        for (const slot of players.values()) {
          slot.mutedTargets = [];
          slot.lastRoomCode = null;
          for (const winEntry of slot.windows.values()) {
            if (winEntry.person.sdk.room.info()) hadRoomByPort.add(winEntry.port);
            try { winEntry.person.disconnect(); } catch { /* ignore */ }
          }
          try { slot.headlessWindow?.person?.disconnect(); } catch { /* ignore */ }
        }
        rooms = makeEngine();
        aiCalls = [];
        clockOffsetMs = 0;
        version += 1;
        for (const slot of players.values()) {
          slot.accountPerson = rooms.person(slot.name);
          slot.headlessWindow = makeWindowEntry(slot, null, slot.accountPerson.window(), { spectator: slot.defaultSpectator });
          for (const [port, oldWin] of slot.windows.entries()) {
            const freshWin = makeWindowEntry(slot, port, slot.accountPerson.window(), { spectator: oldWin.defaultSpectator });
            slot.windows.set(port, freshWin);
            if (hadRoomByPort.has(port)) {
              pushWindowState(freshWin, 'room:end', { reason: 'ended' });
            } else {
              pushWindowState(freshWin);
            }
          }
        }
        broadcastControlState();
        return inspect();
      }
      default: {
        const e = new Error(`Unknown control action: ${action}`);
        e.code = 'INVALID_ARGS';
        throw e;
      }
    }
  }

  function attachPort(port) {
    const portId = `p_${++portSeq}`;
    let boundWin = null;
    let isControl = false;

    const abortKey = (reqId) => `${portId}:${reqId}`;
    const abortPortCalls = () => {
      const prefix = `${portId}:`;
      for (const [k, ac] of [...inFlightAborts.entries()]) {
        if (!k.startsWith(prefix)) continue;
        inFlightAborts.delete(k);
        try { ac.abort(); } catch { /* ignore */ }
      }
    };

    const detachBound = () => {
      abortPortCalls();
      if (boundWin) {
        const winEntry = boundWin;
        const slot = winEntry.slot;
        boundWin = null;
        slot.windows.delete(port);
        // Only disconnect if this exact window is still the active online window (never disconnect when already replaced).
        if (!winEntry.disconnected && winEntry.person.sdk.room.connection() === 'online') {
          winEntry.disconnected = true;
          winEntry.person.disconnect();
          syncAllPlayers();
        }
        broadcastControlState();
      }
      if (isControl) {
        controlPorts.delete(port);
        isControl = false;
      }
    };

    const onMessage = async (event) => {
      const msg = event?.data ?? event;
      if (!msg || typeof msg !== 'object') return;

      if (msg.t === 'control:hello') {
        isControl = true;
        controlPorts.add(port);
        safePost(port, { t: 'control:state', state: inspect() });
        return;
      }

      if (msg.t === 'control:act') {
        try {
          const state = await controlAction(msg.action, msg.payload);
          safePost(port, { t: 'control:res', id: msg.id, ok: true, value: state });
        } catch (err) {
          safePost(port, { t: 'control:res', id: msg.id, ok: false, error: serializeError(err) });
        }
        return;
      }

      if (msg.t === 'player:hello') {
        if (boundWin) detachBound();
        const slot = ensurePlayer(msg.playerId, { name: msg.name, invite: msg.invite, spectator: msg.spectator });
        // Always open a fresh window per tab/page load so reload gets pending() === 'rejoin'
        // and a second tab replaces the previous tab on join().
        const freshPerson = createFreshPersonWindow(slot, msg.invite);
        const winEntry = makeWindowEntry(slot, port, freshPerson, { spectator: msg.spectator ?? slot.defaultSpectator });
        slot.windows.set(port, winEntry);
        boundWin = winEntry;
        pushWindowState(winEntry);
        broadcastControlState();
        return;
      }

      if (msg.t === 'player:bye') {
        detachBound();
        return;
      }

      if (msg.t === 'room:abort') {
        const key = abortKey(msg.id);
        const ac = inFlightAborts.get(key);
        if (ac) {
          inFlightAborts.delete(key);
          try { ac.abort(); } catch { /* ignore */ }
        }
        return;
      }

      if (msg.t === 'room:call') {
        const winEntry = boundWin;
        if (!winEntry) {
          safePost(port, {
            t: 'room:res',
            id: msg.id,
            ok: false,
            error: { code: 'NOT_IN_ROOM', message: 'player port not registered' },
          });
          return;
        }
        const key = abortKey(msg.id);
        const ac = msg.abortable ? new AbortController() : null;
        if (ac) inFlightAborts.set(key, ac);
        try {
          const value = await invokeMethod(winEntry, msg.path, msg.args || [], ac?.signal ?? null);
          const snap = readWindowSnapshot(winEntry);
          if (boundWin === winEntry) {
            safePost(port, { t: 'room:res', id: msg.id, ok: true, value: clone(value), state: snap, clockOffsetMs });
          }
          broadcastControlState();
        } catch (err) {
          const snap = readWindowSnapshot(winEntry);
          if (boundWin === winEntry) {
            safePost(port, { t: 'room:res', id: msg.id, ok: false, error: serializeError(err), state: snap, clockOffsetMs });
          }
        } finally {
          if (ac) inFlightAborts.delete(key);
        }
      }
    };

    if (typeof port.addEventListener === 'function') {
      port.addEventListener('message', onMessage);
      port.start?.();
    } else {
      port.onmessage = onMessage;
    }

    return detachBound;
  }

  return {
    attachPort,
    ensurePlayer,
    controlAction,
    inspect,
    settle,
    getPlayer: (playerId) => players.get(String(playerId)) ?? null,
  };
}
