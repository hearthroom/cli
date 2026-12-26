import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import vm from 'node:vm';
import * as roomLocal from './assets/room-local.mjs';
import { createRoomHub } from './assets/room-hub.mjs';

const BRIDGE_SRC = fs.readFileSync(new URL('./assets/room-bridge.js', import.meta.url), 'utf8');

function makePortPair() {
  const listenersA = new Set();
  const listenersB = new Set();
  const portA = {
    onmessage: null,
    postMessage(msg) {
      queueMicrotask(() => {
        const copy = JSON.parse(JSON.stringify(msg));
        if (typeof portB.onmessage === 'function') portB.onmessage({ data: copy });
        for (const fn of [...listenersB]) fn({ data: copy });
      });
    },
    addEventListener(_t, fn) { listenersA.add(fn); },
    start() {},
  };
  const portB = {
    onmessage: null,
    postMessage(msg) {
      queueMicrotask(() => {
        const copy = JSON.parse(JSON.stringify(msg));
        if (typeof portA.onmessage === 'function') portA.onmessage({ data: copy });
        for (const fn of [...listenersA]) fn({ data: copy });
      });
    },
    addEventListener(_t, fn) { listenersB.add(fn); },
    start() {},
  };
  return [portA, portB];
}

/**
 * Loads the actual shipped `assets/room-bridge.js` into an isolated VM tab connected to `hub`.
 */
function openBridgeTab(hub, { search = '?player=1&name=Alice', hasSharedWorker = true } = {}) {
  const listeners = new Map();
  const winListeners = new Map();
  let roomApi = null;
  let roomAttached = false;
  let roomAiCheck = () => false;
  let detachHub = null;

  const emit = (ev, payload) => {
    const set = listeners.get(ev);
    if (!set) return;
    for (const fn of [...set]) fn(payload);
  };

  class FakeSharedWorker {
    constructor() {
      const [clientPort, hubPort] = makePortPair();
      detachHub = hub.attachPort(hubPort);
      this.port = clientPort;
    }
  }

  const storage = new Map();
  const url = new URL(`http://127.0.0.1:4123/${search}`);
  const win = {
    __HR_GAME_PREVIEW_CONFIG__: { cardKey: 'test-card', theme: 'dark', locale: 'zh-Hant', multiplayer: { players: 4, workerUrl: '/__hr_preview/room-worker.mjs' } },
    __HR_GAME_PREVIEW_ATTACH_ROOM__(api, meta) {
      roomApi = api;
      roomAttached = meta && typeof meta.rooms === 'boolean' ? meta.rooms : true;
      roomAiCheck = meta?.roomAi ?? (() => false);
      return emit;
    },
    addEventListener(type, fn) {
      if (!winListeners.has(type)) winListeners.set(type, new Set());
      winListeners.get(type).add(fn);
    },
  };

  const sandbox = {
    window: win,
    location: { origin: url.origin, search: url.search },
    URL,
    URLSearchParams,
    sessionStorage: {
      getItem: (k) => (storage.has(k) ? storage.get(k) : null),
      setItem: (k, v) => { storage.set(k, String(v)); },
    },
    structuredClone,
    console: { ...console, error: () => {} },
    ...(hasSharedWorker ? { SharedWorker: FakeSharedWorker } : {}),
  };
  vm.runInNewContext(BRIDGE_SRC, sandbox, { filename: 'room-bridge.js' });

  const sdk = {
    capabilities: () => ({ rooms: roomAttached, roomAi: roomAttached && Boolean(roomAiCheck()) }),
    room: roomApi,
    on(ev, fn) {
      if (!listeners.has(ev)) listeners.set(ev, new Set());
      listeners.get(ev).add(fn);
      return () => listeners.get(ev)?.delete(fn);
    },
  };

  return {
    sdk,
    closeTab() {
      for (const fn of winListeners.get('pagehide') ?? []) fn();
      for (const fn of winListeners.get('beforeunload') ?? []) fn();
    },
    forceDetach() {
      detachHub?.();
    },
  };
}

async function flush(hub) {
  await hub.settle();
  await new Promise((r) => setTimeout(r, 20));
}

