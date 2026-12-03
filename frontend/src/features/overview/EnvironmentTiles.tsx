import {createMemo, For, Show} from "solid-js";
import {clamp, computeHostActions, known} from "./format";
import {Dot, EmptyState, type OverviewTileContext} from "./ConversationTiles";

function ActionButton(props: {
  label: string;
  action: string;
  enabled: boolean;
  primary?: boolean;
  pending: boolean;
  onAction: (action: string) => void;
}) {
  return (
    <button
      type="button"
      class={`button button-compact ${props.primary ? "button-primary" : ""}`}
      data-action={props.action}
      disabled={!props.enabled}
      aria-disabled={props.enabled && props.pending ? "true" : undefined}
      onClick={() => props.enabled && !props.pending && props.onAction(props.action)}
    >
      {props.label}
    </button>
  );
}

export function HostTile(props: {ctx: OverviewTileContext}) {
  const {t, fmt} = props.ctx;
  const data = () => props.ctx.data();
  const host = () => data().host;
  const allowed = createMemo(() => computeHostActions(data(), props.ctx.callbacks));

  return (
    <Show when={host()} fallback={<EmptyState message={t("overview.noData")} />}>
      {(h) => {
        const down = () => h().state === "failed" || h().state === "stopped";
        const pairs = (): [string, string][] => [
          ["DSH", h().dshVersion || "—"],
          ["Profile", h().profile || "—"],
          ["Node", h().nodeVersion || "—"],
          [t("overview.host.restorePoint"), h().restorePoint ? h().restorePoint!.label : "—"],
        ];
        return (
          <>
            <div class="dash-host-state">
              <span class={`dash-status dash-${h().state}`}>
                <Dot state={h().state} />
                {t(`overview.host.${h().state}`)}
              </span>
              <Show when={h().state === "running"}>
                <strong>{fmt.duration(h().uptimeSeconds)}</strong>
              </Show>
              <Show when={known(h().recoveredCount) && (h().recoveredCount ?? 0) > 0}>
                <span class="dash-label">{t("overview.host.recovered", {count: h().recoveredCount!})}</span>
              </Show>
            </div>
            <Show when={h().failure}>
              <p class="dash-failure">{h().failure}</p>
            </Show>
            <dl class="dash-kv">
              <For each={pairs()}>
                {([k, v]) => (
                  <>
                    <dt>{k}</dt>
                    <dd title={v}>{v}</dd>
                  </>
                )}
              </For>
            </dl>
            <div class="dash-actions">
              <Show
                when={down()}
                fallback={
                  <>
                    <ActionButton
                      label={t("overview.host.switch")}
                      action="switch"
                      enabled={!!allowed().switch}
                      pending={props.ctx.pending()}
                      onAction={props.ctx.onAction}
                    />
                    <ActionButton
                      label={t("overview.host.save")}
                      action="save"
                      enabled={!!allowed().save}
                      pending={props.ctx.pending()}
                      onAction={props.ctx.onAction}
                    />
                  </>
                }
              >
                <ActionButton
                  label={t("overview.host.retry")}
                  action="retry"
                  enabled={!!allowed().retry}
                  primary
                  pending={props.ctx.pending()}
                  onAction={props.ctx.onAction}
                />
                <ActionButton
                  label={t("overview.host.restore")}
                  action="restore"
                  enabled={!!allowed().restore}
                  pending={props.ctx.pending()}
                  onAction={props.ctx.onAction}
                />
              </Show>
            </div>
            <div class="dash-capabilities">
              <For each={["browser", "computer", "pet", "notification"] as const}>
                {(id) => {
                  const cap = () => h().capabilities?.find((item) => item.id === id);
                  const state = () => cap()?.state ?? "unknown";
                  const section = id === "pet" ? "pets" : id === "notification" ? "notifications" : id;
                  const canOpen = () => !!props.ctx.callbacks.onSettings;
                  return (
                    <button
                      type="button"
                      class={`dash-capability dash-capability-${state()}`}
                      data-action={`settings:${section}`}
                      disabled={!canOpen()}
                      aria-disabled={canOpen() && props.ctx.pending() ? "true" : undefined}
                      title={cap()?.detail || ""}
                      onClick={() => canOpen() && !props.ctx.pending() && props.ctx.onAction(`settings:${section}`)}
                    >
                      <Dot state={state() === "ready" ? "ok" : state() === "error" ? "error" : "unknown"} />
                      <span>{t(`overview.cap.${id}`)}</span>
                      <small>{cap()?.detail || t(`overview.cap.${state()}`)}</small>
                    </button>
                  );
                }}
              </For>
            </div>
          </>
        );
      }}
    </Show>
  );
}

