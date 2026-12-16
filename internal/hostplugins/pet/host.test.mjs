import assert from 'node:assert/strict';
import {EventEmitter} from 'node:events';
import {Readable} from 'node:stream';
import test from 'node:test';
import {apply} from './host.js';

class FakeClock {
  #next = 0;
  #timers = new Map();
  setTimeout(callback, delay) { return this.#add(callback, delay, 0); }
  setInterval(callback, delay) { return this.#add(callback, delay, delay); }
  clearTimeout(id) { this.#timers.delete(id); }
  clearInterval(id) { this.#timers.delete(id); }
  #add(callback, delay, interval) {
    const id = ++this.#next;
    this.#timers.set(id, {callback, due: delay, interval});
    return id;
  }
  async tick(delay) {
    for (const timer of this.#timers.values()) timer.due -= delay;
    while (true) {
      const due = [...this.#timers].find(([, timer]) => timer.due <= 0);
      if (!due) break;
      const [id, timer] = due;
      if (timer.interval) timer.due += timer.interval;
      else this.#timers.delete(id);
      timer.callback();
      await Promise.resolve();
    }
  }
}

class Response extends EventEmitter {
  constructor() { super(); this.headers = {}; this.chunks = []; this.writable = true; this.writableEnded = false; this.destroyed = false; }
  writeHead(status, headers) { this.status = status; Object.assign(this.headers, headers); }
  setHeader(name, value) { this.headers[name] = value; }
  flushHeaders() {}
  write(chunk) { if (this.destroyed) throw new Error('closed'); this.chunks.push(String(chunk)); return true; }
  end(chunk = '') { this.chunks.push(String(chunk)); this.writableEnded = true; }
  body() { return this.chunks.join(''); }
}

function setup(inspectedEvents = [], customSessionQuery) {
  const routes = new Map(), routeDefs = new Map(), listeners = new Map(), cleanups = [];
  let scheduleCleanup, attachSchedule;
  const clock = new FakeClock();
  const defaultQuery = {
    observeSession: async (_id, _options) => ({events: inspectedEvents, [Symbol.dispose]() {}}),
  };
  const ctx = {
    webServer: {register(route) { routes.set(route.path, route.handler); routeDefs.set(route.path, route); return () => { routes.delete(route.path); routeDefs.delete(route.path); }; }},
    connection: {isTrustedRequest: () => true},
    sessions: {list: () => [], get: () => null},
    sessionController: {list: async () => ({items: []})},
    sessionProjections: {snapshot: () => ({values: {}})},
    agents: {get: () => null, list: () => []},
    waterfall: async (_name, _input, fallback) => fallback(),
    get: name => name === 'sessionQuery' ? (customSessionQuery ?? defaultQuery) : name === 'schedule' ? schedule : undefined,
    on(name, listener) { listeners.set(name, listener); },
    effect(effect) { const cleanup = effect(); if (cleanup) cleanups.push(cleanup); },
    inject(dependencies, callback) {
      if (dependencies.includes('schedule')) {
        attachSchedule = () => callback({effect: effect => { scheduleCleanup = effect(); }});
        attachSchedule();
        return;
      }
      callback({jobs: {onJobsChanged: () => () => {}, list: () => []}, effect: effect => { const cleanup = effect(); if (cleanup) cleanups.push(cleanup); }});
    },
  };
  const schedule = {catalog: async () => []};
  apply(ctx, {generation: 'generation-1', token: 't'.repeat(64)}, clock);
  const detachSchedule = () => { scheduleCleanup?.(); scheduleCleanup = undefined; };
  return {routes, routeDefs, listeners, cleanups, clock, ctx, attachSchedule, detachSchedule};
}

function request(method, accept) {
  const req = new EventEmitter();
  req.method = method;
  req.headers = {'x-dsh-work-token': 't'.repeat(64)};
  if (accept !== undefined) req.headers.accept = accept;
  return req;
}

test('quit inspection checks agents, inboxes, global and agent jobs, and schedules', async () => {
  const cases = [
    {agents: [], active: false, scheduled: false},
    {agents: [{id: 'a', status: 'running'}], active: true},
    {agents: [{id: 'a', inbox: {nextTurn: [{}]}}], active: true},
    {agents: [{id: 'a', inbox: {nextStep: [{}]}}], active: true},
    {agents: [], jobs: [{status: 'running'}], active: true},
    {agents: [{id: 'a'}], owner: 'a', jobs: [{status: 'stopping'}], active: true},
    {agents: [{id: 'a'}], owner: 'a', jobs: [{status: 'completed'}], active: false},
    ...['session', 'new_once', 'new'].map(kind => ({agents: [], tasks: [{status: 'active', target: {kind, sessionId: 'cold'}}], active: false, scheduled: true})),
    {agents: [], tasks: [{status: 'paused'}, {status: 'ended'}, {status: 'inactive'}], active: false},
    {agents: [], tasks: [{status: 'ended', executionActive: true}], active: true},
  ];
  for (const item of cases) {
    const {routes, ctx} = setup();
    ctx.agents.list = () => item.agents;
    const schedule = {catalog: async () => item.tasks ?? []};
    ctx.get = name => name === 'schedule' ? schedule : item.jobs ? {list: owner => owner === item.owner ? item.jobs : []} : undefined;
    ctx.waterfall = () => assert.fail('quit inspection must not enumerate Session activity');
    const res = new Response();
    await routes.get('/__dshwork/quit-inspection')(request('GET'), res);
    assert.equal(res.status, 200);
    assert.deepEqual(JSON.parse(res.body()), {activeTasks: item.active, scheduledTasks: item.scheduled ?? false});
  }
});

test('quit inspection returns unavailable for missing, failed or invalid schedule queries', async () => {
  for (const schedule of [undefined, {}, {catalog: async () => { throw new Error('open failed'); }},
    ...[undefined, {}, [null], [{status: 'unknown'}], [{status: 'active', executionActive: 'yes'}]].map(tasks => ({catalog: async () => tasks}))]) {
    const {routes, ctx} = setup();
    ctx.get = () => schedule;
    const res = new Response();
    await routes.get('/__dshwork/quit-inspection')(request('GET'), res);
    assert.equal(res.status, 503);
    assert.deepEqual(JSON.parse(res.body()), {});
  }
});

test('quit inspection waits for initialization and rejects a removed or replaced provider', async () => {
  for (const change of ['none', 'remove', 'replace']) {
    const {routes, ctx, attachSchedule, detachSchedule} = setup();
    let resolve;
    const schedule = {catalog: () => new Promise(done => { resolve = done; })};
    ctx.get = name => name === 'schedule' ? schedule : undefined;
    const res = new Response();
    const pending = routes.get('/__dshwork/quit-inspection')(request('GET'), res);
    assert.equal(res.writableEnded, false);
    if (change !== 'none') {
      detachSchedule();
      ctx.get = () => change === 'replace' ? {catalog: async () => [{status: 'active'}]} : undefined;
      if (change === 'replace') attachSchedule();
    }
    resolve([{status: 'active', target: {kind: 'new'}}]);
    await pending;
    assert.equal(res.status, change === 'none' ? 200 : 503);
    if (change === 'none') assert.equal(JSON.parse(res.body()).scheduledTasks, true);
  }
});

test('quit inspection rejects a provider before its injection becomes ready', async () => {
  const {routes, ctx, detachSchedule} = setup();
  detachSchedule();
  ctx.get = () => ({catalog: () => assert.fail('used an unready provider')});
  const res = new Response();
  await routes.get('/__dshwork/quit-inspection')(request('GET'), res);
  assert.equal(res.status, 503);
});

test('quit inspection preserves the authenticated route boundary', async () => {
  const {routes, routeDefs, ctx} = setup();
  assert.equal(routeDefs.get('/__dshwork/quit-inspection').auth, 'anonymous');
  assert.equal(routeDefs.get('/__dshwork/pet-activity-client').auth, 'required');
  const handler = routes.get('/__dshwork/quit-inspection');
  const req = request('GET');
  req.headers['x-dsh-work-token'] = 'wrong';
  const denied = new Response();
  await handler(req, denied);
  assert.equal(denied.status, 403);
  ctx.connection.isTrustedRequest = () => false;
  const untrusted = new Response();
  await handler(request('GET'), untrusted);
  assert.equal(untrusted.status, 403);
  ctx.connection.isTrustedRequest = () => true;
  const post = new Response();
  await handler(request('POST'), post);
  assert.equal(post.status, 405);
});

test('pet activity streams a snapshot, merges changes for 100 ms, pings, and stops after close', async () => {
  const {routes, listeners, clock, cleanups} = setup();
  const handler = routes.get('/__dshwork/pet-activity');
  const req = request('GET', 'text/event-stream');
  const res = new Response();
  await handler(req, res);
  assert.equal(res.status, 200);
  assert.equal(res.headers['Content-Type'], 'text/event-stream');
  assert.equal(res.headers['Cache-Control'], 'no-store');
  assert.match(res.body(), /^event: snapshot\ndata: .*"generation":"generation-1".*\n\n$/);
  assert.equal((res.body().match(/event: snapshot/g) ?? []).length, 1);

  listeners.get('api-session/status')('session-1', true);
  listeners.get('api-session/status')('session-1', false);
  await clock.tick(99);
  assert.equal((res.body().match(/event: snapshot/g) ?? []).length, 1);
  await clock.tick(1);
  assert.equal((res.body().match(/event: snapshot/g) ?? []).length, 2);
  assert.match(res.body(), /"running":false/);

  await clock.tick(15000);
  assert.match(res.body(), /: ping\n\n/);
  const beforeClose = res.body();
  res.destroyed = true;
  req.emit('close');
  listeners.get('api-session/status')('session-1', true);
  await clock.tick(15000);
  assert.equal(res.body(), beforeClose);
  for (const cleanup of cleanups) cleanup();
});

test('pet activity requires an event-stream Accept and no longer accepts navigation POSTs', async () => {
  const {routes} = setup();
  const handler = routes.get('/__dshwork/pet-activity');
  const noAccept = new Response();
  await handler(request('GET'), noAccept);
  assert.equal(noAccept.status, 406);

  const post = new Response();
  await handler(request('POST', 'application/json'), post);
  assert.equal(post.status, 405);
});

test('pet activity client updates session metadata without read tracking', async () => {
  const {routes, listeners, clock} = setup();
  const stream = new Response();
  await routes.get('/__dshwork/pet-activity')(request('GET', 'text/event-stream'), stream);
  listeners.get('session/event')({id: 'session-1'}, {seq: 1, type: 'turn/end', time: 1, data: {reason: {kind: 'completed'}}});
  await clock.tick(100);
  let snapshots = [...stream.body().matchAll(/event: snapshot\ndata: (.*?)\n\n/g)].map(match => JSON.parse(match[1]));

  const handler = routes.get('/__dshwork/pet-activity-client');
  const req = Readable.from([Buffer.from(JSON.stringify({sessions: [
    {id: 'session-1', title: 'Conversation title', parentId: 'parent-session'},
  ]}))]);
  req.method = 'POST';
  req.headers = {origin: 'http://localhost', host: 'localhost'};
  const res = new Response();
  await handler(req, res);
  assert.equal(res.status, 200);
  assert.equal(res.body(), '{}');
  await clock.tick(99);
  assert.equal((stream.body().match(/event: snapshot/g) ?? []).length, 2);
  await clock.tick(1);
  snapshots = [...stream.body().matchAll(/event: snapshot\ndata: (.*?)\n\n/g)].map(match => JSON.parse(match[1]));
  assert.equal(snapshots.length, 3);
  assert.equal(snapshots.at(-1).sessions[0].title, 'Conversation title');
  assert.equal(snapshots.at(-1).sessions[0].parentSessionId, 'parent-session');
});

test('pet celebrates only live completion events and resets at the next turn', async () => {
  const history = [
    {seq: 1, type: 'turn/start', time: 1, data: {turn: 1}},
    {seq: 2, type: 'turn/end', time: 2, data: {reason: {kind: 'completed'}}},
  ];
  const {routes, listeners, clock} = setup(history);
  const stream = new Response();
  await routes.get('/__dshwork/pet-activity')(request('GET', 'text/event-stream'), stream);
  await listeners.get('session/created')('session-replay');
  await clock.tick(100);
  let snapshots = [...stream.body().matchAll(/event: snapshot\ndata: (.*?)\n\n/g)].map(match => JSON.parse(match[1]));
  assert.equal(snapshots.at(-1).sessions[0].liveCompletion, false);

  listeners.get('session/event')({id: 'session-replay'}, {seq: 3, type: 'turn/start', time: 3, data: {turn: 2}});
  await clock.tick(100);
  snapshots = [...stream.body().matchAll(/event: snapshot\ndata: (.*?)\n\n/g)].map(match => JSON.parse(match[1]));
  assert.equal(snapshots.at(-1).sessions[0].liveCompletion, false);

  listeners.get('session/event')({id: 'session-replay'}, {seq: 4, type: 'turn/end', time: 4, data: {reason: {kind: 'completed'}}});
  await clock.tick(100);
  snapshots = [...stream.body().matchAll(/event: snapshot\ndata: (.*?)\n\n/g)].map(match => JSON.parse(match[1]));
  assert.equal(snapshots.at(-1).sessions[0].liveCompletion, true);

  listeners.get('session/event')({id: 'session-replay'}, {seq: 5, type: 'turn/start', time: 5, data: {turn: 3}});
  await clock.tick(100);
  snapshots = [...stream.body().matchAll(/event: snapshot\ndata: (.*?)\n\n/g)].map(match => JSON.parse(match[1]));
  assert.equal(snapshots.at(-1).sessions[0].liveCompletion, false);
});

test('RC1 cold history replays raw query events and releases the observation lease', async () => {
  let disposed = 0;
  const {routes, listeners, clock} = setup([], {
    async observeSession(id, {signal, projectionMode}) {
      assert.equal(id, 'cold');
      assert.equal(projectionMode, 'none');
      assert.equal(signal.aborted, false);
      return {
        events: [
          {seq: 1, type: 'turn/start', time: 1, data: {turn: 1}},
          {seq: 2, type: 'turn/end', time: 2, data: {reason: {kind: 'completed'}}},
        ],
        [Symbol.dispose]() {disposed++;},
      };
    },
  });
  const stream = new Response();
  await routes.get('/__dshwork/pet-activity')(request('GET', 'text/event-stream'), stream);
  await listeners.get('session/created')('cold');
  await clock.tick(100);
  const snapshot = [...stream.body().matchAll(/event: snapshot\ndata: (.*?)\n\n/g)].map(match => JSON.parse(match[1])).at(-1);
  assert.equal(snapshot.sessions[0].outcome, 'completed');
  assert.equal(snapshot.sessions[0].liveCompletion, false);
  assert.equal(disposed, 1);
});

test('late query observations are released after plugin cancellation without replay', async () => {
  let resolve, signal, disposed = 0;
  const {routes, listeners, clock, cleanups} = setup([], {
    observeSession(_id, options) {signal = options.signal; return new Promise(done => {resolve = done;});},
  });
  const stream = new Response();
  await routes.get('/__dshwork/pet-activity')(request('GET', 'text/event-stream'), stream);
  const seeded = listeners.get('session/created')('cold');
  await Promise.resolve();
  for (const cleanup of cleanups) cleanup();
  assert.equal(signal.aborted, true);
  resolve({
    get events() {throw new Error('canceled observation must not replay');},
    [Symbol.dispose]() {disposed++;},
  });
  await seeded;
  await clock.tick(100);
  assert.equal(disposed, 1);
});