test('embedded room-local.mjs exports only createLocalRooms with all null limits', () => {
  assert.deepEqual(Object.keys(roomLocal).sort(), ['createLocalRooms']);
  const rooms = roomLocal.createLocalRooms();
  const p = rooms.person('Alice');
  const limits = p.sdk.room.limits();
  assert.ok(Object.keys(limits).length > 0);
  for (const [k, v] of Object.entries(limits)) {
    assert.equal(v, null, `limits().${k} should be null in the public simulator`);
  }
  p.disconnect();
});

test('room-bridge.js fails clearly when SharedWorker is unavailable (no hanging fallback)', async () => {
  const hub = createRoomHub(roomLocal.createLocalRooms);
  const tab = openBridgeTab(hub, { search: '?player=1&name=Alice', hasSharedWorker: false });
  assert.equal(tab.sdk.capabilities().rooms, false);
  await assert.rejects(
    () => tab.sdk.room.create({ capacity: 4 }),
    (err) => err?.code === 'NOT_SUPPORTED' && /SharedWorker/i.test(err?.message ?? ''),
  );
  assert.throws(() => tab.sdk.room.ai.paying(), (err) => err?.code === 'NOT_SUPPORTED');
  await assert.rejects(() => tab.sdk.room.ai.ask('advisor', {}, { step: 's1' }), (err) => err?.code === 'NOT_SUPPORTED');
});