export function RuntimeTile(props: {ctx: OverviewTileContext}) {
  const {t, fmt} = props.ctx;
  const data = () => props.ctx.data();
  const runtime = () => data().runtime;
  const allowed = createMemo(() => computeHostActions(data(), props.ctx.callbacks));

  return (
    <Show when={runtime()} fallback={<EmptyState message={t("overview.noData")} />}>
      {(r) => (
        <>
          <div class="dash-trio">
            <div>
              <strong>{fmt.num(r().plugins)}</strong>
              <span>
                {t("overview.runtime.plugins")}
                {known(r().disabledPlugins) && r().disabledPlugins
                  ? ` · ${t("overview.runtime.pluginsDetail", {disabled: r().disabledPlugins!})}`
                  : ""}
              </span>
              <Show when={known(r().pluginUpdates) && (r().pluginUpdates ?? 0) > 0}>
                <em class="dash-warning-text">{t("overview.runtime.updates", {count: r().pluginUpdates!})}</em>
              </Show>
            </div>
            <div>
              <strong>{fmt.num(r().skills)}</strong>
              <span>{t("overview.runtime.skills")}</span>
            </div>
            <div>
              <strong>{fmt.num(r().scheduled)}</strong>
              <span>{t("overview.runtime.scheduled")}</span>
              <Show when={r().nextScheduledAt}>
                <em>{t("overview.runtime.next", {time: fmt.when(r().nextScheduledAt)})}</em>
              </Show>
            </div>
          </div>
          <div class="dash-label dash-subhead">{t("overview.runtime.workspaces")}</div>
          <Show
            when={r().workspaces && r().workspaces!.length > 0}
            fallback={<EmptyState message={t("overview.noData")} />}
          >
            <div class="dash-workspaces">
              <For each={(r().workspaces ?? []).slice(0, 4)}>
                {(w) => {
                  const status = !known(w.changedFiles)
                    ? t("overview.runtime.gitUnavailable")
                    : w.changedFiles
                      ? t("overview.runtime.changed", {count: w.changedFiles})
                      : t("overview.runtime.clean");
                  return (
                    <div>
                      <span class="dash-workspace-name" title={w.name}>
                        {w.name}
                        <Show when={w.branch}>
                          <small>{w.branch}</small>
                        </Show>
                      </span>
                      <span class={w.changedFiles ? "dash-warning-text" : undefined}>{status}</span>
                    </div>
                  );
                }}
              </For>
            </div>
          </Show>
          <div class="dash-actions dash-push-bottom">
            <ActionButton
              label={t("overview.runtime.upgrade")}
              action="upgrade"
              enabled={!!allowed().upgrade}
              primary
              pending={props.ctx.pending()}
              onAction={props.ctx.onAction}
            />
            <ActionButton
              label={t("overview.runtime.manage")}
              action="settings:plugins"
              enabled={!!props.ctx.callbacks.onSettings}
              pending={props.ctx.pending()}
              onAction={props.ctx.onAction}
            />
          </div>
        </>
      )}
    </Show>
  );
}

function Gauge(props: {
  value: number | null | undefined;
  agent: number | null | undefined;
  label: string;
  caption: string;
  id: string;
  unavailableText: string;
}) {
  const arc = "M15 61 A35 35 0 1 1 75 61";
  const total = () => (known(props.value) ? Math.round(clamp(props.value!)) : null);
  return (
    <div class="dash-gauge">
      <svg viewBox="0 0 90 70" role="img" aria-label={`${props.label} ${total() === null ? props.unavailableText : `${total()}%`}`}>
        <defs>
          <linearGradient id={props.id}>
            <stop stop-color="var(--dash-agent-a)" />
            <stop offset="1" stop-color="var(--dash-agent-b)" />
          </linearGradient>
        </defs>
        <path class="dash-gauge-track" d={arc} pathLength="100" />
        <Show when={total()}>
          <path class="dash-gauge-value" d={arc} pathLength="100" stroke-dasharray={`${total()} 200`} />
        </Show>
        <Show when={known(props.agent) && (props.agent ?? 0) > 0}>
          <path
            class="dash-gauge-agent"
            d={arc}
            pathLength="100"
            stroke={`url(#${props.id})`}
            stroke-dasharray={`${clamp(props.agent!)} 200`}
          />
        </Show>
        <text x="45" y="50" text-anchor="middle">
          {total() === null ? "—" : `${total()}%`}
        </text>
      </svg>
      <strong>{props.label}</strong>
      <span>{props.caption}</span>
    </div>
  );
}

