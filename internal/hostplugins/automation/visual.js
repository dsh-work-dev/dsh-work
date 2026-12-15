import {randomUUID} from 'node:crypto';

const clean = (value, max = 120) => typeof value === 'string'
  ? [...value.slice(0, max * 2).replace(/[\u0000-\u001f\u007f]/g, ' ').trim()].slice(0, max).join('') : '';

function windowId(value) {
  const id = Number(value);
  return Number.isSafeInteger(id) && id > 0 ? id : 0;
}

// Only pointer fields have a visual representation. Never serialize an input:
// key and text events can contain credentials, and the protocol may evolve.
function pointer(input) {
  if (input?.type !== 'pointer' || !Number.isFinite(input.x) || !Number.isFinite(input.y)) return;
  const {kind, count, holdMs, toX, toY, durationMs} = input.gesture ?? {};
  const gesture = kind === 'click' ? {kind, count, holdMs}
    : kind === 'drag' ? {kind, toX, toY, durationMs}
    : kind === 'move' ? {kind} : undefined;
  if (gesture) return {x:input.x, y:input.y, gesture};
}

// The authenticated Worker stream carries only operation metadata. One root
// turn owns the display; each native submit has its own monotonically ordered
// access, even when one tool call submits many operations.
export function computerVisuals(ctx, config, owner, send) {
  const views = new Map();
  const waiting = new Map();
  const preferences = {reducedMotion:false, previewBlocked:false};
  const boundary = agent => ctx.agents.turnBoundaryOf(agent.session).openTurnStartSeq;
  const current = row => views.get(row.agent.id) === row && ctx.agents.get(row.agent.id) === row.agent;
  const live = row => current(row) && boundary(row.agent) === row.start;
  const publish = (row, kind, data, id) => {
    try {
      send({kind:'computer-visual', id, request:{generation:config.generation},
        visual:{session:row.agent.id, engine:row.engine, turn:row.turn, lifetime:row.lifetime,
          title:row.title, summary:row.summary, ...row.engine === 'official' && preferences,
          ...data, kind}});
      return true;
    } catch { return false; } // Presentation loss is not an input failure.
  };
  function end(row) {
    if (!row || !views.delete(row.agent.id)) return;
    if (row.engine === 'official') publish(row, 'ended');
    for (const pending of waiting.values()) if (pending.row === row) pending.finish();
  }
  function reset() {
    for (const row of views.values()) end(row);
  }
  function follow(scope, name, key) {
    const preference = scope[name];
    const update = () => {
      preferences[key] = preference.blocked.get();
      for (const row of views.values()) if (row.engine === 'official') publish(row, 'status');
    };
    scope.effect(() => preference.register());
    scope.effect(() => preference.onChange(update));
    update();
  }
  if (config.officialVisuals === 'true') {
    ctx.inject(['cuaEnabled','cuaPreviewPreference','cuaAnimationPreference'], scope => {
      follow(scope, 'cuaPreviewPreference', 'previewBlocked');
      follow(scope, 'cuaAnimationPreference', 'reducedMotion');
      scope.effect(() => reset);
    });
    ctx.on('cua/operation-submit', ({sessionId, method, target, finished}) => {
      if (!target?.appId || (!windowId(target.windowId) && method !== 'activate' && method !== 'show')) return;
      const actor = ctx.agents.get(sessionId);
      if (!actor) return;
      let agent;
      try { agent = owner({agent:actor}); } catch { return; }
      const start = boundary(agent), actorStart = boundary(actor);
      if (start == null || actorStart == null) return;
      let row = views.get(agent.id);
      if (!row || row.agent !== agent || row.start !== start) {
        end(row);
        const title = ctx.sessionProjections?.snapshot(agent.session).values.title;
        row = {agent, start, engine:'official', turn:randomUUID(), sequence:0, title:clean(title?.title ?? title)};
        views.set(agent.id, row);
      }
      const access = {actorSession:actor.id, sequence:++row.sequence, action:method,
        app:clean(target.appName), windowId:windowId(target.windowId)};
      row.pending = {actor, actorStart, access};
      if (access.windowId) publish(row, 'access', access);
      void finished.then(result => {
        if (!live(row) || row.pending?.access !== access) return;
        row.pending = undefined;
        // Only activate and show can resolve their window after submission.
        if (!access.windowId && (method === 'activate' || method === 'show')) {
          access.windowId = windowId(result.windowId);
          if (access.windowId) publish(row, 'access', access);
        }
        if (access.windowId) publish(row, 'settled', access);
      });
    });
    ctx.on('cua/operation-prepare', ({sessionId, method, windowId:target, input}) => {
      const point = pointer(input);
      if (!point || !windowId(target)) return;
      const actor = ctx.agents.get(sessionId);
      let agent;
      try { agent = owner({agent:actor}); } catch { return; }
      const row = views.get(agent.id), access = row?.pending?.access;
      if (!access || !live(row) || row.pending.actor !== actor || row.pending.actorStart !== boundary(actor) || access.action !== method ||
          access.windowId !== windowId(target)) return;
      const data = {...access, ...point};
      if (preferences.reducedMotion) { publish(row, 'point', data); return; }
      // Completion means "post the input now", never "the input succeeded".
      return new Promise(resolve => {
        const id = randomUUID();
        const finish = () => { clearTimeout(timer); waiting.delete(id); resolve(); };
        const timer = setTimeout(finish, 400);
        waiting.set(id, {row, finish});
        if (!publish(row, 'point', data, id)) finish();
      });
    });
  }
  return {
    reset,
    resume(id) { waiting.get(id)?.finish(); },
    observeAuv(agent, request) {
      if (!currentAgent(agent)) return;
      const {turn,lifetime,title} = request;
      views.set(agent.id, {agent,engine:'auv',turn,lifetime,title:clean(title)});
    },
    session(session, event) {
      const row = views.get(session.id);
      if (!row || row.agent.session !== session) return;
      if (event.type === 'turn/end') { end(row); return; }
      if (event.type === 'session/title') row.title = clean(event.data.title);
      else if (event.type === 'assistant/message' && !event.data.interrupted) {
        const blocks = event.data.message?.content;
        if (!Array.isArray(blocks)) return;
        const summary = clean(blocks.filter(b => b?.type === 'text').map(b => clean(b.text, 240)).join(' '), 240);
        if (!summary) return;
        row.summary = summary;
      } else return;
      publish(row, 'status');
    },
    dispose(agent) {
      const row = views.get(agent.id);
      if (row?.agent === agent) end(row);
    },
    cancel({session,turn}) {
      const row = views.get(session);
      if (row?.engine !== 'official' || row.turn !== turn || !live(row) || row.agent.status !== 'running') return false;
      return ctx.get('sessionController')?.cancel({sessionId:session}).accepted === true;
    },
  };
  function currentAgent(agent) { return ctx.agents.get(agent.id) === agent; }
}