test('shipped room-bridge.js + hub: seating, spectator=1, tab close disconnect/handover/reconnect, isolated aborts, AI & text controls', async () => {
  const hub = createRoomHub(roomLocal.createLocalRooms);
  const p1 = openBridgeTab(hub, { search: '?player=1&name=Alice' });
  const p2 = openBridgeTab(hub, { search: '?player=2&name=Bob' });
  await flush(hub);

  try {
    // 1. Create and join
    const created = await p1.sdk.room.create({ capacity: 4, spectators: 4, presence: 'everyone' });
    assert.ok(created.code);
    await p2.sdk.room.join({ code: created.code });
    await flush(hub);

    assert.equal(p1.sdk.capabilities().rooms, true);
    assert.equal(p1.sdk.capabilities().roomAi, true);
    assert.equal(p1.sdk.room.ai.paying(), false);
    await assert.rejects(
      () => p1.sdk.room.ai.ask('advisor', {}, { step: 's1' }),
      (err) => err?.code === 'NOT_SUPPORTED',
    );
    assert.equal(p1.sdk.room.members().length, 2);

    // 2. Spectator tab reads ?spectator=1 and joins as spectator automatically
    const spec = openBridgeTab(hub, { search: `?player=101&name=Spec101&room=${created.code}&spectator=1` });
    await flush(hub);
    await spec.sdk.room.join();
    await flush(hub);
    const specMember = p1.sdk.room.members().find((m) => m.name === 'Spec101');
    assert.ok(specMember, 'spectator should appear in member list');
    assert.equal(specMember.spectator, true, 'tab opened with ?spectator=1 must join as spectator');
    spec.closeTab();
    await flush(hub);

    // 3. Hidden data isolation + data.version() / data.write({ remove: true }) / room:data removed
    const p2DataEvents = [];
    p2.sdk.on('room:data', (ev) => p2DataEvents.push(ev));
    assert.equal(p1.sdk.room.data.version('publicState'), null, 'missing key version must be null');
    const setRes = await p1.sdk.room.data.set('publicState', { round: 1 }, { ifVersion: p1.sdk.room.data.version('publicState') });
    assert.equal(typeof setRes.version, 'string');
    await p1.sdk.room.data.set('leadSecret', { wolf: 'Bob' }, { readers: 'lead' });
    await flush(hub);
    assert.deepEqual([...p1.sdk.room.data.keys()], ['leadSecret', 'publicState']);
    assert.deepEqual([...p2.sdk.room.data.keys()], ['publicState']);
    assert.equal(p2.sdk.room.data.get('leadSecret'), undefined);
    assert.equal(p2.sdk.room.data.version('leadSecret'), null, 'unreadable key version must be null');
    assert.equal(p2DataEvents.at(-1)?.key, 'publicState');
    assert.equal(p2DataEvents.at(-1)?.removed, false);
    const writeRes = await p1.sdk.room.data.write([
      { key: 'publicState', remove: true, ifVersion: setRes.version },
      { key: 'phase', value: 'night' },
    ]);
    assert.equal(writeRes.versions.publicState, null);
    assert.equal(typeof writeRes.versions.phase, 'string');
    await flush(hub);
    assert.equal(p2.sdk.room.data.get('publicState'), undefined);
    assert.equal(p2.sdk.room.data.version('publicState'), null);
    assert.equal(p2DataEvents.find((e) => e.key === 'publicState' && e.removed === true)?.removed, true);
    await p1.sdk.room.data.remove('phase');
    await flush(hub);
    assert.equal(p2.sdk.room.data.get('phase'), undefined);

    // 4. Closing P1's tab disconnects P1 -> advancing timers turns P1 offline and hands lead & host to P2 -> reopening P1 gets pending()='rejoin' and rejoins via join()
    p1.closeTab();
    await flush(hub);
    await hub.controlAction('advance', { ms: 120_000 });
    await flush(hub);
    const p1FromP2 = p2.sdk.room.members().find((m) => m.name === 'Alice');
    assert.equal(p1FromP2?.presence, 'offline', 'closing last tab must disconnect player so grace timer marks them offline');
    assert.equal(p2.sdk.room.lead.get().self, true, 'lead must transfer after closed tab times out');
    assert.equal(p2.sdk.room.info().host, p2.sdk.room.info().self, 'host must transfer after closed tab times out');

    const p1Back = openBridgeTab(hub, { search: '?player=1&name=Alice' });
    await flush(hub);
    assert.equal(p1Back.sdk.room.pending(), 'rejoin', 'reopened tab must report pending() === "rejoin"');
    assert.equal(p1Back.sdk.room.info(), null, 'reopened tab must not be in room until card calls join()');
    assert.equal(p1Back.sdk.room.connection(), 'closed');
    await p1Back.sdk.room.join();
    await flush(hub);
    assert.equal(p1Back.sdk.room.connection(), 'online', 'calling join() after reload reconnects to the room');
    assert.equal(p1Back.sdk.room.pending(), null);
    assert.equal(p1Back.sdk.room.info().code, created.code);

    // 5. Mock AI states, step deduplication + sameInput + retry, failure, pause/resume
    const aiEvents = [];
    p1Back.sdk.on('room:ai', (ev) => aiEvents.push(ev));
    const msgsBeforeAi = (await p1Back.sdk.room.messages()).items.length;
    const okAi = await p2.sdk.room.ai.run('narrator', { round: 1 }, { step: 'g1:day1:intro', to: 'everyone' });
    assert.equal(okAi.status, 'complete');
    assert.equal(okAi.reused, false);
    assert.equal(okAi.sameInput, true);
    await flush(hub);
    assert.equal((await p1Back.sdk.room.messages()).items.length, msgsBeforeAi + 1);

    // Calling the same step again reuses the original result without adding another message
    const dupSame = await p2.sdk.room.ai.run('narrator', { round: 1 }, { step: 'g1:day1:intro', to: 'everyone' });
    assert.equal(dupSame.reused, true);
    assert.equal(dupSame.sameInput, true);
    assert.equal(dupSame.text, okAi.text);
    const dupDiff = await p2.sdk.room.ai.run('narrator', { round: 2 }, { step: 'g1:day1:intro', to: 'everyone' });
    assert.equal(dupDiff.reused, true);
    assert.equal(dupDiff.sameInput, false);
    assert.equal(dupDiff.text, okAi.text);
    await flush(hub);
    assert.equal((await p1Back.sdk.room.messages()).items.length, msgsBeforeAi + 1, 'duplicate step must not add another message');

    // A distinct retry runs separately and adds a new message
    const retried = await p2.sdk.room.ai.run('narrator', { round: 1 }, { step: 'g1:day1:intro', retry: 'r1', to: 'everyone' });
    assert.equal(retried.status, 'complete');
    assert.equal(retried.reused, false);
    await flush(hub);
    assert.equal((await p1Back.sdk.room.messages()).items.length, msgsBeforeAi + 2);

    for (const status of ['needs_payer', 'payer_short', 'card_unavailable', 'off']) {
      await hub.controlAction('aiStatus', { status });
      await flush(hub);
      assert.equal(p1Back.sdk.room.ai.status(), status);
      await assert.rejects(
        () => p2.sdk.room.ai.run('narrator', {}, { step: `g1:${status}` }),
        (err) => err?.code === 'AI_UNAVAILABLE' && err?.data?.status === status,
      );
    }
    await hub.controlAction('aiStatus', { status: 'ready' });
    await flush(hub);

    await hub.controlAction('aiFailNext', { reason: 'upstream_error' });
    const failAi = await p2.sdk.room.ai.run('narrator', {}, { step: 'g1:day1:fail', to: 'everyone' });
    assert.equal(failAi.status, 'failed');
    await flush(hub);
    assert.equal(aiEvents.at(-1)?.ended?.status, 'failed');

    await hub.controlAction('aiPauseIdle');
    await flush(hub);
    await assert.rejects(() => p2.sdk.room.ai.run('narrator', {}, { step: 'g1:day1:paused' }), (e) => e?.code === 'PAUSED');
    await hub.controlAction('aiResume');
    await flush(hub);
    assert.equal((await p2.sdk.room.ai.run('narrator', {}, { step: 'g1:day1:paused', to: 'everyone' })).status, 'complete');

    // 6. Text refusal simulation
    await hub.controlAction('textRefuse', { what: 'words', times: 1 });
    await assert.rejects(() => p2.sdk.room.send({ text: 'blocked' }), (e) => e?.code === 'CONTENT_BLOCKED' && e?.data?.reason === 'words');
    assert.equal(typeof (await p2.sdk.room.send({ text: 'ok' })).seq, 'number');

    // 6b. Host removes another player via room.remove() -> removed member gets room:end(reason:'removed') and cannot rejoin
    const p3 = openBridgeTab(hub, { search: `?player=3&name=Carol&room=${created.code}` });
    await flush(hub);
    const p3Joined = await p3.sdk.room.join();
    await flush(hub);
    const p3Ended = [];
    p3.sdk.on('room:end', (ev) => p3Ended.push(ev));
    await p2.sdk.room.remove(p3Joined.self);
    await flush(hub);
    assert.equal(p3Ended.length, 1);
    assert.equal(p3Ended[0].reason, 'removed');
    await assert.rejects(() => p3.sdk.room.join({ code: created.code }), (e) => e?.code === 'ROOM_UNAVAILABLE');
    p3.closeTab();

    // 7. End room notifies members
    const ended = [];
    p1Back.sdk.on('room:end', (ev) => ended.push(ev));
    await hub.controlAction('endRoom');
    await flush(hub);
    assert.equal(ended.length, 1);
    assert.equal(ended[0].reason, 'ended');
    p1Back.closeTab();
  } finally {
    p1.closeTab();
    p2.closeTab();
  }
});