export function ComputerTile(props: {ctx: OverviewTileContext; gradientId: string}) {
  const {t, fmt} = props.ctx;
  const data = () => props.ctx.data();
  const pc = () => data().computer;

  const share = (part: number | null | undefined, whole: number | null | undefined) =>
    known(part) && known(whole) && whole > 0 ? (part / whole) * 100 : null;

  return (
    <Show when={pc()} fallback={<EmptyState message={t("overview.noData")} />}>
      {(c) => {
        const memoryShare = () => share(c().memoryUsedBytes, c().memoryTotalBytes);
        const agentMemoryShare = () => share(c().agentMemoryBytes, c().memoryTotalBytes);
        const diskShare = () => share(c().diskUsedBytes, c().diskTotalBytes);
        const free = () =>
          known(c().diskTotalBytes) && known(c().diskUsedBytes)
            ? fmt.gigabytes(c().diskTotalBytes! - c().diskUsedBytes!)
            : "—";

        const sparkPoints = createMemo(() => {
          const end = Date.parse(c().sampledAt || data().now || new Date().toISOString());
          const start = end - 3600000;
          const history = (c().cpuHistory ?? [])
            .map((p) => ({at: Date.parse(p.at), percent: p.percent}))
            .filter((p) => p.at >= start && p.at <= end && known(p.percent))
            .sort((a, b) => a.at - b.at);
          if (history.length <= 1) return "";
          return history.map((p) => `${(p.at - start) / 12000},${35 - clamp(p.percent) * 0.34}`).join(" ");
        });

        const processes = createMemo(() =>
          c().processes
            ?.filter((p) => !/^conhost(\.exe)?$/i.test(p.name))
            .sort((a, b) => (b.memoryBytes ?? 0) - (a.memoryBytes ?? 0))
            .slice(0, 4),
        );

        return (
          <>
            <div class="dash-gauges">
              <Gauge
                value={c().cpuPercent}
                agent={c().agentCpuPercent}
                label="CPU"
                caption={known(c().agentCpuPercent) ? t("overview.pc.agent", {value: `${fmt.num(c().agentCpuPercent)}%`}) : ""}
                id={`${props.gradientId}-cpu`}
                unavailableText={t("overview.unavailable")}
              />
              <Gauge
                value={memoryShare()}
                agent={agentMemoryShare()}
                label={t("overview.pc.memory")}
                caption={`${fmt.gigabytes(c().memoryUsedBytes)} / ${fmt.gigabytes(c().memoryTotalBytes)}`}
                id={`${props.gradientId}-mem`}
                unavailableText={t("overview.unavailable")}
              />
              <Gauge
                value={diskShare()}
                agent={null}
                label={c().diskLabel || t("overview.pc.disk")}
                caption={t("overview.pc.free", {size: free()})}
                id={`${props.gradientId}-disk`}
                unavailableText={t("overview.unavailable")}
              />
            </div>
            <Show when={sparkPoints()}>
              <div class="dash-spark-row">
                <span class="dash-label">{t("overview.pc.trend")}</span>
                <svg class="dash-spark" viewBox="0 0 300 36" preserveAspectRatio="none" role="img" aria-label={t("overview.pc.trend")}>
                  <line x1="0" y1="35" x2="300" y2="35" />
                  <polyline points={sparkPoints()} />
                </svg>
              </div>
            </Show>
            <Show when={processes()}>
              {(list) => (
                <>
                  <div class="dash-label dash-subhead">{t("overview.pc.processes")}</div>
                  <div class="dash-processes">
                    <Show
                      when={list().length > 0}
                      fallback={<div class="dash-muted-row">{t("overview.pc.noProcesses")}</div>}
                    >
                      <For each={list()}>
                        {(p) => (
                          <div>
                            <span title={`${p.name} · PID ${p.pid}`}>
                              {p.name.replace(/\.exe$/i, "")}
                              <Show when={p.role}>
                                <small>{p.role}</small>
                              </Show>
                            </span>
                            <span>
                              {known(p.cpuPercent) ? `${fmt.num(p.cpuPercent)}%` : "—"} · {fmt.memory(p.memoryBytes)}
                            </span>
                          </div>
                        )}
                      </For>
                    </Show>
                  </div>
                </>
              )}
            </Show>
          </>
        );
      }}
    </Show>
  );
}

export function HealthTile(props: {ctx: OverviewTileContext}) {
  const {t} = props.ctx;
  const data = () => props.ctx.data();
  const canOpen = () => !!props.ctx.callbacks.onSettings;

  return (
    <div class="dash-health">
      <For each={["diagnostics", "updates", "storage", "browser", "privacy"] as const}>
        {(id) => {
          const item = () => data().health?.find((entry) => entry.id === id);
          const state = () => item()?.state || "unknown";
          const summary = () => item()?.summary || t("overview.unavailable");
          return (
            <Show
              when={id !== "privacy"}
              fallback={
                <div class={`dash-health-item dash-health-readonly dash-health-${state()}`}>
                  <Dot state={state()} />
                  <strong>{t(`overview.health.${id}`)}</strong>
                  <span>{summary()}</span>
                </div>
              }
            >
              <button
                type="button"
                class={`dash-health-item dash-health-${state()}`}
                data-action={`settings:${id}`}
                disabled={!canOpen()}
                aria-disabled={canOpen() && props.ctx.pending() ? "true" : undefined}
                onClick={() => canOpen() && !props.ctx.pending() && props.ctx.onAction(`settings:${id}`)}
              >
                <Dot state={state()} />
                <strong>{t(`overview.health.${id}`)}</strong>
                <span>{summary()}</span>
              </button>
            </Show>
          );
        }}
      </For>
    </div>
  );
}
