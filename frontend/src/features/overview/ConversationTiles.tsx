import {createMemo, For, Show} from "solid-js";
import type {DashboardCallbacks, DashboardData, DashboardSession, DashboardState} from "../../dashboard-model";
import {
  canOpenSession,
  clamp,
  known,
  NODE_ANGLES,
  ORBIT,
  reducedMotion,
  sessionsKnown,
  tileAvailability,
  tileTitle,
  toolCategories,
  type OverviewFormatters,
  type Translator,
} from "./format";

export interface OverviewTileContext {
  data: () => DashboardData;
  callbacks: DashboardCallbacks;
  pending: () => boolean;
  t: Translator;
  fmt: OverviewFormatters;
  onAction: (action: string) => void;
}

export function Dot(props: {state: string}) {
  return <span class={`dash-dot dash-${props.state}`} aria-hidden="true" />;
}

export function EmptyState(props: {message: string}) {
  return <div class="dash-empty">{props.message}</div>;
}

export function AvailabilityBadge(props: {state: "partial" | "unavailable" | null; t: Translator}) {
  return (
    <Show when={props.state}>
      {(state) => (
        <span
          class="dash-availability"
          title={state() === "partial" ? props.t("overview.partialHint") : undefined}
        >
          {state() === "partial" ? props.t("overview.partial") : props.t("overview.unavailable")}
        </span>
      )}
    </Show>
  );
}