test('inFlightAborts is scoped per connection so aborting c_1 on tab A never aborts c_1 on tab B', async () => {
  const resolvers = [];
  const signals = [];
  const hub = createRoomHub(roomLocal.createLocalRooms, {
    ai: ({ step, signal }) => new Promise((resolve) => {
      signals.push({ step, signal });
      resolvers.push(() => resolve({ text: `done:${step}` }));
    }),
  });
  // Two separate rooms, each tab starts its own reqSeq at c_1
  const tA = openBridgeTab(hub, { search: '?player=1&name=A' });
  const tB = openBridgeTab(hub, { search: '?player=2&name=B' });
  await flush(hub);
  await tA.sdk.room.create({ capacity: 2 }); // c_1 on A
  await tB.sdk.room.create({ capacity: 2 }); // c_1 on B

  const acA = new AbortController();
  const acB = new AbortController();
  const runA = tA.sdk.room.ai.run('narrator', {}, { step: 'sA', signal: acA.signal }); // c_2 on A
  const runB = tB.sdk.room.ai.run('narrator', {}, { step: 'sB', signal: acB.signal }); // c_2 on B
  await flush(hub);

  acA.abort();
  await flush(hub);
  assert.equal(signals.find((s) => s.step === 'sA')?.signal?.aborted, true, 'tab A signal should be aborted');
  assert.equal(signals.find((s) => s.step === 'sB')?.signal?.aborted, false, 'tab B signal must NOT be aborted by tab A');

  for (const done of resolvers) done();
  const [resA, resB] = await Promise.all([runA, runB]);
  assert.equal(resA.status, 'stopped');
  assert.equal(resB.status, 'complete');
  tA.closeTab();
  tB.closeTab();
});

