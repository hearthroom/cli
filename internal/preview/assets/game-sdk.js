/*
 * Synthetic Hearthroom game-card SDK for local offline preview (`hearthroom game preview`).
 *
 * Follows the existing demo-card qa/server + smoke.html pattern while faithfully
 * enforcing the platform behaviors documented in sandbox-contract.json:
 * - archive.save / open / start / fork close the open stage (emitting `stage:close`),
 *   switch conversation (`conversation:switch`), and emit a revision-less `reset`
 *   followed by a revision-bearing `reset` on `history.onChange`. `rename` does not switch.
 * - Only one archive write runs at a time; concurrent calls reject immediately with `BUSY`
 *   and still count toward the `archive.write` 10/min rate limit.
 * - On page load, `history.capabilities()` starts with `{ available: false, reason: 'no_conversation' }`
 *   until the initial `reset` arrives on `history.onChange`.
 * - `sdk.channel` keeps one event stream per conversation; a context whose history is
 *   `{ from: 'channel' }` is sent the events it may see since its previous call, then `vars`.
 *   Moving the stream back with `main`, and the total event cap, are not simulated.
 * - AI calls (`sdk.context.run`, `sdk.context.quote*`, `sdk.batch.*`, `sdk.message.send`)
 *   return deterministic local mock responses at 0 credits.
 * - `sdk.save` keeps a version per key. A write that carries `ifVersion` is refused with
 *   `OUTDATED` when the key has another version, which includes a write without it.
 * - `sdk.workshop.dlc` lists sample author DLC (or preview/game-dlc.json) and enforces the
 *   click, `beforeReload` and reload rules. State lives in sessionStorage across reloads.
 */