export function OrbitTile(props: {ctx: OverviewTileContext}) {
  const data = () => props.ctx.data();
  const {t, fmt} = props.ctx;

  const sessions = () => data().sessions?.items;
  const live = createMemo(() => sessions()?.filter((s) => s.state === "running" || s.state === "waiting") ?? []);
  const results = createMemo(() => sessions()?.filter((s) => s.state === "completed" || s.state === "interrupted") ?? []);
  const scheduled = createMemo(() => sessions()?.filter((s) => s.state === "scheduled") ?? []);
  const running = () => data().host?.state === "running";
  const down = () => data().host?.state === "stopped" || data().host?.state === "failed";
  const isSessionsKnown = () => sessionsKnown(data());

  const count = (state: DashboardState) =>
    state === "completed" && known(data().output?.completed)
      ? fmt.num(data().output!.completed)
      : isSessionsKnown()
        ? fmt.num(sessions()!.filter((s) => s.state === state).length)
        : "—";

  const animated = () => running() && live().length > 0 && !reducedMotion();

  const orbitNodes = createMemo(() => {
    const items: Array<{session: DashboardSession; ring: number; index: number; total: number}> = [];
    const l = live().slice(0, 6);
    const r = results().slice(0, 7);
    const sc = scheduled().slice(0, 4);
    l.forEach((session, index) => items.push({session, ring: 0, index, total: l.length}));
    r.forEach((session, index) => items.push({session, ring: 1, index, total: r.length}));
    sc.forEach((session, index) => items.push({session, ring: 2, index, total: sc.length}));
    return items;
  });

  const headline = () => {
    if (down()) return t("overview.core.stopped");
    if (!running()) return t("overview.core.unknown");
    if (!isSessionsKnown()) return t("overview.unavailable");
    return live().length ? t("overview.core.active", {count: live().length}) : t("overview.core.idle");
  };

  const subline = () => {
    if (!isSessionsKnown()) return "";
    return !live().length && !results().length
      ? t("overview.core.emptyPeriod")
      : t("overview.core.done", {count: count("completed")});
  };

  const orbClass = () => (down() ? "dash-down" : animated() ? "dash-orb-active" : "dash-orb-idle");
  const title = () => tileTitle(data(), "orbit", t);
  const cometPath = `M${ORBIT.cx + ORBIT.rx[0]} ${ORBIT.cy} a${ORBIT.rx[0]} ${ORBIT.ry[0]} 0 1 1 -${ORBIT.rx[0] * 2} 0 a${ORBIT.rx[0]} ${ORBIT.ry[0]} 0 1 1 ${ORBIT.rx[0] * 2} 0`;

  return (
    <>
      <div class="dash-orbit-heading">
        <h2>{title()}</h2>
        <AvailabilityBadge state={tileAvailability(data(), "orbit")} t={t} />
        <div class="dash-counts">
          <For each={["running", "waiting", "completed", "interrupted"] as DashboardState[]}>
            {(state) => (
              <span>
                <Dot state={state} />
                {t(`overview.state.${state}`)} <b>{count(state)}</b>
              </span>
            )}
          </For>
        </div>
      </div>
      <svg class="dash-orbit" viewBox="0 0 800 500" role="img" aria-label={title()}>
        <For each={[0, 1, 2]}>
          {(i) => (
            <ellipse
              class={`dash-ring ${i === 2 ? "dash-scheduled" : ""}`}
              cx={ORBIT.cx}
              cy={ORBIT.cy}
              rx={ORBIT.rx[i]}
              ry={ORBIT.ry[i]}
            />
          )}
        </For>
        <Show when={animated()}>
          <circle class="dash-comet" r="3">
            <animateMotion dur="12s" repeatCount="indefinite" path={cometPath} />
          </circle>
        </Show>
        <For each={orbitNodes()}>
          {(entry) => {
            const s = entry.session;
            const degrees = NODE_ANGLES[entry.ring][entry.index] ?? -100 + (entry.index * 360) / Math.max(entry.total, 1);
            const angle = (degrees * Math.PI) / 180;
            const x = ORBIT.cx + ORBIT.rx[entry.ring] * Math.cos(angle);
            const y = ORBIT.cy + ORBIT.ry[entry.ring] * Math.sin(angle);
            const nearEdge = Math.abs(x - ORBIT.cx) > 220;
            const right = x >= ORBIT.cx !== nearEdge;
            const labelX = x + (right ? 14 : -14);
            const anchor = right ? "start" : "end";
            const sub =
              s.state === "scheduled"
                ? t("overview.runtime.next", {time: fmt.when(s.nextRunAt)})
                : `${t(`overview.state.${s.state}`)} · ${fmt.when(s.updatedAt)}`;
            const shortTitle = s.title.length > 18 ? `${s.title.slice(0, 17)}…` : s.title;
            const openable = () => s.state !== "scheduled" && canOpenSession(data(), props.ctx.callbacks, s.id);
            const trigger = () => {
              if (openable() && !props.ctx.pending()) props.ctx.onAction(`session:${s.id}`);
            };
            return (
              <g
                class={`dash-node dash-${s.state}`}
                role={openable() ? "button" : undefined}
                tabindex={openable() ? 0 : undefined}
                data-action={openable() ? `session:${s.id}` : undefined}
                aria-disabled={openable() && props.ctx.pending() ? "true" : undefined}
                aria-label={`${s.title} · ${sub}`}
                onClick={trigger}
                onKeyDown={(e) => {
                  if ((e.key === "Enter" || e.key === " ") && openable()) {
                    e.preventDefault();
                    if (!e.repeat) trigger();
                  }
                }}
              >
                <title>{`${s.title} · ${sub}`}</title>
                <circle class="dash-halo" cx={x} cy={y} r={entry.ring === 0 ? 17 : 13} />
                <circle class="dash-node-core" cx={x} cy={y} r={entry.ring === 0 ? 8 : 5.5} />
                <text class="dash-node-label" x={labelX} y={y - 2} text-anchor={anchor}>
                  {shortTitle}
                </text>
                <text class="dash-node-sub" x={labelX} y={y + 14} text-anchor={anchor}>
                  {sub}
                </text>
              </g>
            );
          }}
        </For>
      </svg>
      <div class="dash-core-wrap">
        <div class={`dash-orb ${orbClass()}`} />
        <strong>{headline()}</strong>
        <Show when={subline()}>
          <span>{subline()}</span>
        </Show>
      </div>
    </>
  );
}