test('real flow: join -> reload -> pending() === rejoin -> rejoin with replay; second tab replaces old tab', async () => {
  const hub = createRoomHub(roomLocal.createLocalRooms);
  const p1 = openBridgeTab(hub, { search: '?player=1&name=Alice' });
  await flush(hub);

  const created = await p1.sdk.room.create({ capacity: 4, presence: 'everyone' });
  await flush(hub);

  // 1. P2 opens invite URL -> pending() is 'invite', then joins
  const p2First = openBridgeTab(hub, { search: `?player=2&name=Bob&room=${created.code}` });
  await flush(hub);
  assert.equal(p2First.sdk.room.pending(), 'invite');
  await p2First.sdk.room.join();
  await flush(hub);
  assert.equal(p2First.sdk.room.pending(), null);
  assert.equal(p2First.sdk.room.connection(), 'online');

  // 2. P2 reloads the same invite URL (?room=CODE still in URL) while P1 sends a message
  p2First.closeTab();
  await flush(hub);
  await p1.sdk.room.send({ text: 'missed while reloading' });
  await flush(hub);

  const p2Reloaded = openBridgeTab(hub, { search: `?player=2&name=Bob&room=${created.code}` });
  await flush(hub);
  assert.equal(p2Reloaded.sdk.room.pending(), 'rejoin', 'reloaded tab must report pending() === "rejoin"');
  assert.equal(p2Reloaded.sdk.room.info(), null, 'reloaded tab must wait for card to call join()');
  assert.equal(p2Reloaded.sdk.room.connection(), 'closed');

  const replayed = [];
  p2Reloaded.sdk.on('room:message', (m) => replayed.push(m.text));
  await p2Reloaded.sdk.room.join();
  await flush(hub);
  assert.equal(p2Reloaded.sdk.room.connection(), 'online');
  assert.equal(p2Reloaded.sdk.room.pending(), null);
  assert.equal(p2Reloaded.sdk.room.info().code, created.code);
  assert.ok(replayed.includes('missed while reloading'), 'rejoining after reload must replay missed messages');

  // 3. Same player opens a second tab while p2Reloaded is still open -> second tab gets rejoin, and join() replaces old tab
  const oldTabChanges = [];
  p2Reloaded.sdk.on('room:change', (ev) => oldTabChanges.push(ev.connection));
  const p2Second = openBridgeTab(hub, { search: `?player=2&name=Bob&room=${created.code}` });
  await flush(hub);
  assert.equal(p2Second.sdk.room.pending(), 'rejoin');
  assert.equal(p2Second.sdk.room.connection(), 'closed');
  assert.equal(p2Reloaded.sdk.room.connection(), 'online', 'old tab stays online until new tab calls join()');

  await p2Second.sdk.room.join();
  await flush(hub);
  assert.equal(p2Second.sdk.room.connection(), 'online');
  assert.equal(p2Reloaded.sdk.room.connection(), 'replaced', 'old tab must become replaced once second tab joins');
  assert.ok(oldTabChanges.includes('replaced'), 'old tab must receive room:change with connection="replaced"');

  // Closing the replaced old tab must NOT disconnect the active second tab
  p2Reloaded.closeTab();
  await flush(hub);
  assert.equal(p2Second.sdk.room.connection(), 'online');
  assert.equal(p1.sdk.room.members().find((m) => m.name === 'Bob')?.presence, 'online');

  p2Second.closeTab();
  p1.closeTab();
});
