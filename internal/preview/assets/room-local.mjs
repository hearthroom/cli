/**
 * Lightweight local simulator for the public `sdk.room` and `sdk.room.ai` contracts.
 * Shared by community component tests and CLI local preview (single copy).
 *
 * 本機預覽是模擬，不含積分、發言頻率與內容規則、切到背景與卡片下架，這些要用私人試玩卡測。
 * Not simulated: credits, rate and content rules, background tabs, and card withdrawal —
 * verify these with a private test card.
 *
 * Scope:
 *   - Room lifecycle: create, join, invite/rejoin pending, card version checks, leave, remove, next, end
 *   - Second-window replacement, disconnect/reconnect catch-up, reload catch-up
 *   - Lead handover (auto & manual), presence visibility ('everyone' | 'lead'), grace/lead/host/empty timers
 *   - Messages ('everyone' | 'lead' | member ids), spectator routing, forwarding, offline send queue
 *   - Shared room data (get/keys/version/set/remove/write) with readers/writers ACL & atomic ifVersion (OUTDATED)
 *   - Mock room AI: step/retry dedup & sameInput, lead failover, abort, status changes, failure, pause
 */

const CODE_CHARS = 'ABCDEFGHJKLMNPQRSTUVWXYZ23456789';
const KEY_RE = /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/;
const AI_STATUSES = new Set(['ready', 'needs_payer', 'payer_short', 'card_unavailable', 'off']);
const AI_ALLOWED_OPTS = new Set([
  'step',
  'retry',
  'to',
  'instance',
  'source',
  'tool',
  'worldbooks',
  'label',
  'messages',
  'signal',
]);
const OPEN_PANELS = new Set(['invite', 'members', 'member', 'payment']);
const PUBLIC_LIMITS = Object.freeze({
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

const MAX_NESTING = 64;
const MAX_MSG_DATA_BYTES = 16 * 1024;
const MAX_TEXT_CHARS = 2000;
const ALL_OFFLINE_EXPIRE_MS = 30 * 60_000;
const ROOM_LIFETIME_MS = 24 * 3600_000;

const clone = (v) => (v === undefined ? undefined : structuredClone(v));
const tick = () => Promise.resolve();
const encoder = new TextEncoder();

function roomError(code, message, data) {
  const e = new Error(message || code);
  e.code = code;
  if (data !== undefined) e.data = clone(data);
  return e;
}

function isPlainObject(v) {
  return v !== null && typeof v === 'object' && !Array.isArray(v);
}

function isWhole(v, min, max) {
  return typeof v === 'number' && Number.isInteger(v) && v >= min && v <= max;
}

function checkNesting(v, depth = 0) {
  if (v === null || typeof v !== 'object') return;
  if (depth >= MAX_NESTING) throw roomError('INVALID_ARGS', 'value nesting exceeds limit');
  if (Array.isArray(v)) {
    for (let i = 0; i < v.length; i += 1) checkNesting(v[i], depth + 1);
    return;
  }
  for (const k of Object.keys(v)) checkNesting(v[k], depth + 1);
}

function jsonSnapshot(v) {
  if (v === undefined || typeof v === 'function' || typeof v === 'symbol') {
    throw roomError('INVALID_ARGS', 'value must be JSON-serializable data');
  }
  let serialized;
  try {
    serialized = JSON.stringify(v);
  } catch {
    throw roomError('INVALID_ARGS', 'value must be JSON-serializable data');
  }
  if (serialized === undefined) {
    throw roomError('INVALID_ARGS', 'value must be JSON-serializable data');
  }
  const parsed = JSON.parse(serialized);
  checkNesting(parsed, 0);
  return { value: parsed, bytes: encoder.encode(serialized).byteLength };
}

function canonical(v) {
  if (v === null || typeof v !== 'object') return JSON.stringify(v);
  if (Array.isArray(v)) return `[${v.map(canonical).join(',')}]`;
  const keys = Object.keys(v).sort();
  return `{${keys.map((k) => `${JSON.stringify(k)}:${canonical(v[k])}`).join(',')}}`;
}

function makeCode(seed) {
  let n = (seed * 2654435761 + 1013904223) >>> 0;
  let out = '';
  for (let i = 0; i < 10; i += 1) {
    n = (Math.imul(n, 1664525) + 1013904223) >>> 0;
    out += CODE_CHARS[n % CODE_CHARS.length];
  }
  return out;
}

function makeOpaqueVersion(counter) {
  let a = (counter * 2246822519 + 3266489917) >>> 0;
  let b = (counter * 374761393 + 668265263) >>> 0;
  a = Math.imul(a ^ (a >>> 15), 2246822519) >>> 0;
  b = Math.imul(b ^ (b >>> 13), 3266489917) >>> 0;
  return `v${a.toString(16).padStart(8, '0')}${b.toString(16).padStart(8, '0')}`;
}

export function createLocalRooms(options = {}) {
  let clock = Number.isFinite(options.now) ? options.now : 1_700_000_000_000;
  let seqCode = 1;
  let seqAccount = 1;
  let seqMember = 1;
  let seqVersion = 1;
  const aiOption = options.ai ?? null;
  const aiEnabled = Boolean(aiOption);
  const rooms = new Map();
  const textRefusals = [];
  const aiRefusals = [];
  const aiCalls = [];

  const isLead = (room, memberId) => Boolean(room && memberId && room.leadId === memberId);

  function nextSeq(room) {
    const timeBase = Math.max(0, clock - room.createdAt) * 1000;
    room.seq = Math.max(room.seq + 1, timeBase + 1000);
    return room.seq;
  }

  function validateCreateOptions(raw = {}) {
    if (!isPlainObject(raw)) throw roomError('INVALID_ARGS', 'options must be an object');
    const capacity = raw.capacity;
    const spectators = raw.spectators ?? 0;
    const leadMode = raw.lead ?? raw.leadMode ?? 'auto';
    const dataWriters = raw.dataWriters ?? 'lead';
    const graceSeconds = raw.graceSeconds ?? 45;
    const leadSeconds = raw.leadSeconds ?? 10;
    const presence = raw.presence ?? 'everyone';
    if (!isWhole(capacity, 1, 32)) throw roomError('INVALID_ARGS', 'invalid capacity');
    if (!isWhole(spectators, 0, 32)) throw roomError('INVALID_ARGS', 'invalid spectators');
    if (leadMode !== 'auto' && leadMode !== 'manual') throw roomError('INVALID_ARGS', 'invalid lead mode');
    if (dataWriters !== 'lead' && dataWriters !== 'everyone') throw roomError('INVALID_ARGS', 'invalid dataWriters');
    if (!isWhole(graceSeconds, 5, 300)) throw roomError('INVALID_ARGS', 'invalid graceSeconds');
    if (!isWhole(leadSeconds, 3, 300)) throw roomError('INVALID_ARGS', 'invalid leadSeconds');
    if (presence !== 'everyone' && presence !== 'lead') throw roomError('INVALID_ARGS', 'invalid presence');
    return { capacity, spectators, leadMode, dataWriters, graceSeconds, leadSeconds, presence };
  }

  function validateAudience(room, to, defaultTo = 'everyone') {
    const target = to === undefined ? defaultTo : to;
    if (target === 'everyone' || target === 'lead') return target;
    if (!Array.isArray(target) || target.length === 0) {
      throw roomError('INVALID_ARGS', 'invalid recipient');
    }
    const out = [];
    for (const id of target) {
      if (typeof id !== 'string' || !room.members.has(id)) {
        throw roomError('INVALID_ARGS', 'unknown recipient');
      }
      out.push(id);
    }
    return out;
  }

  function validateAclList(v, name) {
    if (v === 'everyone' || v === 'lead') return v;
    if (Array.isArray(v) && v.every((id) => typeof id === 'string' && id.length > 0)) return [...v];
    throw roomError('INVALID_ARGS', `invalid ${name}`);
  }

  function canReadKey(room, memberId, entry) {
    if (!entry || entry.deleted) return false;
    if (entry.readers === 'everyone') return true;
    if (entry.readers === 'lead') return isLead(room, memberId);
    return Array.isArray(entry.readers) && entry.readers.includes(memberId);
  }

  function canSeeMessage(room, memberId, msg) {
    if (msg.to === 'everyone') return true;
    if (msg.to === 'lead') return isLead(room, memberId);
    return Array.isArray(msg.to) && (msg.to.includes(memberId) || msg.from === memberId);
  }

  function occupiedMembers(room) {
    const out = [];
    for (const m of room.members.values()) {
      if (m.state === 'in' || (room.presence === 'lead' && m.state === 'left')) out.push(m);
    }
    return out;
  }

  function roomInfoFor(room, memberId) {
    return {
      code: room.code,
      self: memberId,
      host: room.hostId,
      capacity: room.capacity,
      spectators: room.spectators,
      locked: room.locked,
      graceSeconds: room.graceSeconds,
      leadSeconds: room.leadSeconds,
      presence: room.presence,
      leadMode: room.leadMode,
      leadPaused: room.leadPaused,
      dataWriters: room.dataWriters,
      createdAt: room.createdAt,
      endsAt: room.endsAt,
      closingAt: room.closingAt,
      next: room.next,
    };
  }

  function membersFor(room, viewerId) {
    const viewer = room.members.get(viewerId);
    const mutedAccounts = viewer?.mutedAccounts;
    const leadViewer = isLead(room, viewerId);
    const out = [];
    for (const m of room.members.values()) {
      if (m.state !== 'in') {
        if (room.presence !== 'lead' || m.state !== 'left') continue;
        if (leadViewer) continue;
      }
      const showPresence = room.presence === 'everyone' || leadViewer || m.id === viewerId;
      const presence = !showPresence ? null : (m.state !== 'in' ? 'offline' : m.presence);
      const awayAt = !showPresence ? null : (presence === 'online' ? null : m.awayAt);
      out.push({
        id: m.id,
        name: m.name,
        avatarUrl: m.avatarUrl,
        spectator: m.spectator,
        presence,
        awayAt,
        muted: Boolean(mutedAccounts?.has(m.accountId)),
        joinedAt: m.joinedAt,
      });
    }
    return out;
  }

  function aiRunningFor(room, viewerId) {
    const leadViewer = isLead(room, viewerId);
    return room.aiRunning
      .filter((r) => leadViewer || r.to === 'everyone' || (Array.isArray(r.to) && r.to.includes(viewerId)))
      .map(({ to: _to, ...rest }) => clone(rest));
  }

  function snapshotReadableData(room, memberId) {
    const map = new Map();
    if (!room || !memberId) return map;
    for (const [k, entry] of room.data.entries()) {
      if (canReadKey(room, memberId, entry)) {
        map.set(k, { value: clone(entry.value), version: entry.version });
      }
    }
    return map;
  }

  function emitWindow(win, event, payload) {
    const set = win.listeners.get(event);
    if (!set) return;
    for (const fn of [...set]) {
      try {
        fn(clone(payload));
      } catch {
        // Isolate subscriber errors so simulation keeps running.
      }
    }
  }

  function connectedWindows(room, predicate = null) {
    const out = [];
    for (const m of room.members.values()) {
      const w = m.activeWin;
      if (!w || w.room !== room || w.connection !== 'online') continue;
      if (!predicate || predicate(m, w)) out.push([m, w]);
    }
    return out;
  }

  function changePayload(win) {
    const inRoom = Boolean(win.room && win.member && !win.room.ended && win.connection !== 'closed');
    return {
      connection: win.connection,
      info: inRoom ? roomInfoFor(win.room, win.member.id) : null,
      members: inRoom ? membersFor(win.room, win.member.id) : [],
    };
  }

  function broadcastChange(room, predicate = null) {
    for (const [, w] of connectedWindows(room, predicate)) {
      emitWindow(w, 'room:change', changePayload(w));
    }
  }

  function broadcastLead(room) {
    for (const [m, w] of connectedWindows(room)) {
      emitWindow(w, 'room:lead', { id: room.leadId, self: room.leadId === m.id, term: room.leadTerm });
    }
  }

  function broadcastAi(room, predicate = null, ended = undefined) {
    for (const [m, w] of connectedWindows(room, predicate)) {
      const payload = { status: room.aiStatus, running: aiRunningFor(room, m.id) };
      if (ended) payload.ended = clone(ended);
      emitWindow(w, 'room:ai', payload);
    }
  }

  function dropAiWaiters(win, code) {
    const waiters = win.aiWaiters.splice(0);
    for (const w of waiters) {
      w.settled = true;
      w.reject(roomError(code));
    }
  }

  function dropLeadAiWaiters(room, oldLeadId) {
    if (!oldLeadId) return;
    for (const inFlight of room.aiInFlight.values()) {
      for (const w of [...inFlight.waiters]) {
        if (w.memberId === oldLeadId && !w.settled) {
          w.settled = true;
          const idx = w.win.aiWaiters.indexOf(w);
          if (idx >= 0) w.win.aiWaiters.splice(idx, 1);
          w.reject(roomError('NOT_ALLOWED', 'no longer lead'));
        }
      }
    }
    // Also reject any deferred waiters held while disconnected
    const oldMember = room.members.get(oldLeadId);
    if (oldMember?.activeWin) {
      dropAiWaiters(oldMember.activeWin, 'NOT_ALLOWED');
    }
  }

  function pickNextLead(room, excludeId = null) {
    for (const m of room.members.values()) {
      if (m.state === 'in' && !m.spectator && m.presence === 'online' && m.id !== excludeId) return m.id;
    }
    return null;
  }

  function pickNextHost(room, excludeId = null) {
    const online = [...room.members.values()].filter(
      (m) => m.state === 'in' && m.presence === 'online' && m.id !== excludeId
    );
    return online.find((m) => !m.spectator)?.id ?? online[0]?.id ?? null;
  }

  function assignLead(room, nextId) {
    if (nextId === room.leadId) return false;
    const prevLeadId = room.leadId;
    room.leadId = nextId;
    room.leadTerm += 1;
    dropLeadAiWaiters(room, prevLeadId);
    broadcastLead(room);
    broadcastChange(room);
    return true;
  }

  function assignHost(room, nextId) {
    if (!nextId || nextId === room.hostId) return false;
    room.hostId = nextId;
    broadcastChange(room);
    return true;
  }

  function updateAllOfflineState(room) {
    if (room.ended) return;
    let anyOnline = false;
    let anyIn = false;
    for (const m of room.members.values()) {
      if (m.state === 'in') {
        anyIn = true;
        if (m.presence === 'online') anyOnline = true;
      }
    }
    if (!anyIn) {
      room.allOfflineSince = null;
      return;
    }
    if (anyOnline) room.allOfflineSince = null;
    else if (room.allOfflineSince === null) room.allOfflineSince = clock;
  }

  function closeEmptyRoomIfNeeded(room) {
    if (room.ended) return;
    const anyIn = [...room.members.values()].some((m) => m.state === 'in');
    if (!anyIn) {
      room.ended = true;
      room.endReason = 'ended';
    }
  }

  function expireRoom(room) {
    room.ended = true;
    room.endReason = 'expired';
    const nextLive = room.next && rooms.get(room.next) && !rooms.get(room.next).ended ? room.next : undefined;
    const payload = nextLive ? { reason: 'expired', next: nextLive } : { reason: 'expired' };
    for (const m of room.members.values()) {
      const w = m.activeWin;
      if (!w || w.room !== room) continue;
      if (w.connection === 'online') {
        w.frozenData = snapshotReadableData(room, m.id);
        w.room = null;
        w.member = null;
        w.connection = 'closed';
        rejectPendingSends(w, 'NOT_IN_ROOM');
        dropAiWaiters(w, 'NOT_IN_ROOM');
        emitWindow(w, 'room:change', changePayload(w));
        emitWindow(w, 'room:end', payload);
      } else if (w.connection === 'reconnecting') {
        w.pendingEnd = payload;
      }
    }
  }

  function stepTimers(room) {
    if (room.ended) return;
    if (room.allOfflineSince !== null && clock - room.allOfflineSince >= ALL_OFFLINE_EXPIRE_MS) {
      expireRoom(room);
      return;
    }

    let presenceChanged = false;
    for (const m of room.members.values()) {
      if (m.state === 'in' && m.presence === 'away' && m.awayAt !== null) {
        if (clock - m.awayAt >= room.graceSeconds * 1000) {
          m.presence = 'offline';
          presenceChanged = true;
        }
      }
    }
    if (presenceChanged) {
      broadcastChange(room, room.presence === 'lead' ? (m) => m.id === room.leadId : null);
    }

    if (room.leadMode === 'auto') {
      const curLead = room.leadId ? room.members.get(room.leadId) : null;
      const leadDown = !curLead || curLead.state !== 'in' || curLead.spectator || curLead.presence !== 'online';
      if (leadDown) {
        const downMs = !curLead || curLead.state !== 'in' || curLead.spectator
          ? Infinity
          : (curLead.awayAt === null ? 0 : clock - curLead.awayAt);
        if (downMs >= room.leadSeconds * 1000) {
          const next = pickNextLead(room, curLead?.state === 'in' && !curLead.spectator ? curLead.id : null);
          if (next) {
            const wasPaused = room.leadPaused;
            room.leadPaused = false;
            assignLead(room, next);
            if (wasPaused) broadcastChange(room);
          } else if (!room.leadPaused) {
            room.leadPaused = true;
            broadcastChange(room);
          }
        }
      } else if (room.leadPaused) {
        room.leadPaused = false;
        broadcastChange(room);
      }
    }

    const curHost = room.members.get(room.hostId);
    const hostLimitMs = room.presence === 'lead' ? 600_000 : 60_000;
    if (!curHost) {
      const next = pickNextHost(room, room.hostId);
      if (next) assignHost(room, next);
    } else if (
      (curHost.state !== 'in' || curHost.presence !== 'online') &&
      curHost.hostAwayAt !== null &&
      clock - curHost.hostAwayAt >= hostLimitMs
    ) {
      const next = pickNextHost(room, curHost.id);
      if (next) assignHost(room, next);
    }
  }

  function messageForViewer(room, viewer, msg) {
    const sender = msg.from ? room.members.get(msg.from) : null;
    const muted = Boolean(sender && viewer?.mutedAccounts?.has(sender.accountId));
    return { ...clone(msg), muted };
  }

  function deliverMessage(room, msg, senderWin = null) {
    if (msg.seq !== null) {
      room.log.push(msg);
      if (PUBLIC_LIMITS.keptMessages !== null && room.log.length > PUBLIC_LIMITS.keptMessages) room.log.shift();
    }
    for (const [m, w] of connectedWindows(room)) {
      if (!canSeeMessage(room, m.id, msg)) continue;
      if (senderWin && w === senderWin && msg.to === 'lead' && !isLead(room, m.id)) continue;
      if (msg.seq !== null && msg.seq > w.lastDeliveredSeq) w.lastDeliveredSeq = msg.seq;
      emitWindow(w, 'room:message', messageForViewer(room, m, msg));
    }
  }

  function replayMissedMessages(room, member, win) {
    for (const msg of room.log) {
      if (msg.seq === null || msg.seq <= win.lastDeliveredSeq) continue;
      if (!canSeeMessage(room, member.id, msg)) continue;
      win.lastDeliveredSeq = msg.seq;
      emitWindow(win, 'room:message', messageForViewer(room, member, msg));
    }
  }

  function checkTextRefusal(text) {
    if (typeof text !== 'string' || !text) return null;
    const next = textRefusals.shift();
    if (!next) return null;
    if (next === 'RATE_LIMITED') return roomError('RATE_LIMITED', 'rate limited', { retryAfterMs: 1000 });
    if (next === 'repeat') return roomError('CONTENT_BLOCKED', 'repeated text', { reason: 'repeat', retryAfterMs: 1000 });
    if (next === 'link') {
      return roomError('CONTENT_BLOCKED', 'blocked link', {
        reason: 'link',
        maxExternalLinks: 0,
        blockedLinks: text.match(/https?:\/\/\S+/g) ?? [],
      });
    }
    return roomError('CONTENT_BLOCKED', 'blocked text', { reason: next });
  }

  function validateSendArgs(room, opts) {
    if (!isPlainObject(opts)) throw roomError('INVALID_ARGS', 'send options must be an object');
    const hasText = opts.text !== undefined;
    const hasData = opts.data !== undefined;
    if (!hasText && !hasData) throw roomError('INVALID_ARGS', 'send requires text or data');
    let text;
    if (hasText) {
      if (typeof opts.text !== 'string' || opts.text.trim().length === 0 || opts.text.length > MAX_TEXT_CHARS) {
        throw roomError('INVALID_ARGS', 'invalid text');
      }
      text = opts.text;
    }
    let data;
    if (hasData) {
      const snap = jsonSnapshot(opts.data);
      if (snap.bytes > MAX_MSG_DATA_BYTES) throw roomError('INVALID_ARGS', 'message data exceeds limit');
      data = snap.value;
    }
    const to = validateAudience(room, opts.to, 'everyone');
    const keep = opts.keep !== false;
    const asLead = Boolean(opts.asLead);
    return { text, data, to, keep, asLead };
  }

  function executeSend(room, member, win, parsed) {
    if (room.ended) throw roomError('NOT_IN_ROOM', 'room has ended');
    if (member.spectator && parsed.to !== 'lead') {
      throw roomError('NOT_ALLOWED', 'spectators may only send to lead');
    }
    if (parsed.asLead && !isLead(room, member.id)) {
      throw roomError('NOT_ALLOWED', 'only lead may set asLead');
    }
    const refusal = checkTextRefusal(parsed.text);
    if (refusal) throw refusal;

    const seq = parsed.keep ? nextSeq(room) : null;
    const msg = {
      seq,
      from: member.id,
      name: member.name,
      to: Array.isArray(parsed.to) ? [...parsed.to] : parsed.to,
      text: parsed.text,
      data: parsed.data === undefined ? undefined : clone(parsed.data),
      lead: parsed.asLead,
      at: clock,
      muted: false,
    };
    deliverMessage(room, msg, win);
    return { seq, at: msg.at };
  }

  function flushPendingSends(win) {
    if (win.connection !== 'online' || !win.room || !win.member) return;
    const queued = win.pendingSends.splice(0);
    for (const item of queued) {
      try {
        item.resolve(executeSend(win.room, win.member, win, item.parsed));
      } catch (e) {
        item.reject(e);
      }
    }
  }

  function rejectPendingSends(win, code) {
    const queued = win.pendingSends.splice(0);
    for (const item of queued) item.reject(roomError(code));
  }

  function removeMemberFromRoom(room, target, { cascadeNext = false, actorAccountId = null } = {}) {
    room.removedAccounts.add(target.accountId);
    const targetWin = target.activeWin;
    target.state = 'removed';
    target.presence = 'offline';
    target.awayAt = clock;
    target.hostAwayAt = clock;
    target.activeWin = null;
    room.members.delete(target.id);
    room.byAccount.delete(target.accountId);

    if (targetWin && targetWin.room === room) {
      if (targetWin.connection === 'online') {
        targetWin.frozenData = snapshotReadableData(room, target.id);
        targetWin.room = null;
        targetWin.member = null;
        targetWin.connection = 'closed';
        targetWin.pendingKind = null;
        targetWin.pendingCode = null;
        rejectPendingSends(targetWin, 'NOT_IN_ROOM');
        dropAiWaiters(targetWin, 'NOT_IN_ROOM');
        emitWindow(targetWin, 'room:change', changePayload(targetWin));
        emitWindow(targetWin, 'room:end', { reason: 'removed' });
      } else if (targetWin.connection === 'reconnecting') {
        targetWin.pendingEnd = { reason: 'expired' };
      }
    }

    if (room.leadId === target.id) {
      if (room.leadMode === 'auto') {
        const nextLead = pickNextLead(room, target.id);
        if (nextLead) assignLead(room, nextLead);
        else {
          room.leadId = null;
          room.leadTerm += 1;
          room.leadPaused = true;
          dropLeadAiWaiters(room, target.id);
          broadcastLead(room);
        }
      } else {
        room.leadId = null;
        room.leadTerm += 1;
        dropLeadAiWaiters(room, target.id);
        broadcastLead(room);
      }
    }
    if (room.hostId === target.id) {
      const nextHost = pickNextHost(room, target.id);
      room.hostId = nextHost;
    }

    if (cascadeNext && room.next && actorAccountId && room.nextCreatedByAccount === actorAccountId) {
      const nextRoom = rooms.get(room.next);
      if (nextRoom && !nextRoom.ended) {
        const nextHostMember = nextRoom.members.get(nextRoom.hostId);
        if (nextHostMember?.accountId === actorAccountId) {
          nextRoom.removedAccounts.add(target.accountId);
          const nextTarget = nextRoom.byAccount.get(target.accountId);
          if (nextTarget) {
            removeMemberFromRoom(nextRoom, nextTarget, { cascadeNext: true, actorAccountId });
          }
        }
      }
    }

    updateAllOfflineState(room);
    broadcastChange(room);
  }

  function createRoomRecord(creatorAccount, version, opts = {}, extra = {}) {
    const valid = validateCreateOptions(opts);
    const code = makeCode(seqCode++);
    const memberId = `m_${seqMember++}`;
    const room = {
      code,
      version: String(version ?? '1'),
      capacity: valid.capacity,
      spectators: valid.spectators,
      locked: Boolean(opts.locked),
      graceSeconds: valid.graceSeconds,
      leadSeconds: valid.leadSeconds,
      presence: valid.presence,
      leadMode: valid.leadMode,
      leadPaused: false,
      dataWriters: valid.dataWriters,
      createdAt: clock,
      endsAt: clock + ROOM_LIFETIME_MS,
      closingAt: null,
      next: null,
      nextCreatedByAccount: null,
      ended: false,
      endReason: null,
      allOfflineSince: null,
      hostId: memberId,
      leadId: valid.leadMode === 'manual' ? null : memberId,
      leadTerm: valid.leadMode === 'manual' ? 0 : 1,
      seq: 0,
      members: new Map(),
      byAccount: new Map(),
      formerAccounts: new Set([creatorAccount.id]),
      removedAccounts: new Set(extra.removedAccounts ?? []),
      data: new Map(),
      log: [],
      aiStatus: aiEnabled ? 'ready' : 'off',
      aiPaused: false,
      aiRunning: [],
      aiCache: new Map(),
      aiInFlight: new Map(),
      aiBusySlots: new Set(),
      aiNextQueue: [],
    };
    const member = {
      id: memberId,
      accountId: creatorAccount.id,
      mutedAccounts: creatorAccount.mutedAccounts,
      name: creatorAccount.name,
      avatarUrl: creatorAccount.avatarUrl,
      spectator: Boolean(extra.spectator),
      state: 'in',
      presence: 'online',
      awayAt: null,
      hostAwayAt: null,
      muted: false,
      joinedAt: clock,
      activeWin: null,
    };
    room.members.set(memberId, member);
    room.byAccount.set(creatorAccount.id, member);
    rooms.set(code, room);
    return { room, member };
  }

  function findActiveRoomForAccount(accountId) {
    for (const room of rooms.values()) {
      if (room.ended) continue;
      const m = room.byAccount.get(accountId);
      if (m && m.state === 'in') return room;
    }
    return null;
  }

  function makeWindow(account, { pendingKind = null, pendingCode = null, version = null } = {}) {
    const win = {
      account,
      version: String(version ?? account.version ?? '1'),
      room: null,
      member: null,
      connection: 'closed',
      replaced: false,
      pendingKind,
      pendingCode,
      lastRoomCode: pendingCode,
      pendingEnd: null,
      pendingSends: [],
      aiWaiters: [],
      frozenData: null,
      hasEnteredRoom: false,
      lastDeliveredSeq: 0,
      panels: [],
      listeners: new Map(),
    };

    function requireInRoom() {
      if (!win.room || !win.member || win.room.ended) throw roomError('NOT_IN_ROOM', 'not in a room');
      return { room: win.room, member: win.member };
    }

    function detachCurrent({ emitLeaveEnd = false } = {}) {
      if (!win.room || !win.member) return;
      const { room, member } = win;
      const wasReplaced = win.connection === 'replaced';
      win.frozenData = snapshotReadableData(room, member.id);
      if (member.activeWin === win) member.activeWin = null;
      win.room = null;
      win.member = null;
      win.connection = 'closed';
      win.replaced = false;
      win.pendingEnd = null;
      rejectPendingSends(win, 'NOT_IN_ROOM');
      dropAiWaiters(win, 'NOT_IN_ROOM');
      if (wasReplaced || room.ended) {
        if (emitLeaveEnd) {
          emitWindow(win, 'room:change', changePayload(win));
          emitWindow(win, 'room:end', { reason: 'left' });
        }
        return;
      }
      if (room.presence === 'lead') {
        member.state = 'left';
        member.presence = 'offline';
        member.awayAt = clock;
        member.hostAwayAt = clock;
      } else {
        member.state = 'left';
        room.members.delete(member.id);
        room.byAccount.delete(account.id);
      }
      if (room.leadId === member.id) {
        if (room.leadMode === 'auto') {
          const nextLead = pickNextLead(room, member.id);
          if (nextLead) assignLead(room, nextLead);
          else {
            room.leadId = null;
            room.leadTerm += 1;
            room.leadPaused = true;
            dropLeadAiWaiters(room, member.id);
            broadcastLead(room);
          }
        } else {
          room.leadId = null;
          room.leadTerm += 1;
          dropLeadAiWaiters(room, member.id);
          broadcastLead(room);
        }
      }
      if (room.hostId === member.id && room.presence !== 'lead') {
        const nextHost = pickNextHost(room, member.id);
        room.hostId = nextHost;
      }
      if (emitLeaveEnd) {
        emitWindow(win, 'room:change', changePayload(win));
        emitWindow(win, 'room:end', { reason: 'left' });
      }
      updateAllOfflineState(room);
      closeEmptyRoomIfNeeded(room);
      if (!room.ended) {
        broadcastChange(room, room.presence === 'lead' ? (m) => m.id === room.leadId : null);
      }
    }

    function attachWindow(room, member, { resetCursor = false } = {}) {
      const prevWin = member.activeWin;
      if (prevWin && prevWin !== win && prevWin.room === room) {
        const prevWasOnline = prevWin.connection === 'online';
        const prevWasLead = isLead(room, member.id);
        prevWin.lastRoomCode = room.code;
        prevWin.pendingKind = 'rejoin';
        prevWin.pendingCode = room.code;
        if (prevWasOnline) {
          prevWin.connection = 'replaced';
          rejectPendingSends(prevWin, 'CONFLICT');
          dropAiWaiters(prevWin, 'CONFLICT');
          if (prevWasLead) {
            emitWindow(prevWin, 'room:lead', { id: room.leadId, term: room.leadTerm, self: false });
          }
          emitWindow(prevWin, 'room:change', changePayload(prevWin));
        } else {
          // Disconnected old window will learn it was replaced when it tries to reconnect.
          prevWin.replaced = true;
        }
      }
      member.activeWin = win;
      member.state = 'in';
      member.presence = 'online';
      member.awayAt = null;
      member.hostAwayAt = null;
      room.formerAccounts.add(account.id);
      room.allOfflineSince = null;
      win.room = room;
      win.member = member;
      win.connection = 'online';
      win.replaced = false;
      win.pendingKind = null;
      win.pendingCode = null;
      win.lastRoomCode = room.code;
      win.pendingEnd = null;
      win.frozenData = null;
      win.hasEnteredRoom = true;
      if (resetCursor) win.lastDeliveredSeq = 0;

      if (!room.hostId || !room.members.has(room.hostId)) {
        room.hostId = member.id;
      }
      if (room.leadMode === 'auto' && !member.spectator && (room.leadPaused || !room.leadId)) {
        room.leadPaused = false;
        const curLead = room.leadId ? room.members.get(room.leadId) : null;
        if (!curLead || curLead.state !== 'in' || curLead.spectator || curLead.presence !== 'online') {
          assignLead(room, member.id);
        }
      }
      emitWindow(win, 'room:change', changePayload(win));
      emitWindow(win, 'room:lead', { id: room.leadId, term: room.leadTerm, self: isLead(room, member.id) });
      replayMissedMessages(room, member, win);
    }

    function validateAiRunArgs(room, context, vars, opts) {
      if (typeof context !== 'string' || !context.trim() || context === 'main') {
        throw roomError('INVALID_ARGS', 'invalid context');
      }
      if (!isPlainObject(opts)) throw roomError('INVALID_ARGS', 'options must be an object');
      for (const k of Object.keys(opts)) {
        if (!AI_ALLOWED_OPTS.has(k)) throw roomError('INVALID_ARGS', `unknown option: ${k}`);
      }
      const step = opts.step;
      if (typeof step !== 'string' || step.length < 1 || step.length > 128) {
        throw roomError('INVALID_ARGS', 'step must be 1..128 characters');
      }
      let retry = null;
      if (opts.retry !== undefined && opts.retry !== null) {
        if (typeof opts.retry === 'string') {
          if (opts.retry.length < 1 || opts.retry.length > 64) {
            throw roomError('INVALID_ARGS', 'invalid retry');
          }
          retry = opts.retry;
        } else if (typeof opts.retry === 'number' && Number.isInteger(opts.retry) && opts.retry > 0) {
          retry = opts.retry;
        } else {
          throw roomError('INVALID_ARGS', 'invalid retry');
        }
      }
      const to = validateAudience(room, opts.to, 'lead');
      const instance = opts.instance === undefined ? '' : opts.instance;
      if (typeof instance !== 'string') throw roomError('INVALID_ARGS', 'invalid instance');
      const source = opts.source === undefined ? 'card' : opts.source;
      if (typeof source !== 'string' || !source) throw roomError('INVALID_ARGS', 'invalid source');
      const cleanVars = vars === undefined ? {} : jsonSnapshot(vars).value;
      return { step, retry, to, instance, source, vars: cleanVars };
    }

    const aiApi = {
      status() {
        if (!aiEnabled) return 'off';
        return win.room && !win.room.ended ? win.room.aiStatus : 'off';
      },
      running() {
        if (!aiEnabled) return [];
        return win.room && win.member && !win.room.ended ? aiRunningFor(win.room, win.member.id) : [];
      },
      async run(context, vars, opts = {}) {
        if (!aiEnabled) throw roomError('NOT_SUPPORTED', 'room AI is not enabled');
        const { room, member } = requireInRoom();
        if (win.connection === 'replaced') throw roomError('CONFLICT', 'window replaced');
        if (win.connection !== 'online') throw roomError('NETWORK', 'offline');
        if (!isLead(room, member.id)) throw roomError('NOT_ALLOWED', 'only lead may call room.ai.run');

        const parsed = validateAiRunArgs(room, context, vars, opts);

        if (aiRefusals.length > 0) {
          const refusal = aiRefusals.shift();
          if (refusal === 'RATE_LIMITED') {
            throw roomError('RATE_LIMITED', 'rate limited', { retryAfterMs: 1000 });
          }
          throw roomError(refusal, refusal);
        }

        if (room.aiStatus !== 'ready') {
          throw roomError('AI_UNAVAILABLE', `room AI status is ${room.aiStatus}`, { status: room.aiStatus });
        }
        if (room.aiPaused) throw roomError('PAUSED', 'room AI is paused');

        const { step, retry, to, instance, source } = parsed;
        const callKey = JSON.stringify([context, instance, source, step, retry]);
        const slotKey = JSON.stringify([context, instance, source]);
        const inputKey = canonical({
          vars: parsed.vars,
          tool: opts.tool ?? null,
          worldbooks: opts.worldbooks ?? null,
          messages: opts.messages ?? null,
        });

        const cached = room.aiCache.get(callKey);
        if (cached) {
          return {
            ...clone(cached.result),
            reused: true,
            sameInput: cached.inputKey === inputKey,
          };
        }

        const attachWaiter = (inFlight, isOriginal) => new Promise((resolve, reject) => {
          const waiter = {
            win,
            memberId: member.id,
            inputKey,
            isOriginal,
            settled: false,
            deferredResult: null,
            resolve,
            reject,
          };
          inFlight.waiters.push(waiter);
          win.aiWaiters.push(waiter);

          if (opts.signal) {
            const onAbort = () => {
              if (waiter.settled) return;
              if (win.room === room && win.connection !== 'replaced' && isLead(room, member.id)) {
                inFlight.controller.abort();
              }
            };
            if (opts.signal.aborted) onAbort();
            else opts.signal.addEventListener('abort', onAbort, { once: true });
          }
        });

        const existingInFlight = room.aiInFlight.get(callKey);
        if (existingInFlight) {
          return await attachWaiter(existingInFlight, false);
        }

        if (room.aiBusySlots.has(slotKey)) {
          throw roomError('BUSY', 'another call is running for this AI');
        }

        const controller = new AbortController();
        const entry = { context, instance, source, step, retry, startedAt: clock, to };
        const inFlight = {
          callKey,
          slotKey,
          inputKey,
          controller,
          entry,
          waiters: [],
        };
        room.aiRunning.push(entry);
        room.aiBusySlots.add(slotKey);
        room.aiInFlight.set(callKey, inFlight);

        aiCalls.push({
          context,
          instance,
          source,
          step,
          retry,
          vars: clone(parsed.vars),
        });

        const audiencePred = (m) => isLead(room, m.id) || to === 'everyone' || (Array.isArray(to) && to.includes(m.id));
        broadcastAi(room, audiencePred);

        const waiterPromise = attachWaiter(inFlight, true);

        (async () => {
          let raw;
          try {
            const override = room.aiNextQueue.length > 0 ? room.aiNextQueue.shift() : null;
            const handler = override ?? aiOption;
            const abortPromise = new Promise((resolve) => {
              if (controller.signal.aborted) {
                resolve({ status: 'stopped', text: '' });
                return;
              }
              controller.signal.addEventListener('abort', () => resolve({ status: 'stopped', text: '' }), { once: true });
            });
            const callPromise = (async () => {
              if (typeof handler === 'function') {
                return await handler({
                  context,
                  instance,
                  source,
                  step,
                  retry,
                  vars: clone(parsed.vars),
                  tool: opts.tool,
                  signal: controller.signal,
                });
              }
              if (typeof handler === 'string') return { text: handler };
              if (handler && typeof handler === 'object') return clone(handler);
              return { text: `[mock:${context}:${step}]` };
            })();
            raw = await Promise.race([callPromise, abortPromise]);
            // Silence late rejections from an aborted handler promise.
            callPromise.catch(() => {});
          } catch (e) {
            raw = { status: 'failed', reason: e?.message || 'mock_error' };
          } finally {
            const idx = room.aiRunning.indexOf(entry);
            if (idx >= 0) room.aiRunning.splice(idx, 1);
            room.aiBusySlots.delete(slotKey);
            room.aiInFlight.delete(callKey);
          }

          if (controller.signal.aborted && (!raw || raw.status === undefined)) {
            raw = { status: 'stopped', text: '' };
          }

          const rawText = typeof raw?.text === 'string' ? raw.text : '';
          const hasToolCall = raw?.toolCall !== undefined && raw?.toolCall !== null;
          const toolCall = hasToolCall ? { ...clone(raw.toolCall), valid: raw.toolCall.valid !== false } : null;
          let status;
          if (raw?.status === 'failed') {
            status = 'failed';
          } else if (raw?.status === 'stopped') {
            status = 'stopped';
          } else if (raw?.status === 'interrupted' || raw?.partial === true) {
            status = 'interrupted';
          } else if (rawText.length === 0 && !hasToolCall) {
            status = 'failed';
          } else {
            status = raw?.status ?? 'complete';
          }

          const text = status === 'failed' ? '' : rawText;
          const needsRetry = status !== 'failed';
          const ended = {
            context,
            instance,
            source,
            step,
            retry,
            status,
            ...(raw?.reason ? { reason: raw.reason } : {}),
          };

          if (status !== 'failed' && !room.ended) {
            const mark = {
              context,
              instance,
              source,
              step,
              retry,
              status,
              ...(hasToolCall ? { toolCall: clone(toolCall) } : {}),
              ...(raw?.reason ? { reason: raw.reason } : {}),
              ...(raw?.reasonCode ? { reasonCode: raw.reasonCode } : {}),
            };
            const msg = {
              seq: nextSeq(room),
              from: null,
              name: '',
              ai: mark,
              text,
              to: Array.isArray(to) ? [...to] : to,
              at: clock,
              lead: false,
              muted: false,
            };
            deliverMessage(room, msg);
          }
          if (!room.ended) broadcastAi(room, audiencePred, ended);

          const baseResult = {
            status,
            text,
            needsRetry,
            ...(hasToolCall ? { toolCall: clone(toolCall) } : {}),
            ...(raw?.reason ? { reason: raw.reason } : {}),
            ...(raw?.reasonCode ? { reasonCode: raw.reasonCode } : {}),
            reused: false,
            sameInput: true,
          };
          if (status !== 'failed') {
            room.aiCache.set(callKey, { inputKey, result: clone(baseResult) });
          }

          for (const w of inFlight.waiters) {
            if (w.settled) continue;
            const out = {
              ...clone(baseResult),
              reused: w.isOriginal ? false : status !== 'failed',
              sameInput: w.inputKey === inputKey,
            };
            if (w.win.connection === 'reconnecting') {
              // Hold delivery until this window reconnects (still lead -> resolve; lost lead -> reject).
              w.deferredResult = out;
              continue;
            }
            w.settled = true;
            const wIdx = w.win.aiWaiters.indexOf(w);
            if (wIdx >= 0) w.win.aiWaiters.splice(wIdx, 1);
            if (w.win.room !== room || room.ended) {
              w.reject(roomError('NOT_IN_ROOM', 'room ended'));
            } else if (!isLead(room, w.memberId)) {
              w.reject(roomError('NOT_ALLOWED', 'no longer lead'));
            } else {
              w.resolve(out);
            }
          }
        })();

        return await waiterPromise;
      },
    };

    const roomApi = {
      info() {
        if (!win.room || !win.member || win.room.ended || win.connection === 'closed') return null;
        return roomInfoFor(win.room, win.member.id);
      },
      members() {
        if (!win.room || !win.member || win.room.ended || win.connection === 'closed') return [];
        return membersFor(win.room, win.member.id);
      },
      connection() {
        return win.connection;
      },
      pending() {
        return win.pendingKind;
      },
      link() {
        if (!win.room || win.room.ended || win.connection === 'closed') return null;
        return `https://sukisuki.ai/room/${win.room.code}`;
      },
      now() {
        return clock;
      },
      limits() {
        return { ...PUBLIC_LIMITS };
      },
      async create(opts = {}) {
        validateCreateOptions(opts);
        await tick();
        if (win.room && !win.room.ended && win.connection !== 'replaced') {
          throw roomError('CONFLICT', 'already in a room');
        }
        if (win.connection === 'replaced') {
          win.room = null;
          win.member = null;
          win.connection = 'closed';
        }
        const { room, member } = createRoomRecord(account, win.version, opts);
        attachWindow(room, member, { resetCursor: true });
        return roomInfoFor(room, member.id);
      },
      async join(opts = {}) {
        if (opts !== undefined && !isPlainObject(opts)) throw roomError('INVALID_ARGS', 'invalid join options');
        await tick();
        const code = opts?.code ?? win.pendingCode ?? win.lastRoomCode ?? win.room?.code;
        const room = code ? rooms.get(code) : null;
        if (!room) throw roomError('ROOM_UNAVAILABLE', 'room unavailable');
        if (room.ended) {
          if (
            room.formerAccounts.has(account.id) &&
            !room.removedAccounts.has(account.id) &&
            room.next
          ) {
            const nextRoom = rooms.get(room.next);
            if (nextRoom && !nextRoom.ended) {
              throw roomError('ROOM_UNAVAILABLE', 'room ended', { next: room.next });
            }
          }
          throw roomError('ROOM_UNAVAILABLE', 'room ended');
        }
        if (room.removedAccounts.has(account.id)) {
          throw roomError('ROOM_UNAVAILABLE', 'removed from room');
        }

        const existing = room.byAccount.get(account.id);
        if (existing) {
          if (win.version !== room.version) {
            throw roomError('VERSION_MISMATCH', 'card version mismatch', { version: room.version });
          }
          const switchingRoom = win.room && win.room !== room && win.connection !== 'replaced';
          if (switchingRoom) detachCurrent();
          const wasOffline = existing.presence !== 'online' || existing.state !== 'in';
          attachWindow(room, existing, { resetCursor: switchingRoom });
          if (wasOffline) {
            broadcastChange(room, room.presence === 'lead' ? (m) => m.id === room.leadId : (m) => m.id !== existing.id);
          }
          return roomInfoFor(room, existing.id);
        }

        if (room.locked) throw roomError('ROOM_UNAVAILABLE', 'room is locked');
        if (win.version !== room.version) {
          throw roomError('VERSION_MISMATCH', 'card version mismatch', { version: room.version });
        }

        const spectator = Boolean(opts?.spectator);
        const occupied = occupiedMembers(room);
        const seatedCount = occupied.filter((m) => !m.spectator).length;
        const specCount = occupied.filter((m) => m.spectator).length;
        if (spectator ? specCount >= room.spectators : seatedCount >= room.capacity) {
          throw roomError('ROOM_FULL', 'room is full');
        }

        if (win.room && win.room !== room && win.connection !== 'replaced') detachCurrent();
        if (win.connection === 'replaced') {
          win.room = null;
          win.member = null;
        }

        const member = {
          id: `m_${seqMember++}`,
          accountId: account.id,
          mutedAccounts: account.mutedAccounts,
          name: account.name,
          avatarUrl: account.avatarUrl,
          spectator,
          state: 'in',
          presence: 'online',
          awayAt: null,
          hostAwayAt: null,
          muted: false,
          joinedAt: clock,
          activeWin: null,
        };
        room.members.set(member.id, member);
        room.byAccount.set(account.id, member);
        attachWindow(room, member, { resetCursor: true });
        broadcastChange(room, (m) => m.id !== member.id);
        return roomInfoFor(room, member.id);
      },
      async leave() {
        await tick();
        if (!win.room || !win.member) return;
        const { room, member } = win;
        if (win.connection === 'reconnecting') {
          win.frozenData = snapshotReadableData(room, member.id);
          if (member.activeWin === win) member.activeWin = null;
          win.lastRoomCode = room.code;
          win.pendingKind = 'rejoin';
          win.pendingCode = room.code;
          win.room = null;
          win.member = null;
          win.connection = 'closed';
          win.pendingEnd = null;
          rejectPendingSends(win, 'NOT_IN_ROOM');
          dropAiWaiters(win, 'NOT_IN_ROOM');
          emitWindow(win, 'room:change', changePayload(win));
          emitWindow(win, 'room:end', { reason: 'left' });
          return;
        }
        win.pendingKind = null;
        win.pendingCode = null;
        detachCurrent({ emitLeaveEnd: true });
      },
      async remove(memberId) {
        await tick();
        const { room, member } = requireInRoom();
        if (win.connection !== 'online') throw roomError('NETWORK', 'offline');
        if (room.hostId !== member.id) throw roomError('NOT_ALLOWED', 'only host may remove members');
        const target = typeof memberId === 'string' ? room.members.get(memberId) : null;
        if (!target || target.id === member.id || target.state === 'removed') {
          throw roomError('INVALID_ARGS', 'member cannot be removed');
        }
        removeMemberFromRoom(room, target, { cascadeNext: true, actorAccountId: account.id });
      },
      async end() {
        await tick();
        const { room, member } = requireInRoom();
        if (win.connection !== 'online') throw roomError('NETWORK', 'offline');
        if (room.hostId !== member.id) throw roomError('NOT_ALLOWED', 'only host may end the room');
        room.ended = true;
        room.endReason = 'ended';
        const nextLive = room.next && rooms.get(room.next) && !rooms.get(room.next).ended ? room.next : undefined;
        const onlinePayload = nextLive ? { reason: 'ended', next: nextLive } : { reason: 'ended' };
        const offlinePayload = nextLive ? { reason: 'expired', next: nextLive } : { reason: 'expired' };
        for (const m of room.members.values()) {
          const w = m.activeWin;
          if (!w || w.room !== room) continue;
          if (w.connection === 'online') {
            w.frozenData = snapshotReadableData(room, m.id);
            w.room = null;
            w.member = null;
            w.connection = 'closed';
            w.pendingKind = null;
            w.pendingCode = null;
            rejectPendingSends(w, 'NOT_IN_ROOM');
            dropAiWaiters(w, 'NOT_IN_ROOM');
            emitWindow(w, 'room:change', changePayload(w));
            emitWindow(w, 'room:end', onlinePayload);
          } else if (w.connection === 'reconnecting') {
            w.pendingEnd = offlinePayload;
          }
        }
      },
      async update(patch = {}) {
        if (!isPlainObject(patch)) throw roomError('INVALID_ARGS', 'update patch must be an object');
        await tick();
        const { room, member } = requireInRoom();
        if (win.connection !== 'online') throw roomError('NETWORK', 'offline');

        const wantsPresence = patch.presence !== undefined;
        const wantsHostFields =
          patch.capacity !== undefined ||
          patch.spectators !== undefined ||
          patch.locked !== undefined ||
          patch.graceSeconds !== undefined ||
          patch.leadSeconds !== undefined ||
          patch.dataWriters !== undefined;

        if (wantsPresence && !isLead(room, member.id)) {
          throw roomError('NOT_ALLOWED', 'only lead may change presence');
        }
        if (wantsHostFields && room.hostId !== member.id) {
          throw roomError('NOT_ALLOWED', 'only host may update room settings');
        }
        if (!wantsPresence && !wantsHostFields && room.hostId !== member.id && !isLead(room, member.id)) {
          throw roomError('NOT_ALLOWED', 'not allowed to update room');
        }

        if (patch.capacity !== undefined) {
          if (!isWhole(patch.capacity, 1, 32)) throw roomError('INVALID_ARGS', 'invalid capacity');
          const occupiedSeated = occupiedMembers(room).filter((m) => !m.spectator).length;
          if (patch.capacity < occupiedSeated) throw roomError('CONFLICT', 'capacity below current seated count');
        }
        if (patch.spectators !== undefined) {
          if (!isWhole(patch.spectators, 0, 32)) throw roomError('INVALID_ARGS', 'invalid spectators');
          const occupiedSpecs = occupiedMembers(room).filter((m) => m.spectator).length;
          if (patch.spectators < occupiedSpecs) throw roomError('CONFLICT', 'spectators below current count');
        }
        if (patch.graceSeconds !== undefined && !isWhole(patch.graceSeconds, 5, 300)) {
          throw roomError('INVALID_ARGS', 'invalid graceSeconds');
        }
        if (patch.leadSeconds !== undefined && !isWhole(patch.leadSeconds, 3, 300)) {
          throw roomError('INVALID_ARGS', 'invalid leadSeconds');
        }
        if (patch.presence !== undefined && patch.presence !== 'everyone' && patch.presence !== 'lead') {
          throw roomError('INVALID_ARGS', 'invalid presence');
        }
        if (patch.dataWriters !== undefined && patch.dataWriters !== 'everyone' && patch.dataWriters !== 'lead') {
          throw roomError('INVALID_ARGS', 'invalid dataWriters');
        }

        const prevPresence = room.presence;
        if (patch.capacity !== undefined) room.capacity = patch.capacity;
        if (patch.spectators !== undefined) room.spectators = patch.spectators;
        if (patch.locked !== undefined) room.locked = Boolean(patch.locked);
        if (patch.graceSeconds !== undefined) room.graceSeconds = patch.graceSeconds;
        if (patch.leadSeconds !== undefined) room.leadSeconds = patch.leadSeconds;
        if (patch.dataWriters !== undefined) room.dataWriters = patch.dataWriters;
        if (patch.presence !== undefined) room.presence = patch.presence;

        if (prevPresence === 'lead' && room.presence === 'everyone') {
          for (const [id, m] of [...room.members.entries()]) {
            if (m.state === 'left') {
              room.members.delete(id);
              room.byAccount.delete(m.accountId);
            } else if (m.state === 'in' && m.presence !== 'online') {
              m.presence = 'away';
              m.awayAt = clock;
              m.hostAwayAt = clock;
            }
          }
          if (!room.members.has(room.hostId)) {
            const nextHost = pickNextHost(room, room.hostId);
            if (nextHost) room.hostId = nextHost;
          }
        }

        broadcastChange(room);
        return roomInfoFor(room, member.id);
      },
      async spectate(on) {
        await tick();
        const { room, member } = requireInRoom();
        if (win.connection !== 'online') throw roomError('NETWORK', 'offline');
        const want = Boolean(on);
        if (member.spectator === want) return;
        const occupied = occupiedMembers(room);
        if (want) {
          if (occupied.filter((m) => m.spectator).length >= room.spectators) {
            throw roomError('ROOM_FULL', 'spectators full');
          }
          member.spectator = true;
          if (room.leadId === member.id) {
            if (room.leadMode === 'auto') {
              const next = pickNextLead(room, member.id);
              if (next) assignLead(room, next);
              else {
                room.leadId = null;
                room.leadTerm += 1;
                room.leadPaused = true;
                dropLeadAiWaiters(room, member.id);
                broadcastLead(room);
              }
            } else {
              room.leadId = null;
              room.leadTerm += 1;
              dropLeadAiWaiters(room, member.id);
              broadcastLead(room);
            }
          }
        } else {
          if (occupied.filter((m) => !m.spectator).length >= room.capacity) {
            throw roomError('ROOM_FULL', 'room full');
          }
          member.spectator = false;
          if (room.leadMode === 'auto' && !room.leadId) {
            room.leadPaused = false;
            assignLead(room, member.id);
          }
        }
        broadcastChange(room);
      },
      async next(opts) {
        await tick();
        const { room, member } = requireInRoom();
        if (win.connection !== 'online') throw roomError('NETWORK', 'offline');

        const openReplacement = () => {
          if (room.hostId !== member.id) throw roomError('NOT_ALLOWED', 'only host may open the next room');
          const createOpts = {
            capacity: room.capacity,
            spectators: room.spectators,
            lead: room.leadMode,
            graceSeconds: room.graceSeconds,
            leadSeconds: room.leadSeconds,
            dataWriters: room.dataWriters,
            presence: 'everyone',
            ...(isPlainObject(opts) ? opts : {}),
            locked: false,
          };
          const created = createRoomRecord(account, room.version, createOpts, {
            removedAccounts: room.removedAccounts,
            spectator: false,
          });
          room.next = created.room.code;
          room.nextCreatedByAccount = account.id;
          broadcastChange(room, (m) => m.id !== member.id);
          detachCurrent();
          emitWindow(win, 'room:end', { reason: 'next' });
          attachWindow(created.room, created.member, { resetCursor: true });
          return roomInfoFor(created.room, created.member.id);
        };

        if (!room.next) return openReplacement();

        const target = rooms.get(room.next);
        if (target && !target.ended && target.removedAccounts.has(account.id)) {
          throw roomError('ROOM_UNAVAILABLE', 'removed from next room');
        }

        const wasSpectator = member.spectator;
        let blockedCode = null;
        if (!target || target.ended || target.locked) {
          blockedCode = 'ROOM_UNAVAILABLE';
        } else if (!target.byAccount.has(account.id)) {
          const occ = occupiedMembers(target);
          const seated = occ.filter((m) => !m.spectator).length;
          const specs = occ.filter((m) => m.spectator).length;
          if (wasSpectator ? specs >= target.spectators : seated >= target.capacity) {
            blockedCode = 'ROOM_FULL';
          }
        }

        if (blockedCode) {
          if (room.hostId === member.id) return openReplacement();
          throw roomError(blockedCode, 'cannot enter next room');
        }

        detachCurrent();
        emitWindow(win, 'room:end', { reason: 'next' });
        return await roomApi.join({ code: target.code, spectator: wasSpectator });
      },
      async send(opts = {}) {
        const room = win.room;
        const member = win.member;
        if (!room || !member || room.ended) throw roomError('NOT_IN_ROOM', 'not in a room');
        if (win.connection === 'replaced') throw roomError('CONFLICT', 'window replaced');
        const parsed = validateSendArgs(room, opts);
        if (win.connection === 'reconnecting') {
          if (!parsed.keep) throw roomError('NETWORK', 'offline');
          return await new Promise((resolve, reject) => {
            win.pendingSends.push({ parsed, resolve, reject });
          });
        }
        await tick();
        if (win.connection === 'replaced') throw roomError('CONFLICT', 'window replaced');
        if (win.connection === 'reconnecting') {
          if (!parsed.keep) throw roomError('NETWORK', 'offline');
          return await new Promise((resolve, reject) => {
            win.pendingSends.push({ parsed, resolve, reject });
          });
        }
        if (win.connection !== 'online') throw roomError('NOT_IN_ROOM', 'not connected');
        return executeSend(win.room, win.member, win, parsed);
      },
      async forward(seq, to = 'everyone') {
        const startTerm = win.room?.leadTerm ?? 0;
        await tick();
        const { room, member } = requireInRoom();
        if (win.connection !== 'online') throw roomError('NETWORK', 'offline');
        if (!isLead(room, member.id) || room.leadTerm !== startTerm) {
          throw roomError('NOT_ALLOWED', 'only lead may forward');
        }
        const orig = room.log.find((m) => m.seq === seq);
        if (!orig) throw roomError('INVALID_ARGS', 'message not found');
        if (orig.to !== 'lead') throw roomError('NOT_ALLOWED', 'only messages sent to lead may be forwarded');
        const targetTo = validateAudience(room, to, 'everyone');
        const msg = {
          seq: nextSeq(room),
          from: orig.from,
          name: orig.name,
          to: Array.isArray(targetTo) ? [...targetTo] : targetTo,
          text: orig.text,
          data: orig.data === undefined ? undefined : clone(orig.data),
          lead: false,
          at: clock,
          by: member.id,
          muted: false,
        };
        deliverMessage(room, msg);
        return { seq: msg.seq, at: msg.at };
      },
      async messages({ after = 0, limit = 200 } = {}) {
        await tick();
        const { room, member } = requireInRoom();
        if (win.connection !== 'online') throw roomError('NETWORK', 'offline');
        const items = [];
        let more = false;
        for (const m of room.log) {
          if (m.seq <= after) continue;
          if (!canSeeMessage(room, member.id, m)) continue;
          if (items.length >= limit) {
            more = true;
            break;
          }
          items.push(messageForViewer(room, member, m));
        }
        return { items, more };
      },
      data: {
        get(key) {
          if (win.room && win.member && !win.room.ended && win.connection !== 'closed') {
            const entry = win.room.data.get(key);
            return canReadKey(win.room, win.member.id, entry) ? clone(entry.value) : undefined;
          }
          if (win.frozenData) {
            const entry = win.frozenData.get(key);
            return entry ? clone(entry.value) : undefined;
          }
          throw roomError('NOT_IN_ROOM', 'not in a room');
        },
        keys() {
          if (win.room && win.member && !win.room.ended && win.connection !== 'closed') {
            const out = [];
            for (const [k, entry] of win.room.data.entries()) {
              if (canReadKey(win.room, win.member.id, entry)) out.push(k);
            }
            return out;
          }
          if (win.frozenData) return [...win.frozenData.keys()];
          throw roomError('NOT_IN_ROOM', 'not in a room');
        },
        version(key) {
          if (win.room && win.member && !win.room.ended && win.connection !== 'closed') {
            const entry = win.room.data.get(key);
            return canReadKey(win.room, win.member.id, entry) ? entry.version : null;
          }
          if (win.frozenData) {
            const entry = win.frozenData.get(key);
            return entry ? entry.version : null;
          }
          throw roomError('NOT_IN_ROOM', 'not in a room');
        },
        async set(key, value, opts = {}) {
          if (!isPlainObject(opts)) throw roomError('INVALID_ARGS', 'invalid set options');
          if (value === undefined) throw roomError('INVALID_ARGS', 'value is required');
          const res = await roomApi.data.write([{ key, value, ...opts }]);
          return { version: res.versions[key] };
        },
        async remove(key, opts = {}) {
          if (!isPlainObject(opts)) throw roomError('INVALID_ARGS', 'invalid remove options');
          await roomApi.data.write([{ key, remove: true, ...opts }]);
        },
        async write(changes = []) {
          const startRoom = win.room;
          const startTerm = win.room?.leadTerm ?? 0;
          const startWasLead = Boolean(win.room && win.member && isLead(win.room, win.member.id));
          if (!Array.isArray(changes) || (PUBLIC_LIMITS.changesPerWrite !== null && changes.length > PUBLIC_LIMITS.changesPerWrite)) {
            throw roomError('INVALID_ARGS', 'invalid changes');
          }
          const parsedChanges = changes.map((ch) => {
            if (!isPlainObject(ch) || typeof ch.key !== 'string' || !KEY_RE.test(ch.key)) {
              throw roomError('INVALID_ARGS', 'invalid key');
            }
            const deleting = ch.remove === true;
            let value;
            if (!deleting) {
              if (ch.value === undefined) throw roomError('INVALID_ARGS', 'value is required');
              value = jsonSnapshot(ch.value).value;
            }
            const readers = ch.readers !== undefined ? validateAclList(ch.readers, 'readers') : undefined;
            const writers = ch.writers !== undefined ? validateAclList(ch.writers, 'writers') : undefined;
            return {
              key: ch.key,
              delete: deleting,
              value,
              ifVersion: ch.ifVersion,
              readers,
              writers,
            };
          });

          await tick();
          const { room, member } = requireInRoom();
          if (win.connection === 'replaced') throw roomError('CONFLICT', 'window replaced');
          if (win.connection !== 'online') throw roomError('NETWORK', 'offline');
          if (member.spectator) throw roomError('NOT_ALLOWED', 'spectators cannot write data');

          if (startWasLead && (room !== startRoom || !isLead(room, member.id) || room.leadTerm !== startTerm)) {
            throw roomError('NOT_ALLOWED', 'lead term changed');
          }

          const leadNow = isLead(room, member.id);

          // Phase 1: check permissions and ifVersion atomically across all changes.
          for (const ch of parsedChanges) {
            const cur = room.data.get(ch.key);
            const exists = Boolean(cur && !cur.deleted);

            if (!leadNow) {
              if (exists) {
                if (cur.writersExplicit) {
                  const allowedWriter =
                    cur.writers === 'everyone' ||
                    (Array.isArray(cur.writers) && cur.writers.includes(member.id));
                  if (!allowedWriter) throw roomError('NOT_ALLOWED', `cannot write ${ch.key}`);
                  if (ch.delete || ch.readers !== undefined || ch.writers !== undefined) {
                    throw roomError('NOT_ALLOWED', 'listed writers may only update value');
                  }
                } else if (room.dataWriters !== 'everyone') {
                  throw roomError('NOT_ALLOWED', `cannot write ${ch.key}`);
                }
              } else if (room.dataWriters !== 'everyone') {
                throw roomError('NOT_ALLOWED', `cannot write ${ch.key}`);
              }
            }

            if (ch.ifVersion !== undefined) {
              if (ch.delete && !exists) continue;
              const curVer = exists ? cur.version : null;
              if (curVer !== ch.ifVersion) {
                throw roomError('OUTDATED', `version mismatch on ${ch.key}`, { key: ch.key, version: curVer });
              }
            }
          }

          // Phase 2: apply atomically.
          const applied = [];
          for (const ch of parsedChanges) {
            const cur = room.data.get(ch.key);
            const exists = Boolean(cur && !cur.deleted);
            if (ch.delete) {
              if (!exists) {
                applied.push({ key: ch.key, version: null, entry: null, prev: cur, changed: false });
                continue;
              }
              const nextEntry = {
                value: undefined,
                deleted: true,
                version: null,
                readers: cur.readers,
                writers: cur.writers,
                writersExplicit: cur.writersExplicit,
              };
              room.data.set(ch.key, nextEntry);
              applied.push({ key: ch.key, version: null, entry: nextEntry, prev: cur, changed: true });
              continue;
            }

            const nextVer = makeOpaqueVersion(seqVersion++);
            const nextEntry = {
              value: clone(ch.value),
              deleted: false,
              version: nextVer,
              readers: ch.readers !== undefined ? clone(ch.readers) : (exists ? clone(cur.readers) : 'everyone'),
              writers:
                ch.writers !== undefined
                  ? clone(ch.writers)
                  : (exists ? clone(cur.writers) : (room.dataWriters === 'everyone' ? 'everyone' : 'lead')),
              writersExplicit: ch.writers !== undefined ? true : (exists ? cur.writersExplicit : false),
            };
            room.data.set(ch.key, nextEntry);
            applied.push({ key: ch.key, version: nextVer, entry: nextEntry, prev: cur, changed: true });
          }

          for (const { key, version, entry, prev, changed } of applied) {
            if (!changed) continue;
            for (const [m, w] of connectedWindows(room)) {
              const readableNow = canReadKey(room, m.id, entry);
              const readableBefore = canReadKey(room, m.id, prev);
              if (!readableNow && !readableBefore) continue;
              emitWindow(w, 'room:data', {
                key,
                version: readableNow ? version : null,
                value: readableNow ? clone(entry.value) : undefined,
                removed: !readableNow,
              });
            }
          }
          return { versions: Object.fromEntries(applied.map(({ key, version }) => [key, version])) };
        },
      },
      lead: {
        get() {
          if (!win.room || !win.member || win.room.ended || win.connection === 'closed') return null;
          return {
            id: win.room.leadId,
            self: win.connection === 'online' && isLead(win.room, win.member.id),
            term: win.room.leadTerm,
          };
        },
        async pass(memberId) {
          await tick();
          const { room, member } = requireInRoom();
          if (win.connection !== 'online') throw roomError('NETWORK', 'offline');
          const callerIsLead = isLead(room, member.id);
          const callerIsHost = room.hostId === member.id;
          const hostAllowed = callerIsHost && (room.leadMode === 'manual' || room.presence === 'everyone');
          if (!callerIsLead && !hostAllowed) {
            throw roomError('NOT_ALLOWED', 'not allowed to pass lead');
          }
          const target = typeof memberId === 'string' ? room.members.get(memberId) : null;
          if (!target || target.spectator) throw roomError('INVALID_ARGS', 'invalid lead target');
          if (target.state !== 'in' || target.presence !== 'online') {
            throw roomError('CONFLICT', 'target is not online');
          }
          assignLead(room, target.id);
        },
        async release() {
          await tick();
          const { room, member } = requireInRoom();
          if (win.connection !== 'online') throw roomError('NETWORK', 'offline');
          if (!isLead(room, member.id)) throw roomError('NOT_ALLOWED', 'only lead may release lead');
          if (room.leadMode === 'auto') {
            const next = pickNextLead(room, member.id);
            if (!next) throw roomError('CONFLICT', 'no online member can take lead');
            assignLead(room, next);
            return;
          }
          assignLead(room, null);
        },
        async claim() {
          await tick();
          const { room, member } = requireInRoom();
          if (win.connection !== 'online') throw roomError('NETWORK', 'offline');
          if (member.spectator) throw roomError('NOT_ALLOWED', 'spectator cannot claim lead');
          if (isLead(room, member.id)) {
            return { id: room.leadId, term: room.leadTerm, self: true };
          }
          if (room.leadMode === 'manual') {
            const cur = room.leadId ? room.members.get(room.leadId) : null;
            if (cur && cur.state === 'in' && !cur.spectator) {
              if (cur.presence === 'online') throw roomError('CONFLICT', 'lead is currently active');
              if (cur.awayAt !== null && clock - cur.awayAt < room.leadSeconds * 1000) {
                throw roomError('CONFLICT', 'lead timeout has not elapsed');
              }
            }
            assignLead(room, member.id);
            return { id: room.leadId, term: room.leadTerm, self: true };
          }
          const cur = room.leadId ? room.members.get(room.leadId) : null;
          const curDown = !cur || cur.state !== 'in' || cur.spectator || cur.presence !== 'online';
          const eligible = curDown && pickNextLead(room, cur?.id ?? null) === member.id;
          if (!eligible) throw roomError('CONFLICT', 'cannot claim lead in auto mode');
          room.leadPaused = false;
          assignLead(room, member.id);
          return { id: room.leadId, term: room.leadTerm, self: true };
        },
      },
      async open(panel, target) {
        if (!OPEN_PANELS.has(panel)) throw roomError('INVALID_ARGS', 'invalid panel');
        await tick();
        if (panel === 'member') {
          const { room } = requireInRoom();
          if (typeof target !== 'string' || !room.members.has(target)) {
            throw roomError('INVALID_ARGS', 'unknown member');
          }
        }
        win.panels.push({ panel, memberId: target ?? null });
        return { opened: true, panel, target: target ?? null };
      },
      ai: aiApi,
    };

    const sdk = {
      capabilities() {
        return aiEnabled ? { rooms: true, roomAi: true } : { rooms: true, roomAi: false };
      },
      on(event, fn) {
        let set = win.listeners.get(event);
        if (!set) {
          set = new Set();
          win.listeners.set(event, set);
        }
        set.add(fn);
        return () => { set.delete(fn); };
      },
      room: roomApi,
    };

    return {
      name: account.name,
      accountId: account.id,
      panels: win.panels,
      sdk,
      async preview(code) {
        await tick();
        const room = typeof code === 'string' ? rooms.get(code) : null;
        if (!room || room.ended || room.locked || room.removedAccounts.has(account.id)) return null;
        const visible = occupiedMembers(room);
        const seatedCount = visible.filter((m) => !m.spectator).length;
        const specCount = visible.filter((m) => m.spectator).length;
        const host = room.members.get(room.hostId);
        return {
          host: { name: host?.name ?? '' },
          people: visible.map((m) => ({ name: m.name })),
          capacity: room.capacity,
          full: seatedCount >= room.capacity,
          spectatable: room.spectators > 0 && specCount < room.spectators,
        };
      },
      mute(targets = []) {
        account.mutedAccounts.clear();
        for (const t of targets) {
          if (t && typeof t === 'object' && t.accountId) account.mutedAccounts.add(t.accountId);
          else if (typeof t === 'string') account.mutedAccounts.add(t);
        }
        if (win.room && win.connection === 'online') emitWindow(win, 'room:change', changePayload(win));
      },
      disconnect() {
        if (!win.room || !win.member || win.connection !== 'online') return;
        const { room, member } = win;
        const wasLead = isLead(room, member.id);
        win.connection = 'reconnecting';
        member.presence = 'away';
        member.awayAt = clock;
        member.hostAwayAt = clock;
        updateAllOfflineState(room);
        emitWindow(win, 'room:change', changePayload(win));
        if (wasLead) {
          emitWindow(win, 'room:lead', { id: room.leadId, term: room.leadTerm, self: false });
        }
        broadcastChange(room, room.presence === 'lead' ? (m) => m.id === room.leadId : (m) => m.id !== member.id);
      },
      connect() {
        if (win.connection === 'closed') return;
        if (win.pendingEnd) {
          const ended = win.pendingEnd;
          if (win.room && win.member) win.frozenData = snapshotReadableData(win.room, win.member.id);
          win.pendingEnd = null;
          win.room = null;
          win.member = null;
          win.connection = 'closed';
          win.replaced = false;
          rejectPendingSends(win, 'NOT_IN_ROOM');
          dropAiWaiters(win, 'NOT_IN_ROOM');
          emitWindow(win, 'room:change', changePayload(win));
          emitWindow(win, 'room:end', ended);
          return;
        }
        if (
          win.room &&
          win.member &&
          (win.room.ended || !win.room.members.has(win.member.id) || win.member.state !== 'in')
        ) {
          win.frozenData = snapshotReadableData(win.room, win.member.id);
          win.room = null;
          win.member = null;
          win.connection = 'closed';
          win.replaced = false;
          rejectPendingSends(win, 'NOT_IN_ROOM');
          dropAiWaiters(win, 'NOT_IN_ROOM');
          emitWindow(win, 'room:change', changePayload(win));
          return;
        }
        if (win.replaced) {
          win.connection = 'replaced';
          win.replaced = false;
          rejectPendingSends(win, 'CONFLICT');
          dropAiWaiters(win, 'CONFLICT');
          emitWindow(win, 'room:change', changePayload(win));
          return;
        }
        if (!win.room || !win.member || win.connection !== 'reconnecting') return;
        const { room, member } = win;
        if (member.activeWin && member.activeWin !== win) {
          win.connection = 'replaced';
          rejectPendingSends(win, 'CONFLICT');
          dropAiWaiters(win, 'CONFLICT');
          emitWindow(win, 'room:change', changePayload(win));
          return;
        }

        win.connection = 'online';
        member.presence = 'online';
        member.awayAt = null;
        member.hostAwayAt = null;
        room.allOfflineSince = null;
        if (!room.hostId || !room.members.has(room.hostId)) {
          room.hostId = member.id;
        }

        let leadReassigned = false;
        if (!room.hostId || !room.members.has(room.hostId)) {
        room.hostId = member.id;
      }
      if (room.leadMode === 'auto' && !member.spectator && (room.leadPaused || !room.leadId)) {
          room.leadPaused = false;
          const curLead = room.leadId ? room.members.get(room.leadId) : null;
          if (!curLead || curLead.state !== 'in' || curLead.spectator || curLead.presence !== 'online') {
            leadReassigned = assignLead(room, member.id);
          } else {
            broadcastChange(room);
          }
        }

        // Resolve or reject any deferred AI waiters settled while disconnected.
        const deferred = win.aiWaiters.filter((w) => w.deferredResult !== null && !w.settled);
        for (const w of deferred) {
          w.settled = true;
          const idx = win.aiWaiters.indexOf(w);
          if (idx >= 0) win.aiWaiters.splice(idx, 1);
          if (isLead(room, member.id)) w.resolve(w.deferredResult);
          else w.reject(roomError('NOT_ALLOWED', 'no longer lead'));
        }
        if (!isLead(room, member.id)) {
          dropAiWaiters(win, 'NOT_ALLOWED');
        }

        emitWindow(win, 'room:change', changePayload(win));
        if (!leadReassigned) {
          emitWindow(win, 'room:lead', { id: room.leadId, term: room.leadTerm, self: isLead(room, member.id) });
        }
        if (aiEnabled) {
          emitWindow(win, 'room:ai', { status: room.aiStatus, running: aiRunningFor(room, member.id) });
        }
        replayMissedMessages(room, member, win);
        broadcastChange(room, room.presence === 'lead' ? (m) => m.id === room.leadId : (m) => m.id !== member.id);
        flushPendingSends(win);
      },
      reload() {
        const code = win.room && !win.room.ended ? win.room.code : win.pendingCode;
        if (win.room && win.member && win.connection === 'online') {
          const { room, member } = win;
          win.connection = 'closed';
          member.presence = 'away';
          member.awayAt = clock;
          member.hostAwayAt = clock;
          updateAllOfflineState(room);
          broadcastChange(room, room.presence === 'lead' ? (m) => m.id === room.leadId : (m) => m.id !== member.id);
        }
        return makeWindow(account, {
          pendingKind: code ? 'rejoin' : null,
          pendingCode: code ?? null,
          version: win.version,
        });
      },
      window(opts = {}) {
        if (opts?.invite) {
          return makeWindow(account, {
            pendingKind: 'invite',
            pendingCode: String(opts.invite),
            version: opts.version ?? win.version,
          });
        }
        const activeRoom = findActiveRoomForAccount(account.id);
        return makeWindow(account, {
          pendingKind: activeRoom ? 'rejoin' : null,
          pendingCode: activeRoom ? activeRoom.code : null,
          version: opts?.version ?? win.version,
        });
      },
    };
  }

  return {
    person(name, { avatarUrl = '', invite = null, version = '1' } = {}) {
      const account = {
        id: `u_${seqAccount++}`,
        name: String(name),
        avatarUrl,
        version: String(version),
        mutedAccounts: new Set(),
      };
      return makeWindow(account, {
        pendingKind: invite ? 'invite' : null,
        pendingCode: invite ? String(invite) : null,
        version: account.version,
      });
    },
    advance(ms) {
      const delta = Number(ms);
      if (!Number.isFinite(delta) || delta < 0) return;
      clock += delta;
      for (const room of rooms.values()) stepTimers(room);
    },
    async settle() {
      for (let i = 0; i < 24; i += 1) await tick();
    },
    text: {
      refuse(what, times = 1) {
        for (let i = 0; i < times; i += 1) textRefusals.push(what);
      },
    },
    ai: {
      calls: aiCalls,
      refuse(code, times = 1) {
        for (let i = 0; i < times; i += 1) aiRefusals.push(code);
      },
      setStatus(code, status) {
        const room = rooms.get(code);
        if (!room || !AI_STATUSES.has(status)) return;
        if (room.aiStatus === status) return;
        room.aiStatus = status;
        broadcastAi(room);
      },
      setPaused(code, paused) {
        const room = rooms.get(code);
        if (!room) return;
        room.aiPaused = Boolean(paused);
        if (!room.aiPaused) broadcastAi(room, (m) => isLead(room, m.id));
      },
      setNext(code, replyOrFn) {
        const room = rooms.get(code);
        if (!room) return;
        room.aiNextQueue.push(replyOrFn);
      },
    },
  };
}