export function OutputTile(props: {ctx: OverviewTileContext}) {
  const {t, fmt} = props.ctx;
  const output = () => props.ctx.data().output;

  const toolGroups = createMemo(() => {
    const calls = output()?.toolCalls;
    if (!calls?.length) return [];
    const groups = new Map<string, {count: number; names: string[]}>();
    for (const call of calls) {
      const category = toolCategories.find(([, pattern]) => pattern.test(call.name))?.[0] ?? "other";
      const group = groups.get(category) ?? {count: 0, names: []};
      group.count += call.count;
      group.names.push(`${call.name} ${call.count}`);
      groups.set(category, group);
    }
    return Array.from(groups.entries()).sort((a, b) => b[1].count - a[1].count);
  });

  const totalTools = createMemo(() => toolGroups().reduce((sum, [, g]) => sum + g.count, 0));

  return (
    <Show when={output()} fallback={<EmptyState message={t("overview.noData")} />}>
      {(o) => {
        const hasLines = () => known(o().addedLines) || known(o().removedLines);
        const durParts = () => fmt.shortDurationParts(o().agentSeconds);
        return (
          <>
            <div class="dash-stats4">
              <div>
                <b>{fmt.num(o().completed)}</b>
                <span>{t("overview.output.completed")}</span>
              </div>
              <div>
                <b class="dash-duration">
                  <Show when={durParts()} fallback="—">
                    {(parts) => (
                      <For each={parts()}>
                        {(part) => (part.type === "unit" ? <small>{part.value}</small> : part.value)}
                      </For>
                    )}
                  </Show>
                </b>
                <span>{t("overview.output.agentWork")}</span>
              </div>
              <div>
                <b>{fmt.num(o().changedFiles)}</b>
                <span>{t("overview.output.files")}</span>
              </div>
              <div>
                <b class="dash-lines">
                  <Show when={hasLines()} fallback="—">
                    <span class="dash-positive">+{fmt.num(o().addedLines ?? 0)}</span>{" "}
                    <span class="dash-negative">−{fmt.num(o().removedLines ?? 0)}</span>
                  </Show>
                </b>
                <span>{t("overview.output.lines")}</span>
              </div>
            </div>
            <Show when={toolGroups().length > 0}>
              <div class="dash-tool-mix">
                <div class="dash-tool-caption">
                  <span>{t("overview.output.calls", {count: fmt.num(totalTools())})}</span>
                  <span>{t("overview.output.failure", {rate: fmt.percent(o().toolFailureRate)})}</span>
                </div>
                <div class="dash-segbar">
                  <For each={toolGroups()}>
                    {([id, g], i) => (
                      <i
                        class={`dash-tool-${i()}`}
                        style={{flex: String(g.count)}}
                        title={`${t(`overview.tool.${id}`)} ${g.count}\n${g.names.join("\n")}`}
                      />
                    )}
                  </For>
                </div>
                <div class="dash-legend">
                  <For each={toolGroups()}>
                    {([id, g], i) => (
                      <span title={g.names.join("\n")}>
                        <i class={`dash-tool-${i()}`} />
                        {t(`overview.tool.${id}`)} <b>{fmt.num(g.count)}</b>
                      </span>
                    )}
                  </For>
                </div>
              </div>
            </Show>
          </>
        );
      }}
    </Show>
  );
}

export function ResultsTile(props: {ctx: OverviewTileContext}) {
  const {t, fmt} = props.ctx;
  const data = () => props.ctx.data();
  const items = createMemo(() =>
    sessionsKnown(data())
      ? data().sessions!.items.filter((s) => s.state === "completed" || s.state === "interrupted").slice(0, 3)
      : null,
  );

  return (
    <Show when={items()} fallback={<EmptyState message={t("overview.noData")} />}>
      {(list) => (
        <Show when={list().length > 0} fallback={<EmptyState message={t("overview.noResults")} />}>
          <div class="dash-results">
            <For each={list()}>
              {(s) => {
                const openable = () => canOpenSession(data(), props.ctx.callbacks, s.id);
                return (
                  <div class="dash-result">
                    <Dot state={s.state} />
                    <div class="dash-result-text">
                      <button
                        type="button"
                        class="dash-text-button"
                        data-action={openable() ? `session:${s.id}` : undefined}
                        disabled={!openable()}
                        aria-disabled={openable() && props.ctx.pending() ? "true" : undefined}
                        onClick={() => openable() && !props.ctx.pending() && props.ctx.onAction(`session:${s.id}`)}
                      >
                        {s.title}
                      </button>
                      <p>{s.summary || t(`overview.state.${s.state}`)}</p>
                    </div>
                    <Show
                      when={s.state === "interrupted" && openable()}
                      fallback={<time>{fmt.when(s.updatedAt)}</time>}
                    >
                      <button
                        type="button"
                        class="button button-compact"
                        data-action={`session:${s.id}`}
                        data-focus-key={`continue:${s.id}`}
                        aria-disabled={props.ctx.pending() ? "true" : undefined}
                        onClick={() => !props.ctx.pending() && props.ctx.onAction(`session:${s.id}`)}
                      >
                        {t("overview.continue")}
                      </button>
                    </Show>
                  </div>
                );
              }}
            </For>
          </div>
        </Show>
      )}
    </Show>
  );
}