(function () {
  const cfg = window.__HR_GAME_PREVIEW_CONFIG__ || {};
  const params = new URLSearchParams(location.search);
  const mode = params.get('mode') || cfg.mode || 'normal';
  const locale = params.get('lang') || params.get('locale') || cfg.locale || 'zh-Hant';
  const initialTheme = params.get('theme') || cfg.theme || 'dark';
  const historyReadyMs = numberParam('historyReadyMs', cfg.historyReadyMs ?? 30);
  const archiveDelayMs = numberParam('archiveDelayMs', cfg.archiveDelayMs ?? 10);
  const switchResetDelayMs = numberParam('switchResetDelayMs', cfg.switchResetDelayMs ?? 20);

  function numberParam(name, fallback) {
    const raw = params.get(name);
    if (raw == null || raw === '') return fallback;
    const n = Number(raw);
    return Number.isFinite(n) && n >= 0 ? n : fallback;
  }

  function clone(v) {
    if (v === undefined) return undefined;
    return typeof structuredClone === 'function' ? structuredClone(v) : JSON.parse(JSON.stringify(v));
  }

  function sdkError(code, message, data) {
    const err = new Error(message || code);
    err.code = code;
    if (data !== undefined) err.data = data;
    return err;
  }

  function utf8Bytes(str) {
    return new TextEncoder().encode(String(str)).length;
  }

  const rootEl = document.querySelector('[data-chat="root"]');
  const stageEl = document.getElementById('stage');
  const inputEl = document.querySelector('[data-chat="input"]');
  const composerEl = document.querySelector('[data-chat="composer"]');
  const bootTime = Date.now();
  let mpPlayerId = '';
  if (cfg.multiplayer) {
    mpPlayerId = (params.get('player') || '').trim();
    if (!mpPlayerId) {
      if ((params.get('room') || '').trim()) {
        const guestKey = 'hr-mp-guest-id:' + (cfg.cardKey || 'card');
        try {
          mpPlayerId = sessionStorage.getItem(guestKey) || ('g_' + Math.random().toString(36).slice(2, 7));
          sessionStorage.setItem(guestKey, mpPlayerId);
        } catch {
          mpPlayerId = 'g_' + Math.random().toString(36).slice(2, 7);
        }
      } else {
        mpPlayerId = '1';
      }
    }
  }
  const mpPlayerName = cfg.multiplayer
    ? ((params.get('name') || (mpPlayerId.startsWith('g_') ? ('Guest_' + mpPlayerId.slice(2)) : ('P' + mpPlayerId))).trim())
    : '';
  const storagePrefix = cfg.multiplayer
    ? ('hr-game-preview:' + (cfg.cardKey || 'card') + ':p' + mpPlayerId + ':')
    : ('hr-game-preview:' + (cfg.cardKey || 'card') + ':');

  function loadStorage(name, fallback) {
    try {
      const raw = sessionStorage.getItem(storagePrefix + name);
      return raw ? JSON.parse(raw) : fallback;
    } catch {
      return fallback;
    }
  }

  function persistStorage(name, value) {
    try {
      sessionStorage.setItem(storagePrefix + name, JSON.stringify(value));
    } catch {
      /* ignore quota / privacy errors in headless or private contexts */
    }
  }

  // Event bus: sdk.on returns unsubscribe; handler errors are isolated.
  const listeners = new Map();
  function emit(event, payload) {
    const set = listeners.get(event);
    if (!set) return;
    for (const fn of [...set]) {
      try {
        fn(payload);
      } catch (err) {
        console.error('[game-preview] event handler error for ' + event, err);
      }
    }
  }

  // Per-conversation save storage (enforces keyPattern, maxKeys=10, and 1 MiB across all keys;
  // one key may use all of it).
  const SAVE_KEY_RE = /^[A-Za-z0-9_-]{1,64}$/;
  const SAVE_MAX_KEYS = 10;
  const SAVE_MAX_VALUE_BYTES = 1048576;
  const SAVE_MAX_TOTAL_BYTES = 1048576;
  const persistedSaves = loadStorage('saves', {});
  function saveBucket(convId) {
    if (!persistedSaves[convId] || typeof persistedSaves[convId] !== 'object') {
      persistedSaves[convId] = {};
    }
    return persistedSaves[convId];
  }
  // Every write gives the key a new version. The page knows the versions it loaded
  // and those of its own writes with ifVersion, as on the play page.
  const saveGuard = mode !== 'missing' && params.get('saveGuard') !== 'off';
  const SAVE_VERSION_RE = /^[A-Za-z0-9_-]{1,64}$/;
  const persistedVersions = loadStorage('save-versions', {});
  const knownVersions = {};
  const newVersion = () => Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, '0')).join('');
  function saveVersions(convId) {
    const versions = (persistedVersions[convId] ||= {});
    for (const key of Object.keys(saveBucket(convId))) versions[key] ||= newVersion();
    knownVersions[convId] ||= { ...versions };
    return { versions, known: knownVersions[convId] };
  }
  function requireSaveGuard() {
    if (!saveGuard) throw sdkError('NOT_SUPPORTED', 'saves cannot carry a version here; check sdk.capabilities().saveGuard');
  }
  // Checks ifVersion before anything is written; returns whether it was given.
  function checkSaveVersion(key, options) {
    if (!options || typeof options !== 'object' || !('ifVersion' in options)) return false;
    const { ifVersion } = options;
    if (ifVersion !== null && !(typeof ifVersion === 'string' && SAVE_VERSION_RE.test(ifVersion))) {
      throw sdkError('INVALID_ARGS', 'ifVersion must be null or a value from save.version()');
    }
    requireSaveGuard();
    const { versions } = saveVersions(currentConvId);
    if ((versions[key] ?? null) !== ifVersion) {
      knownVersions[currentConvId] = { ...versions };
      throw sdkError('OUTDATED', 'this save was written elsewhere since; save.get, save.keys and save.version are up to date');
    }
    return true;
  }
  function setSaveVersion(key, version, checked) {
    const { versions, known } = saveVersions(currentConvId);
    for (const at of checked ? [versions, known] : [versions]) {
      if (version) at[key] = version;
      else delete at[key];
    }
  }
  function flushSaves() {
    persistStorage('saves', persistedSaves);
    persistStorage('save-versions', persistedVersions);
  }

  // Archives & conversation state.
  const ARCHIVE_LIMIT = 20;
  const ARCHIVE_RATE_COUNT = 10;
  const ARCHIVE_RATE_WINDOW_MS = 60000;
  const archiveState = loadStorage('archives', null) || {
    nextId: 2,
    currentId: 'local-1',
    items: [
      {
        id: 'local-1',
        title: '',
        isCurrent: true,
        messageCount: 0,
        lastMessage: '',
        createTime: bootTime,
        lastUpdateTime: bootTime,
      },
    ],
  };
  let currentConvId = archiveState.currentId || 'local-1';
  let archiveBusy = false;
  const archiveWriteTimestamps = [];

  function flushArchives() {
    archiveState.currentId = currentConvId;
    persistStorage('archives', archiveState);
  }

  function recordArchiveWriteAndCheck() {
    const now = Date.now();
    while (archiveWriteTimestamps.length > 0 && now - archiveWriteTimestamps[0] >= ARCHIVE_RATE_WINDOW_MS) {
      archiveWriteTimestamps.shift();
    }
    // Platform rule: check rate limit before pushing so RATE_LIMITED does not
    // poison the window, but push before checking BUSY so BUSY rejections count toward 10/min.
    if (archiveWriteTimestamps.length >= ARCHIVE_RATE_COUNT) {
      throw sdkError('RATE_LIMITED', 'Archive write rate limit exceeded (10/min)', { retryAfter: 60 });
    }
    archiveWriteTimestamps.push(now);
    if (archiveBusy) {
      throw sdkError('BUSY', 'Another archive action is already running');
    }
  }

  // History state: starts unavailable ('no_conversation') on page load until initial reset.
  const historyListeners = new Set();
  const histories = loadStorage('histories', {});
  function convMessages(convId) {
    if (!Array.isArray(histories[convId])) histories[convId] = [];
    return histories[convId];
  }
  function flushHistories() {
    persistStorage('histories', histories);
  }
  let historyAvailable = false;
  let historyReason = 'no_conversation';
  let historyRevision = 1;

  function emitHistory(event) {
    for (const fn of [...historyListeners]) {
      try {
        fn(clone(event));
      } catch (err) {
        console.error('[game-preview] history.onChange handler error', err);
      }
    }
  }

  function settleInitialHistory() {
    if (historyAvailable) return;
    historyAvailable = true;
    historyReason = null;
    emitHistory({
      conversationKey: currentConvId,
      previousRevision: null,
      revision: String(historyRevision),
      kind: 'reset',
      changes: [],
      part: 1,
      final: true,
    });
  }

  let initialHistoryTimer = setTimeout(settleInitialHistory, historyReadyMs === 0 ? 0 : historyReadyMs);

  // Stage state.
  let stageOpen = false;
  let stageMode = 'closed';
  function closeStageFromPlatform() {
    if (!stageOpen) return;
    stageOpen = false;
    stageMode = 'closed';
    if (stageEl) {
      stageEl.hidden = true;
      stageEl.setAttribute('data-stage', 'closed');
    }
    emit('stage:close');
  }

  function switchConversation(nextId) {
    if (initialHistoryTimer != null) {
      clearTimeout(initialHistoryTimer);
      initialHistoryTimer = null;
    }
    const prevId = currentConvId;
    const prevRev = historyAvailable ? String(historyRevision) : null;
    // Step 1: revision-less reset marks history temporarily unavailable.
    historyAvailable = false;
    historyReason = 'no_conversation';
    emitHistory({
      conversationKey: prevId,
      previousRevision: prevRev,
      revision: null,
      kind: 'reset',
      changes: [],
      part: 1,
      final: true,
    });
    // Step 2: platform closes the open author stage before emitting conversation:switch.
    closeStageFromPlatform();
    // Step 3: update active conversation and notify listeners.
    currentConvId = nextId;
    for (const item of archiveState.items) {
      item.isCurrent = item.id === nextId;
    }
    flushArchives();
    emit('conversation:switch', { conversationId: nextId });
    // Step 4: after the switch settles, emit the revision-bearing reset.
    const targetId = nextId;
    setTimeout(() => {
      if (currentConvId !== targetId) return;
      historyRevision += 1;
      historyAvailable = true;
      historyReason = null;
      emitHistory({
        conversationKey: targetId,
        previousRevision: null,
        revision: String(historyRevision),
        kind: 'reset',
        changes: [],
        part: 1,
        final: true,
      });
    }, switchResetDelayMs);
  }

  async function runArchiveAction(fn) {
    recordArchiveWriteAndCheck();
    archiveBusy = true;
    try {
      if (archiveDelayMs > 0) {
        await new Promise((r) => setTimeout(r, archiveDelayMs));
      } else {
        await Promise.resolve();
      }
      return await fn();
    } finally {
      archiveBusy = false;
    }
  }

  // Fake AI / context state (0 credits).
  const calls = [];
  const contextTranscripts = loadStorage('contexts', {});
  const contextModels = new Map();
  const fakeModels = [
    {
      id: 'preview-fast',
      name: 'Preview Fast (Local Mock)',
      cost: 'low',
      capabilities: { tools: 'supported', forcedTools: 'supported', jsonSchema: 'supported', imageInput: 'supported' },
    },
    {
      id: 'preview-pro',
      name: 'Preview Pro (Local Mock)',
      cost: 'medium',
      capabilities: { tools: 'supported', forcedTools: 'supported', jsonSchema: 'supported', imageInput: 'supported' },
    },
  ];
  const toolSchemas = cfg.toolSchemas || {};
  const customReplies = cfg.replies || {};
  const replyCursor = new Map();

  // turn: how many times this tool was answered before. Lists and bounded integers take the
  // next value each time, so a card that refuses a choice gets another when it asks again.
  function synthesizeFromSchema(schema, turn, depth = 0) {
    if (!schema || typeof schema !== 'object' || depth > 5) return {};
    if (Object.prototype.hasOwnProperty.call(schema, 'const')) return clone(schema.const);
    if (Array.isArray(schema.enum) && schema.enum.length > 0) return clone(schema.enum[turn % schema.enum.length]);
    if (Object.prototype.hasOwnProperty.call(schema, 'default')) return clone(schema.default);
    const type = Array.isArray(schema.type) ? schema.type[0] : schema.type;
    switch (type) {
      case 'object': {
        const out = {};
        const props = schema.properties || {};
        const req = new Set(Array.isArray(schema.required) ? schema.required : Object.keys(props));
        for (const [k, v] of Object.entries(props)) {
          if (req.has(k)) out[k] = synthesizeFromSchema(v, turn, depth + 1);
        }
        return out;
      }
      case 'array': {
        const minItems = typeof schema.minItems === 'number' ? Math.max(0, Math.min(schema.minItems, 3)) : 0;
        const arr = [];
        for (let i = 0; i < minItems; i++) arr.push(synthesizeFromSchema(schema.items || {}, turn, depth + 1));
        return arr;
      }
      case 'integer': {
        const lo = typeof schema.minimum === 'number' ? Math.ceil(schema.minimum) : 1;
        const hi = typeof schema.maximum === 'number' ? Math.floor(schema.maximum) : lo;
        return hi < lo ? lo : lo + (turn % (hi - lo + 1));
      }
      case 'number': {
        const lo = typeof schema.minimum === 'number' ? schema.minimum : 1;
        return lo;
      }
      case 'boolean':
        return true;
      case 'string': {
        const base = 'preview';
        const minLen = typeof schema.minLength === 'number' ? schema.minLength : 0;
        const maxLen = typeof schema.maxLength === 'number' ? schema.maxLength : 200;
        let s = base;
        while (s.length < minLen) s += ' ' + base;
        return s.slice(0, Math.max(minLen, maxLen));
      }
      case 'null':
        return null;
      default:
        if (schema.properties) return synthesizeFromSchema({ ...schema, type: 'object' }, turn, depth + 1);
        return {};
    }
  }

  function pickCustomReply(contextId, toolName) {
    const keys = [];
    if (contextId && toolName) keys.push(contextId + ':' + toolName);
    if (toolName) keys.push(toolName);
    if (contextId) keys.push(contextId);
    keys.push('*');
    for (const k of keys) {
      if (!Object.prototype.hasOwnProperty.call(customReplies, k)) continue;
      const val = customReplies[k];
      if (Array.isArray(val) && val.length > 0) {
        const idx = replyCursor.get(k) || 0;
        replyCursor.set(k, idx + 1);
        return clone(val[Math.min(idx, val.length - 1)]);
      }
      return clone(val);
    }
    return null;
  }

  function scopeKey(contextId, instance, source) {
    return JSON.stringify([currentConvId, contextId || '', instance || '', source || 'card']);
  }

  function flushContexts() {
    persistStorage('contexts', contextTranscripts);
  }

  // The card's shared event stream. A position is the last event reached: its seq, or a
  // negative number for the start of a game. Each links to the one before it, so writing
  // after a restore starts a branch and leaves the other positions as they were.
  const contextsOn = mode !== 'no-contexts' && mode !== 'missing';
  const channelHistories = cfg.channelHistories || {};
  const CHANNEL_CHECKPOINTS = 16;
  const NAME_RE = /^[A-Za-z0-9_-]{1,64}$/;
  const SOURCE_RE = /^[A-Za-z0-9_.:-]{1,128}$/;
  const channelState = loadStorage('channels', { nextToken: 1, streams: {} });

  function flushChannels() {
    persistStorage('channels', channelState);
  }

  function channelStream() {
    return (channelState.streams[currentConvId] ??= { head: null, nextSeq: 1, nextGame: -1, before: {}, events: {}, checkpoints: [] });
  }

  function channelPosition(stream) {
    if (stream.head === null) {
      stream.head = stream.nextGame--;
      stream.before[stream.head] = null;
    }
    return stream.head;
  }

  function channelTimeline(stream) {
    const out = new Set();
    for (let at = stream.head; at !== null; at = stream.before[at]) out.add(at);
    return out;
  }

  // Vars as the platform writes them: keys sorted, <, > and & escaped.
  function varsText(vars) {
    const write = (v) => {
      if (Array.isArray(v)) return '[' + v.map(write).join(',') + ']';
      if (!v || typeof v !== 'object') return JSON.stringify(v);
      return '{' + Object.keys(v).sort().map((k) => JSON.stringify(k) + ':' + write(v[k])).join(',') + '}';
    };
    return write(JSON.parse(JSON.stringify(vars))).replace(/[<>&\u2028\u2029]/g, (c) => '\\u' + c.charCodeAt(0).toString(16).padStart(4, '0'));
  }

  // The last position a context has answered from. A call that did not complete, or was
  // blank with an invalid tool call, is no history: the next one is sent its events again.
  function channelAnswered(stream, entries) {
    const timeline = channelTimeline(stream);
    const answers = entries.filter(
      (e) => e.role === 'assistant' && e.channel && timeline.has(e.channel.to) && e.status === 'complete' && (e.content.trim() || e.toolCall?.valid !== false)
    );
    return Math.max(0, ...answers.map((e) => e.channel.to));
  }

  // What a seat was sent by one call: the visible events in (after, to], then vars.
  function channelTurn(stream, history, { after, to }, vars) {
    const { audience, kinds } = history.select;
    const seen = [...channelTimeline(stream)]
      .filter((seq) => seq > 0)
      .sort((a, b) => a - b)
      .map((seq) => stream.events[seq])
      .filter((e) => e.audience.some((tag) => audience.includes(tag)) && (!kinds?.length || kinds.includes(e.kind)));
    const marker = history.fold?.marker;
    const markers = marker ? seen.filter((e) => e.kind === marker) : [];
    const events = seen
      .filter((e) => e.seq > after && e.seq <= to)
      .filter((e) => e.kind === marker || !markers.some((m) => m.seq > e.seq && e.audience.every((tag) => m.audience.includes(tag))))
      .map((e) =>
        history.render
          .replaceAll('{{speaker}}', () => e.speaker || '')
          .replaceAll('{{kind}}', () => e.kind)
          .replaceAll('{{text}}', () => e.text)
      )
      .join('\n');
    const input = varsText(vars);
    if (!events) return input;
    return input === '{}' ? events : events + '\n\n' + input;
  }

  function isPlainObject(v) {
    if (!v || typeof v !== 'object') return false;
    const proto = Object.getPrototypeOf(v);
    return proto === Object.prototype || proto === null;
  }

  function checkArg(ok, message) {
    if (!ok) throw sdkError('INVALID_ARGS', message);
  }

  function checkOptions(options, allowed) {
    if (options == null) return {};
    checkArg(isPlainObject(options), 'options must be an object');
    for (const key of Object.keys(options)) checkArg(allowed.includes(key), 'unknown option "' + key + '"');
    const { source } = options;
    checkArg(!source || (typeof source === 'string' && SOURCE_RE.test(source)), 'source must be "card" or a workshopId');
    return options;
  }

  // The preview has no DLC, so the card is the only source.
  function checkCardSource({ source }) {
    if (source && source !== 'card') throw sdkError('CONTEXT_UNAVAILABLE', 'The preview has no DLC');
  }

  function checkChannel() {
    if (!contextsOn) throw sdkError('NOT_SUPPORTED', 'Contexts are disabled in this preview mode');
  }

  function channelEvent(e) {
    checkArg(isPlainObject(e), 'each event must be { kind, audience, text, speaker?, meta? }');
    const { kind, audience, text, speaker, meta } = e;
    checkArg(typeof kind === 'string' && /^[A-Za-z0-9_-]{1,48}$/.test(kind), 'kind must be 1-48 letters, digits, "_" or "-"');
    checkArg(
      Array.isArray(audience) && audience.length >= 1 && audience.length <= 16 && audience.every((tag) => typeof tag === 'string' && NAME_RE.test(tag)),
      'audience must be 1-16 tags of letters, digits, "_" or "-"'
    );
    checkArg(typeof text === 'string' && utf8Bytes(text) <= 2048 && !text.includes('\0'), 'text must be a string of at most 2048 bytes without NUL');
    checkArg(
      speaker == null || (typeof speaker === 'string' && [...speaker].length <= 64 && !speaker.includes('\0')),
      'speaker must be a string of at most 64 characters without NUL'
    );
    let metaJSON = '{}';
    if (meta != null) {
      try {
        metaJSON = isPlainObject(meta) ? JSON.stringify(meta) : '';
      } catch {
        metaJSON = '';
      }
      checkArg(metaJSON && utf8Bytes(metaJSON) <= 512 && !metaJSON.includes('\\u0000'), 'meta must be a plain object of at most 512 bytes as JSON, without NUL');
    }
    // Only the script reads meta, and nothing hands it back.
    return { kind, audience: [...new Set(audience)], text, speaker: speaker || '' };
  }

  function checkpointIndex(stream, token) {
    const index = stream.checkpoints.findIndex((c) => c.token === token);
    if (index < 0) throw sdkError('CONTEXT_UNAVAILABLE', 'No such checkpoint in this conversation');
    return index;
  }

  const zeroQuote = { expectedCharge: 0, maxCharge: 0, expiresAt: '2099-12-31T12:00:00Z' };
  let batchSeq = 0;
  let messageSeq = 0;
  let composerVisible = true;
  const cacheStore = new Map();
  let cardState = clone(cfg.variables || {});
  const sharedStore = new Map();

  function setTheme(theme) {
    const t = theme === 'light' ? 'light' : 'dark';
    document.documentElement.setAttribute('data-theme', t);
    if (rootEl) rootEl.setAttribute('data-theme', t);
    emit('theme:change');
  }

  // Author DLC: three samples cover "off", "on" and "needs confirmation".
  const sampleDLC = [
    { workshopId: '00000000-0000-4000-8000-000000000001', name: 'Sample DLC (off)', summary: 'Not enabled yet.', kinds: ['lore', 'display'], residentChars: 320, enabled: false },
    { workshopId: '00000000-0000-4000-8000-000000000002', name: 'Sample DLC (on)', summary: 'Already enabled.', kinds: ['lore', 'display'], residentChars: 280, enabled: true },
    { workshopId: '00000000-0000-4000-8000-000000000003', name: 'Sample DLC (confirm)', summary: 'Asks the player to confirm.', kinds: ['lore'], rating: 'R', enabled: false, needsConfirmation: true },
  ];
  const dlcOff = mode === 'missing' || params.get('dlc') === 'off';
  const dlcBeforeStart = params.get('dlc') === 'before-start';
  const dlcState = loadStorage('dlc', {});
  const dlcOnPage = {};
  let dlcBusy = false;
  function dlcRows() {
    return (Array.isArray(cfg.dlc) ? cfg.dlc : sampleDLC).map((row) => {
      const saved = dlcState[row.workshopId] || {};
      const page = dlcBeforeStart ? '' : currentConvId;
      const kinds = Array.isArray(row.kinds) ? row.kinds : ['lore', 'display'];
      const enabled = saved.chats?.[page] ?? row.enabled === true;
      const enabledForNew = saved.enabledForNew ?? (row.enabledForNew ?? row.enabled === true);
      const needsConfirmation = row.needsConfirmation === true && !saved.confirmed;
      const on = dlcBeforeStart ? enabledForNew : enabled;
      const loadedKey = JSON.stringify([page, row.workshopId]);
      if (!(loadedKey in dlcOnPage)) dlcOnPage[loadedKey] = on;
      const text = (value) => (needsConfirmation ? '' : value || '');
      return {
        workshopId: row.workshopId, name: text(row.name), summary: text(row.summary), coverUrl: text(row.coverUrl), rating: text(row.rating || 'G'),
        version: row.version || 1, kinds, residentChars: row.residentChars || 0,
        enabled: dlcBeforeStart ? null : enabled, enabledForNew,
        loaded: !kinds.includes('display') || dlcOnPage[loadedKey],
        defaultAttached: row.defaultAttached === true, needsConfirmation,
      };
    });
  }
  async function dlcSave(beforeReload) {
    if (typeof beforeReload !== 'function') return false;
    let timer;
    try {
      return await Promise.race([
        Promise.resolve().then(beforeReload).then(() => true),
        new Promise((resolve) => { timer = setTimeout(() => resolve(false), 5000); }),
      ]);
    } catch {
      return false;
    } finally {
      clearTimeout(timer);
    }
  }
  const dlcApi = {
    async list() {
      if (dlcOff) throw sdkError('HOST_DENIED');
      return { items: dlcRows(), canChange: true };
    },
    async set(workshopId, enabled, options) {
      if (dlcOff) throw sdkError('HOST_DENIED');
      const save = options?.beforeReload;
      const isId = typeof workshopId === 'string' && /^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/i.test(workshopId);
      if (!isId || typeof enabled !== 'boolean' || (save !== undefined && typeof save !== 'function')) {
        throw sdkError('INVALID_ARGS', 'use set(workshopId, true or false, { beforeReload? })');
      }
      if (navigator.userActivation?.isActive !== true) throw sdkError('UNAUTHORIZED', 'Call set() from a player click', { reason: 'gesture' });
      if (dlcBusy) throw sdkError('BUSY', '', { reason: 'set' });
      const row = dlcRows().find((item) => item.workshopId === workshopId);
      if (!row) throw sdkError('HOST_DENIED');
      calls.push(['workshop.dlc.set', workshopId, enabled]);
      if (enabled && row.needsConfirmation && params.get('dlcConfirm') === 'deny') throw sdkError('UNAUTHORIZED', '', { reason: 'adult' });
      if (!enabled && dlcBeforeStart && row.defaultAttached) throw sdkError('HOST_DENIED', '', { reason: 'default' });
      dlcBusy = true;
      let reload = false;
      const startedIn = currentConvId;
      try {
        const changed = (dlcBeforeStart ? row.enabledForNew : row.enabled) !== enabled;
        const display = row.kinds.includes('display') && changed;
        if (display && !(await dlcSave(options?.beforeReload))) throw sdkError('HOST_DENIED', '', { reason: 'reload' });
        if (startedIn !== currentConvId) throw sdkError('HOST_DENIED');
        const saved = dlcState[workshopId] || {};
        const where = dlcBeforeStart ? { enabledForNew: enabled } : { chats: { ...saved.chats, [currentConvId]: enabled } };
        dlcState[workshopId] = { ...saved, ...where, confirmed: saved.confirmed || enabled };
        persistStorage('dlc', dlcState);
        reload = display;
        if (reload) setTimeout(() => location.reload(), 60);
        return {
          items: dlcRows(),
          applied: {
            display: display ? 'reload' : 'none',
            lore: changed && row.kinds.includes('lore') ? 'next_send' : 'none',
            opening: changed && dlcBeforeStart && row.kinds.includes('opening') ? 'next_start' : 'none',
          },
        };
      } finally {
        dlcBusy = reload;
      }
    },
  };

  // The multiplayer preview attaches a local room; the single-player one has none.
  let roomAttached = false;
  let roomAiCheck = () => false;
  // Without a room every call answers NOT_SUPPORTED, as on a host without them.
  function noRoom() {
    const refuse = () => { throw sdkError('NOT_SUPPORTED', 'rooms are not available here'); };
    const later = async () => refuse();
    return {
      ...Object.fromEntries(['link', 'pending', 'info', 'members', 'connection', 'now', 'limits'].map((name) => [name, refuse])),
      ...Object.fromEntries(['create', 'join', 'open', 'next', 'spectate', 'leave', 'update', 'remove', 'end', 'send', 'forward', 'messages'].map((name) => [name, later])),
      data: { get: refuse, keys: refuse, version: refuse, set: later, remove: later, write: later },
      lead: { get: refuse, claim: later, release: later, pass: later },
      ai: { status: refuse, running: refuse, paying: refuse, run: later, ask: later },
    };
  }

  const sdk = {
    version: '1',
    capabilities: () => {
      const caps = {
        contexts: contextsOn,
        runningBubble: contextsOn,
        channels: contextsOn,
        // The preview has no player model picker; cards fall back to their own list.
        modelPicker: false,
        saves: true,
        saveGuard,
        archive: true,
        send: true,
        edit: true,
        shared: true,
        rooms: roomAttached,
        roomAi: roomAttached && Boolean(roomAiCheck()),
      };
      // Non-enumerable when unavailable, matching the sandbox contract.
      Object.defineProperty(caps, 'roomAsk', { value: false, enumerable: false });
      return caps;
    },
    on(event, fn) {
      if (typeof fn !== 'function') return () => {};
      if (!listeners.has(event)) listeners.set(event, new Set());
      listeners.get(event).add(fn);
      return () => {
        listeners.get(event)?.delete(fn);
      };
    },
    role: {
      get: () => ({ name: cfg.cardName || 'Game Preview', avatarUrl: '' }),
    },
    user: {
      get: () => ({ nickname: mpPlayerName || 'Preview Player', avatarUrl: '', locale }),
    },
    model: {
      get: () => ({
        name: fakeModels[0].name,
        cost: fakeModels[0].cost,
        capabilities: clone(fakeModels[0].capabilities),
      }),
    },
    generation: {
      get: () => ({ phase: 'idle', since: bootTime, outcome: null }),
      async act() {
        return { ok: true };
      },
    },
    stage: {
      open(m) {
        stageMode = m === 'full' ? 'full' : 'content';
        calls.push(['stage.open', stageMode]);
        stageOpen = true;
        if (stageEl) {
          stageEl.hidden = false;
          stageEl.setAttribute('data-stage', stageMode);
        }
      },
      el: () => stageEl,
      visible: () => stageOpen,
      close() {
        calls.push(['stage.close']);
        stageOpen = false;
        stageMode = 'closed';
        if (stageEl) {
          stageEl.hidden = true;
          stageEl.setAttribute('data-stage', 'closed');
        }
      },
    },
    composer: {
      show() {
        composerVisible = true;
        if (composerEl) composerEl.hidden = false;
      },
      hide() {
        composerVisible = false;
        if (composerEl) composerEl.hidden = true;
      },
      visible: () => composerVisible,
    },
    input: {
      get: () => (inputEl ? inputEl.value : ''),
      set(v) {
        if (inputEl) {
          inputEl.value = String(v ?? '');
          emit('input:change', inputEl.value);
        }
      },
      add(v) {
        if (inputEl) {
          inputEl.value += String(v ?? '');
          emit('input:change', inputEl.value);
        }
      },
      insert(v) {
        if (inputEl) {
          inputEl.value += String(v ?? '');
          emit('input:change', inputEl.value);
        }
      },
      clear() {
        if (inputEl) {
          inputEl.value = '';
          emit('input:change', '');
        }
      },
      focus() {
        inputEl?.focus();
      },
      blur() {
        inputEl?.blur();
      },
      getCursor: () => (inputEl ? inputEl.selectionStart || 0 : 0),
      setCursor(pos) {
        if (inputEl && typeof inputEl.setSelectionRange === 'function') {
          inputEl.setSelectionRange(pos, pos);
        }
      },
    },
    save: {
      get(key) {
        const bucket = saveBucket(currentConvId);
        return Object.prototype.hasOwnProperty.call(bucket, key) ? clone(bucket[key]) : undefined;
      },
      keys() {
        return Object.keys(saveBucket(currentConvId));
      },
      version(key) {
        requireSaveGuard();
        if (typeof key !== 'string' || !SAVE_KEY_RE.test(key)) {
          throw sdkError('INVALID_ARGS', 'Invalid save key: ' + key);
        }
        return saveVersions(currentConvId).known[key] ?? null;
      },
      async set(key, value, options) {
        if (typeof key !== 'string' || !SAVE_KEY_RE.test(key)) {
          throw sdkError('INVALID_ARGS', 'Invalid save key: ' + key);
        }
        const serialized = JSON.stringify(value);
        if (serialized === undefined || utf8Bytes(serialized) > SAVE_MAX_VALUE_BYTES) {
          throw sdkError('INVALID_ARGS', 'save value is too large');
        }
        const checked = checkSaveVersion(key, options);
        const bucket = saveBucket(currentConvId);
        if (!Object.prototype.hasOwnProperty.call(bucket, key) && Object.keys(bucket).length >= SAVE_MAX_KEYS) {
          throw sdkError('LIMIT_REACHED', 'Save key limit reached (10 keys)');
        }
        let others = 0;
        for (const k of Object.keys(bucket)) if (k !== key) others += utf8Bytes(JSON.stringify(bucket[k]));
        if (others + utf8Bytes(serialized) > SAVE_MAX_TOTAL_BYTES) {
          throw sdkError('INVALID_ARGS', 'save quota exceeded');
        }
        setSaveVersion(key, newVersion(), checked);
        bucket[key] = clone(value);
        flushSaves();
        calls.push(['save.set', key]);
      },
      async remove(key, options) {
        const checked = checkSaveVersion(key, options);
        const bucket = saveBucket(currentConvId);
        setSaveVersion(key, null, checked);
        delete bucket[key];
        flushSaves();
        calls.push(['save.remove', key]);
      },
      limits() {
        return { maxKeys: SAVE_MAX_KEYS, maxValueBytes: SAVE_MAX_VALUE_BYTES, maxTotalBytes: SAVE_MAX_TOTAL_BYTES };
      },
    },
    cache: {
      get: (k) => (cacheStore.has(k) ? clone(cacheStore.get(k)) : undefined),
      set: (k, v) => {
        cacheStore.set(k, clone(v));
      },
      remove: (k) => {
        cacheStore.delete(k);
      },
    },
    archive: {
      async list() {
        return {
          items: clone(archiveState.items),
          count: archiveState.items.length,
          limit: ARCHIVE_LIMIT,
        };
      },
      async save(title) {
        return runArchiveAction(() => {
          if (archiveState.items.length >= ARCHIVE_LIMIT) {
            throw sdkError('LIMIT_REACHED', 'Archive limit reached', {
              count: archiveState.items.length,
              limit: ARCHIVE_LIMIT,
            });
          }
          const savedId = currentConvId;
          const current = archiveState.items.find((x) => x.id === savedId);
          if (current) {
            if (typeof title === 'string' && title) current.title = title;
            current.lastUpdateTime = Date.now();
          }
          const nextId = 'local-' + archiveState.nextId++;
          const now = Date.now();
          archiveState.items.push({
            id: nextId,
            title: '',
            isCurrent: true,
            messageCount: 0,
            lastMessage: '',
            createTime: now,
            lastUpdateTime: now,
          });
          switchConversation(nextId);
          calls.push(['archive.save', savedId, nextId]);
          return { id: savedId, current: nextId };
        });
      },
      async open(id) {
        return runArchiveAction(() => {
          if (!archiveState.items.some((x) => x.id === id)) {
            throw sdkError('NOT_FOUND', 'Archive not found: ' + id);
          }
          switchConversation(id);
          calls.push(['archive.open', id]);
          return { id };
        });
      },
      async start() {
        return runArchiveAction(() => {
          if (archiveState.items.length >= ARCHIVE_LIMIT) {
            throw sdkError('LIMIT_REACHED', 'Archive limit reached', {
              count: archiveState.items.length,
              limit: ARCHIVE_LIMIT,
            });
          }
          const nextId = 'local-' + archiveState.nextId++;
          const now = Date.now();
          archiveState.items.push({
            id: nextId,
            title: '',
            isCurrent: true,
            messageCount: 0,
            lastMessage: '',
            createTime: now,
            lastUpdateTime: now,
          });
          switchConversation(nextId);
          calls.push(['archive.start', nextId]);
          return { id: nextId };
        });
      },
      async fork() {
        return runArchiveAction(() => {
          if (archiveState.items.length >= ARCHIVE_LIMIT) {
            throw sdkError('LIMIT_REACHED', 'Archive limit reached', {
              count: archiveState.items.length,
              limit: ARCHIVE_LIMIT,
            });
          }
          const nextId = 'local-' + archiveState.nextId++;
          const now = Date.now();
          const sourceHistory = clone(convMessages(currentConvId));
          histories[nextId] = sourceHistory;
          flushHistories();
          archiveState.items.push({
            id: nextId,
            title: '',
            isCurrent: true,
            messageCount: sourceHistory.length,
            lastMessage: sourceHistory.at(-1)?.content || '',
            createTime: now,
            lastUpdateTime: now,
          });
          switchConversation(nextId);
          calls.push(['archive.fork', nextId]);
          return { id: nextId };
        });
      },
      async rename(id, title) {
        return runArchiveAction(() => {
          const item = archiveState.items.find((x) => x.id === id);
          if (!item) throw sdkError('NOT_FOUND', 'Archive not found: ' + id);
          item.title = String(title ?? '');
          item.lastUpdateTime = Date.now();
          flushArchives();
          calls.push(['archive.rename', id]);
          return { id, title: item.title };
        });
      },
      async remove(id) {
        return runArchiveAction(() => {
          if (id === currentConvId) {
            throw sdkError('INVALID_ARGS', 'Cannot remove the active conversation');
          }
          const idx = archiveState.items.findIndex((x) => x.id === id);
          if (idx === -1) throw sdkError('NOT_FOUND', 'Archive not found: ' + id);
          archiveState.items.splice(idx, 1);
          flushArchives();
          calls.push(['archive.remove', id]);
          return { ok: true };
        });
      },
    },
    history: {
      capabilities: () => ({
        version: 1,
        available: historyAvailable,
        reason: historyAvailable ? null : historyReason,
      }),
      onChange(cb) {
        if (typeof cb !== 'function') return () => {};
        historyListeners.add(cb);
        return () => {
          historyListeners.delete(cb);
        };
      },
      async list(opts = {}) {
        if (!historyAvailable) {
          throw sdkError('HISTORY_UNAVAILABLE', 'History is not available yet');
        }
        if (opts.revision && String(opts.revision) !== String(historyRevision)) {
          throw sdkError('HISTORY_STALE', 'History revision changed');
        }
        const items = convMessages(currentConvId).map((m) =>
          opts.content === false ? { ...m, content: undefined, toolCall: undefined } : clone(m)
        );
        return {
          conversationKey: currentConvId,
          revision: String(historyRevision),
          items,
          complete: true,
          cursor: null,
        };
      },
    },
    batch: {
      async open(o = {}) {
        calls.push(['batch.open', o.maxCharge ?? 0]);
        if (mode === 'paused-open') {
          throw sdkError('PAUSED', 'Paused', { retryAfter: 2 });
        }
        if (mode === 'insufficient') {
          throw sdkError('INSUFFICIENT', 'Insufficient credits');
        }
        return {
          batchId: 'preview-batch-' + ++batchSeq,
          ...zeroQuote,
          maxCharge: o.maxCharge ?? 0,
        };
      },
      async close() {
        calls.push(['batch.close']);
        return { charged: 0, settled: true };
      },
    },
    context: {
      async quoteMany(items) {
        calls.push(['context.quoteMany', items?.length || 0]);
        if (mode === 'limited-quote') {
          return (items || []).map(() => ({ ok: false, code: 'RATE_LIMITED' }));
        }
        return (items || []).map(() => ({ ok: mode !== 'denied', quote: clone(zeroQuote) }));
      },
      async quote() {
        calls.push(['context.quote']);
        return clone(zeroQuote);
      },
      async models(contextId) {
        const chosen = contextModels.get(contextId);
        return {
          selected: chosen ? chosen.model : null,
          selectedThinkingDepth: chosen ? chosen.thinkingDepth : '',
          selectedThinkingDepthLabel: chosen ? chosen.thinkingDepth : '',
          models: clone(fakeModels),
        };
      },
      async setModel(contextId, modelId, opts = {}) {
        const next = modelId ? String(modelId) : null;
        const thinkingDepth = next && opts.thinkingDepth ? String(opts.thinkingDepth) : '';
        if (opts.thinkingDepth && !next) throw sdkError('INVALID_ARGS', 'thinkingDepth needs a model');
        if (next) contextModels.set(contextId, { model: next, thinkingDepth });
        else contextModels.delete(contextId);
        return { selected: next, thinkingDepth, thinkingDepthLabel: thinkingDepth };
      },
      async pickModel() {
        throw sdkError('NOT_SUPPORTED', 'The player model picker is not available in preview');
      },
      // The preview draws no running bubble, so there is nothing to hide.
      async showRunning(visible) {
        if (!contextsOn) throw sdkError('NOT_SUPPORTED', 'Contexts are disabled in this preview mode');
        if (typeof visible !== 'boolean') throw sdkError('INVALID_ARGS', 'visible must be true or false');
        calls.push(['context.showRunning', visible]);
      },
      async run(contextId, vars, opts = {}) {
        calls.push(['context.run', contextId, opts.tool || '']);
        if (mode === 'no-contexts' || mode === 'missing') {
          throw sdkError('NOT_SUPPORTED', 'Contexts are disabled in this preview mode');
        }
        if (mode === 'limited-run') {
          throw sdkError('RATE_LIMITED', 'Too many requests', { retryAfter: 2 });
        }
        if (dlcBusy) throw sdkError('BUSY', 'A DLC switch is in progress');
        const key = scopeKey(contextId, opts.instance, opts.source);
        if (!Array.isArray(contextTranscripts[key])) contextTranscripts[key] = [];
        const admitted = contextTranscripts[key];
        const opKey = opts.idempotencyKey || (vars && vars.hg && vars.hg.operation);
        let userEntry = opKey ? admitted.find((entry) => entry.role === 'user' && entry.idempotencyKey === opKey) : null;
        if (!userEntry) {
          userEntry = {
            role: 'user',
            callId: 'local-' + (admitted.length + 1),
            seq: admitted.length + 1,
            idempotencyKey: opKey || null,
            vars: clone(vars || {}),
          };
          if (channelHistories[contextId]) {
            const stream = channelStream();
            const to = channelPosition(stream);
            userEntry.channel = { after: channelAnswered(stream, admitted), to };
            flushChannels();
          }
          admitted.push(userEntry);
        }
        const custom = pickCustomReply(contextId, opts.tool);
        let status = 'complete';
        let replyText = '';
        let toolCall = null;
        const failed = custom?.status && custom.status !== 'complete';
        if (custom && typeof custom === 'object' && (failed || 'toolCall' in custom || 'text' in custom || 'args' in custom)) {
          status = custom.status || 'complete';
          replyText = typeof custom.text === 'string' ? custom.text : '';
          toolCall =
            custom.toolCall !== undefined
              ? custom.toolCall
              : opts.tool && (!failed || 'args' in custom)
                ? { valid: custom.valid !== false, name: opts.tool, args: custom.args || {} }
                : null;
        } else {
          toolCall = opts.tool
            ? {
                valid: true,
                name: opts.tool,
                // Counted up to this call, so the same idempotencyKey gets the same answer.
                args: synthesizeFromSchema(
                  toolSchemas[opts.tool],
                  admitted.filter((entry) => entry.seq < userEntry.seq && entry.toolCall?.name === opts.tool).length
                ),
              }
            : null;
          replyText = typeof custom === 'string' ? custom : toolCall ? '' : '[preview local mock reply]';
        }
        if (!admitted.some((entry) => entry.role === 'assistant' && entry.callId === userEntry.callId)) {
          admitted.push({
            role: 'assistant',
            callId: userEntry.callId,
            seq: admitted.length + 1,
            anchorSeq: userEntry.seq,
            status,
            content: replyText,
            toolCall: clone(toolCall),
            charged: 0,
            settled: true,
            ...(userEntry.channel && { channel: userEntry.channel }),
          });
        }
        flushContexts();
        return {
          callId: userEntry.callId,
          status,
          text: replyText,
          settled: true,
          charged: 0,
          toolCall,
        };
      },
      async instances() {
        const out = [];
        for (const [k, entries] of Object.entries(contextTranscripts)) {
          if (!Array.isArray(entries) || entries.length === 0) continue;
          const [convId, context, instance, source] = JSON.parse(k);
          if (convId !== currentConvId) continue;
          out.push({ context, instance: instance || undefined, source: source || 'card' });
        }
        return out;
      },
      async list(contextId, opts = {}) {
        const key = scopeKey(contextId, opts.instance, opts.source);
        const list = Array.isArray(contextTranscripts[key]) ? contextTranscripts[key] : [];
        const afterSeq = Number(opts.afterSeq || 0);
        const limit = Number(opts.limit || 100);
        const stream = channelStream();
        const timeline = channelTimeline(stream);
        const history = channelHistories[contextId];
        const entries = list
          .filter((e) => e.seq > afterSeq && (!e.channel || timeline.has(e.channel.to)))
          .slice(0, limit)
          .map(({ channel, ...e }) =>
            channel && history && e.role === 'user' ? { ...e, content: channelTurn(stream, history, channel, e.vars) } : e
          );
        return {
          entries: clone(entries),
          nextAfterSeq: entries.length ? entries[entries.length - 1].seq : afterSeq,
        };
      },
      async stop() {
        return { ok: true };
      },
      async truncate() {
        return { ok: true };
      },
      async drop(contextId, options) {
        checkChannel();
        checkArg(typeof contextId === 'string' && NAME_RE.test(contextId) && contextId !== 'main', 'context id must be 1-64 letters, digits, "_" or "-", and not "main"');
        const o = checkOptions(options, ['instance', 'source']);
        checkArg(!o.instance || (typeof o.instance === 'string' && NAME_RE.test(o.instance)), 'instance must be 1-64 letters, digits, "_" or "-"');
        const key = scopeKey(contextId, o.instance, o.source);
        if (!contextTranscripts[key]) throw sdkError('CONTEXT_UNAVAILABLE', 'No such context instance');
        delete contextTranscripts[key];
        flushContexts();
        calls.push(['context.drop', contextId]);
      },
    },
    channel: {
      async append(events, options) {
        checkChannel();
        const list = Array.isArray(events) ? events : [events];
        checkArg(list.length >= 1 && list.length <= 64, 'events must be 1-64 items');
        checkCardSource(checkOptions(options, ['source']));
        const checked = list.map(channelEvent);
        const stream = channelStream();
        for (const event of checked) {
          const seq = stream.nextSeq++;
          stream.before[seq] = channelPosition(stream);
          stream.events[seq] = { seq, ...event };
          stream.head = seq;
        }
        flushChannels();
        calls.push(['channel.append', checked.length]);
        return { seq: stream.head };
      },
      async checkpoint(options) {
        checkChannel();
        checkCardSource(checkOptions(options, ['source']));
        const stream = channelStream();
        const token = 'preview-checkpoint-' + channelState.nextToken++;
        stream.checkpoints.push({ token, at: channelPosition(stream) });
        if (stream.checkpoints.length > CHANNEL_CHECKPOINTS) stream.checkpoints.shift();
        flushChannels();
        calls.push(['channel.checkpoint', token]);
        return { token };
      },
      // Preview calls end at once, so there is none in flight to stop.
      async restore(token, options) {
        checkChannel();
        checkArg(token == null || token === '' || (typeof token === 'string' && SOURCE_RE.test(token)), 'token must be a token from sdk.channel.checkpoint()');
        checkCardSource(checkOptions(options, ['source']));
        const stream = channelStream();
        stream.head = token ? stream.checkpoints[checkpointIndex(stream, token)].at : null;
        flushChannels();
        calls.push(['channel.restore', token || null]);
      },
      async unpin(token, options) {
        checkChannel();
        checkArg(typeof token === 'string' && SOURCE_RE.test(token), 'token must be a token from sdk.channel.checkpoint()');
        checkCardSource(checkOptions(options, ['source']));
        const stream = channelStream();
        stream.checkpoints.splice(checkpointIndex(stream, token), 1);
        flushChannels();
        calls.push(['channel.unpin', token]);
      },
    },
    message: {
      capabilities: () => ({ tools: true }),
      async send(text, opts = {}) {
        calls.push(['message.send', opts.tool || '']);
        const list = convMessages(currentConvId);
        const userId = 'u-' + ++messageSeq;
        list.push({
          id: userId,
          order: list.length + 1,
          role: 'user',
          kind: 'message',
          state: 'done',
          complete: true,
          contentVersion: 1,
          content: String(text ?? ''),
        });
        const aiId = 'a-' + ++messageSeq;
        const custom = pickCustomReply('main', opts.tool);
        const toolCall = opts.tool
          ? {
              valid: true,
              name: opts.tool,
              args: (custom && custom.args) || synthesizeFromSchema(toolSchemas[opts.tool], list.filter((m) => m.toolCall?.name === opts.tool).length),
            }
          : null;
        const replyText =
          typeof custom === 'string'
            ? custom
            : custom && typeof custom.text === 'string'
              ? custom.text
              : '[preview local mock reply]';
        const aiMsg = {
          id: aiId,
          serverId: aiId,
          replyTo: userId,
          order: list.length + 1,
          role: 'ai',
          kind: 'message',
          state: 'done',
          complete: true,
          contentVersion: 1,
          content: replyText,
          toolCall,
        };
        list.push(aiMsg);
        historyRevision += 1;
        flushHistories();
        const item = archiveState.items.find((x) => x.id === currentConvId);
        if (item) {
          item.messageCount = list.length;
          item.lastMessage = replyText;
          item.lastUpdateTime = Date.now();
          flushArchives();
        }
        emit('message:new', clone(aiMsg));
        emit('message:mount', clone(aiMsg));
        emit('message:done', clone(aiMsg));
        emitHistory({
          conversationKey: currentConvId,
          previousRevision: String(historyRevision - 1),
          revision: String(historyRevision),
          kind: 'append',
          changes: [clone(aiMsg)],
          part: 1,
          final: true,
        });
        return { id: aiId };
      },
      async edit() {
        return { ok: true };
      },
    },
    state: {
      get: () => clone(cardState),
      of: () => clone(cardState),
      async set(patch) {
        if (patch && typeof patch === 'object') {
          cardState = { ...cardState, ...clone(patch) };
          emit('state:change', { changes: Object.keys(patch), data: clone(cardState), messageId: null });
        }
      },
    },
    room: noRoom(),
    shared: {
      async read(keys) {
        const out = {};
        for (const k of Array.isArray(keys) ? keys : [keys]) {
          out[k] = sharedStore.get(k) ?? 0;
        }
        return out;
      },
      async add(key, delta = 1) {
        const next = (sharedStore.get(key) ?? 0) + Number(delta || 0);
        sharedStore.set(key, next);
        return { key, value: next };
      },
      async vote(key, option) {
        const k = key + ':' + option;
        const next = (sharedStore.get(k) ?? 0) + 1;
        sharedStore.set(k, next);
        return { key, option, count: next };
      },
      async leaderboard() {
        return { items: [] };
      },
    },
    share: {
      enabled: false,
      context: null,
      audience: 'author',
      poll: null,
      link() {
        throw sdkError('HOST_DENIED', 'Share links are unavailable in local preview');
      },
      async qr() {
        throw sdkError('HOST_DENIED', 'Share QR is unavailable in local preview');
      },
      async tallyLink() {
        throw sdkError('HOST_DENIED', 'Share tally is unavailable in local preview');
      },
      async respond() {
        throw sdkError('HOST_DENIED', 'Share respond is unavailable in local preview');
      },
      async results() {
        return { counts: {}, total: 0 };
      },
    },
    text: {
      convert: (t) => String(t ?? ''),
      ready: () => Promise.resolve(),
    },
    workshop: {
      async list() {
        return { items: [] };
      },
      dlc: dlcApi,
      packs: {
        async get() {
          return { active: [] };
        },
        async apply() {
          return { ok: true };
        },
      },
    },
    main: {
      onCompose() {
        return () => {};
      },
    },
    debug: {
      log(...args) {
        console.debug('[sdk.debug]', ...args);
      },
    },
  };

  setTheme(initialTheme);
  window.sdk = sdk;
  window.__hrGamePreview = {
    sdk,
    calls,
    mode,
    locale,
    setTheme,
    closeStageFromPlatform,
    switchConversation,
    getArchiveWriteCount: () => archiveWriteTimestamps.length,
    getHistoryState: () => ({ available: historyAvailable, reason: historyReason, revision: String(historyRevision) }),
    getFacts() {
      const canvases = Array.from(document.querySelectorAll('canvas')).map((c) => {
        const r = c.getBoundingClientRect();
        return {
          width: c.width,
          height: c.height,
          clientWidth: Math.round(r.width),
          clientHeight: Math.round(r.height),
        };
      });
      const stageRect = stageEl ? stageEl.getBoundingClientRect() : { width: 0, height: 0 };
      return {
        stageOpen,
        stageMode,
        stageWidth: Math.round(stageRect.width),
        stageHeight: Math.round(stageRect.height),
        stageChildren: stageEl ? stageEl.childElementCount : 0,
        canvasCount: canvases.length,
        canvases,
        horizontalOverflow: stageEl ? stageEl.scrollWidth > window.innerWidth + 1 : document.documentElement.scrollWidth > window.innerWidth + 1,
        barrierShown: !!document.querySelector('.hr-game-barrier[role="alert"]'),
        historyAvailable,
        textPreview: (stageEl ? stageEl.innerText || '' : '').replace(/\s+/g, ' ').trim().slice(0, 200),
      };
    },
  };
  if (cfg.multiplayer) {
    window.__HR_GAME_PREVIEW_ATTACH_ROOM__ = function (roomApi, meta) {
      sdk.room = roomApi;
      roomAttached = meta && typeof meta.rooms === 'boolean' ? meta.rooms : true;
      roomAiCheck = meta && typeof meta.roomAi === 'function' ? meta.roomAi : () => false;
      return emit;
    };
  }
})();