export function TimelineTile(props: {ctx: OverviewTileContext}) {
  const {t, fmt} = props.ctx;
  const data = () => props.ctx.data();

  const model = createMemo(() => {
    const raw = data().events;
    if (!raw) return null;
    const now = Date.parse(data().now || new Date().toISOString());
    const start = new Date(now);
    start.setHours(0, 0, 0, 0);
    if (data().period === "week") start.setDate(start.getDate() - ((start.getDay() + 6) % 7));
    if (data().period === "month") start.setDate(1);
    const end = new Date(start);
    if (data().period === "month") end.setMonth(end.getMonth() + 1);
    else end.setDate(end.getDate() + (data().period === "week" ? 7 : 1));
    const events = raw.filter((e) => Date.parse(e.at) >= start.getTime() && Date.parse(e.at) < end.getTime());
    const wide = data().period === "week" || data().period === "month";
    const times = events.map((e) => Date.parse(e.at));
    const from = wide ? start.getTime() : Math.min(...times, now) - 3600000;
    const to = wide ? end.getTime() : Math.max(...times, now) + 3600000;
    const x = (at: number) => clamp(((at - from) / (to - from)) * 100);
    const label = (at: number) => (wide ? fmt.day(at) : fmt.clock(new Date(at).toISOString()));
    return {events, wide, now, from, to, x, label};
  });

  return (
    <Show when={model()} fallback={<EmptyState message={t("overview.noData")} />}>
      {(m) => (
        <Show when={m().events.length > 0} fallback={<EmptyState message={t("overview.noEvents")} />}>
          <div class="dash-timeline">
            <div class="dash-timeline-line" />
            <div class="dash-timeline-past" style={{width: `${m().x(m().now)}%`}} />
            <For each={m().events}>
              {(e) => {
                const at = Date.parse(e.at);
                const text = `${m().wide ? fmt.day(at) + " " : ""}${fmt.clock(e.at)} · ${e.source} · ${e.title}${e.description ? ` · ${e.description}` : ""}`;
                const openable = () => !!e.sessionId && canOpenSession(data(), props.ctx.callbacks, e.sessionId);
                return (
                  <Show
                    when={openable()}
                    fallback={
                      <span
                        role="img"
                        class={`dash-event dash-${e.state || "info"}`}
                        style={{left: `${m().x(at)}%`}}
                        title={text}
                        aria-label={text}
                      />
                    }
                  >
                    <button
                      type="button"
                      class={`dash-event dash-${e.state || "info"}`}
                      style={{left: `${m().x(at)}%`}}
                      title={text}
                      aria-label={text}
                      data-action={`session:${e.sessionId}`}
                      data-focus-key={`event:${e.id}`}
                      aria-disabled={props.ctx.pending() ? "true" : undefined}
                      onClick={() => !props.ctx.pending() && props.ctx.onAction(`session:${e.sessionId}`)}
                    />
                  </Show>
                );
              }}
            </For>
            <span class="dash-now" style={{left: `${m().x(m().now)}%`}} />
            <span
              class="dash-now-label"
              style={{left: `${Math.min(84, Math.max(16, m().x(m().now)))}%`}}
            >{`${t("overview.now")} ${m().label(m().now)}`}</span>
            <div class="dash-time-axis">
              <span>{m().label(m().from)}</span>
              <span>{m().label(m().to)}</span>
            </div>
          </div>
        </Show>
      )}
    </Show>
  );
}
