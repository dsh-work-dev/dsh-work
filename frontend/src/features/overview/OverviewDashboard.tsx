import Sortable from "sortablejs";
import {createEffect, createSignal, For, Show} from "solid-js";
import {render} from "@solidjs/web";
import {useLocale} from "../../core/reactive/solid";
import {
  dashboardLayoutKey,
  defaultDashboardLayout,
  normalizeDashboardLayout,
  type DashboardGroup,
  type DashboardLayout,
  type DashboardTile,
} from "../../dashboard-layout";
import type {
  DashboardCallbacks,
  DashboardData,
  DashboardHandle,
  DashboardPeriod,
  DashboardSettingsSection,
} from "../../dashboard-model";
import {Icon} from "../../design-system/primitives/index";
import {
  AvailabilityBadge,
  OrbitTile,
  OutputTile,
  ResultsTile,
  TimelineTile,
  type OverviewTileContext,
} from "./ConversationTiles";
import {ComputerTile, HealthTile, HostTile, RuntimeTile} from "./EnvironmentTiles";
import {
  canOpenSession,
  computeHostActions,
  createFormatters,
  periods,
  tileAvailability,
  tileSize,
  tileTitle,
} from "./format";
import {CostTile, ModelsTile, TokensTile} from "./UsageTiles";
import "../../ui/dashboard.css";

function loadSavedLayout(): DashboardLayout {
  try {
    return normalizeDashboardLayout(JSON.parse(localStorage.getItem(dashboardLayoutKey) || "null"));
  } catch {
    return defaultDashboardLayout();
  }
}

function swapItems<T>(list: readonly T[], index: number, other: number): T[] | null {
  if (index < 0 || other < 0 || other >= list.length) return null;
  const copy = [...list];
  [copy[index], copy[other]] = [copy[other], copy[index]];
  return copy;
}

interface OverviewDashboardProps {
  data: () => DashboardData;
  callbacks: DashboardCallbacks;
  container: HTMLElement;
  wantedPeriod: () => DashboardPeriod | undefined;
  setWantedPeriod: (period: DashboardPeriod | undefined) => void;
}

function OverviewDashboard(props: OverviewDashboardProps) {
  const {t} = useLocale();
  const [layout, setLayout] = createSignal<DashboardLayout>(loadSavedLayout());
  const [editing, setEditing] = createSignal(false);
  const [pending, setPending] = createSignal(false);
  const [error, setError] = createSignal("");
  let periodRevision = 0;
  let dragging = false;
  const gradientId = `dash-${Math.random().toString(36).slice(2)}`;

  const fmt = createFormatters(props.data, t);
  const actionFailed = (e: unknown) => t("overview.actionFailed", {message: e instanceof Error ? e.message : String(e)});

  function persistLayout(next: DashboardLayout) {
    setLayout(next);
    try {
      localStorage.setItem(dashboardLayoutKey, JSON.stringify(next));
    } catch {
      setError(t("overview.storageFailed"));
    }
  }

  function focusMove(action: string, inverse: string) {
    queueMicrotask(() => {
      for (const candidate of [action, inverse]) {
        const button = props.container.querySelector<HTMLButtonElement>(
          `[data-action="${CSS.escape(candidate)}"]:enabled`,
        );
        if (button) {
          button.focus();
          button.scrollIntoView({block: "nearest", inline: "nearest"});
          break;
        }
      }
    });
  }

  async function choosePeriod(period: DashboardPeriod) {
    if (!props.callbacks.onPeriodChange || period === (props.wantedPeriod() ?? fmt.shownPeriod())) return;
    const revision = ++periodRevision;
    props.setWantedPeriod(period);
    setError("");
    try {
      await props.callbacks.onPeriodChange(period);
    } catch (e) {
      if (revision !== periodRevision) return;
      props.setWantedPeriod(fmt.shownPeriod());
      setError(actionFailed(e));
    }
  }

  async function runAction(action: string) {
    if (dragging) return;
    const [kind, ...rest] = action.split(":");
    const id = rest.join(":");

    if (kind === "period") {
      const period = periods.find((p) => p === id);
      if (period) await choosePeriod(period);
      return;
    }
    if (kind === "edit") {
      setEditing(!editing());
      return;
    }
    if (kind === "reset") {
      setLayout(defaultDashboardLayout());
      setError("");
      try {
        localStorage.removeItem(dashboardLayoutKey);
      } catch {
        setError(t("overview.storageFailed"));
      }
      return;
    }
    if (kind === "group-up" || kind === "group-down") {
      const current = layout();
      const index = current.groups.indexOf(id as DashboardGroup);
      const nextGroups = swapItems(current.groups, index, index + (kind === "group-up" ? -1 : 1));
      if (nextGroups) {
        persistLayout({...current, groups: nextGroups});
        focusMove(action, `group-${kind === "group-up" ? "down" : "up"}:${id}`);
      }
      return;
    }
    if (kind === "tile-up" || kind === "tile-down") {
      const current = layout();
      const owner = current.groups.find((g) => current.tiles[g].includes(id as DashboardTile));
      if (!owner) return;
      const tiles = current.tiles[owner];
      const index = tiles.indexOf(id as DashboardTile);
      const nextTiles = swapItems(tiles, index, index + (kind === "tile-up" ? -1 : 1));
      if (nextTiles) {
        persistLayout({...current, tiles: {...current.tiles, [owner]: nextTiles}});
        focusMove(action, `tile-${kind === "tile-up" ? "down" : "up"}:${id}`);
      }
      return;
    }

    if (pending() || editing()) return;
    const calls: Record<string, (() => void | Promise<void>) | undefined> = {
      ...computeHostActions(props.data(), props.callbacks),
      session: canOpenSession(props.data(), props.callbacks, id) ? () => props.callbacks.onOpenSession?.(id) : undefined,
      settings: () => props.callbacks.onSettings?.(id as DashboardSettingsSection),
    };
    const call = calls[kind];
    if (!call) return;
    setPending(true);
    setError("");
    try {
      await call();
    } catch (e) {
      setError(actionFailed(e));
    } finally {
      setPending(false);
    }
  }

  // Attach SortableJS drag handles only while in edit mode.
  createEffect(
    () => [editing(), layout().groups.join(",")] as const,
    ([isEditing]) => {
      if (!isEditing) return;
      const sortables: Sortable[] = [];
      props.container.querySelectorAll<HTMLElement>(".dashboard-grid").forEach((grid) => {
        const groupId = grid.parentElement?.dataset.group as DashboardGroup | undefined;
        if (!groupId) return;
        sortables.push(
          new Sortable(grid, {
            handle: ".dash-drag-handle",
            draggable: ".dashboard-tile",
            dataIdAttr: "data-tile",
            forceFallback: true,
            fallbackOnBody: true,
            fallbackTolerance: 4,
            animation: 150,
            group: {name: groupId, pull: false, put: false},
            ghostClass: "dash-drag-ghost",
            onChoose: () => {
              dragging = true;
            },
            onUnchoose: () => {
              queueMicrotask(() => {
                dragging = false;
              });
            },
            onEnd: ({oldIndex, newIndex}) => {
              const order = Sortable.get(grid)?.toArray();
              if (order && oldIndex !== newIndex) {
                const current = layout();
                persistLayout({
                  ...current,
                  tiles: {...current.tiles, [groupId]: order as DashboardTile[]},
                });
              }
            },
          }),
        );
      });
      return () => {
        sortables.forEach((s) => s.destroy());
      };
    },
  );

  const ctx: OverviewTileContext = {
    data: props.data,
    callbacks: props.callbacks,
    pending,
    t,
    fmt,
    onAction: (action) => void runAction(action),
  };

  const nowText = () =>
    new Intl.DateTimeFormat(fmt.locale(), {
      month: "short",
      day: "numeric",
      weekday: "short",
      hour: "2-digit",
      minute: "2-digit",
    }).format(new Date(props.data().now || Date.now()));

  const periodLoading = () => props.wantedPeriod() !== undefined && props.wantedPeriod() !== fmt.shownPeriod();

  const noticeText = () => {
    const d = props.data();
    const stale = d.dshStaleAt
      ? t("overview.lastKnown", {
          time: new Intl.DateTimeFormat(fmt.locale(), {dateStyle: "short", timeStyle: "short"}).format(
            new Date(d.dshStaleAt),
          ),
        })
      : "";
    return [stale, d.sourceError].filter(Boolean).join(" · ");
  };

  function renderTileBody(id: DashboardTile) {
    switch (id) {
      case "orbit":
        return <OrbitTile ctx={ctx} />;
      case "output":
        return <OutputTile ctx={ctx} />;
      case "results":
        return <ResultsTile ctx={ctx} />;
      case "timeline":
        return <TimelineTile ctx={ctx} />;
      case "cost":
        return <CostTile ctx={ctx} />;
      case "tokens":
        return <TokensTile ctx={ctx} />;
      case "models":
        return <ModelsTile ctx={ctx} />;
      case "host":
        return <HostTile ctx={ctx} />;
      case "runtime":
        return <RuntimeTile ctx={ctx} />;
      case "computer":
        return <ComputerTile ctx={ctx} gradientId={gradientId} />;
      case "health":
        return <HealthTile ctx={ctx} />;
    }
  }

  return (
    <div class={`dashboard-page ${editing() ? "dash-editing" : ""}`}>
      <div class="dashboard-glow" aria-hidden="true" />
      <header class="dashboard-head">
        <h1>{t("overview.title")}</h1>
        <time>{nowText()}</time>
        <span class="dash-head-spacer" />
        <button
          type="button"
          class={`button button-compact ${editing() ? "button-primary" : ""}`}
          data-action="edit"
          onClick={() => void runAction("edit")}
        >
          {t(editing() ? "overview.done" : "overview.edit")}
        </button>
        <Show when={editing()}>
          <button
            type="button"
            class="button button-compact"
            data-action="reset"
            onClick={() => void runAction("reset")}
          >
            {t("overview.reset")}
          </button>
        </Show>
        <div class="dash-period">
          <For each={periods}>
            {(p) => (
              <button
                type="button"
                data-action={`period:${p}`}
                aria-pressed={fmt.shownPeriod() === p ? "true" : "false"}
                disabled={!props.callbacks.onPeriodChange}
                data-loading={periodLoading() && props.wantedPeriod() === p ? "" : undefined}
                onClick={() => void runAction(`period:${p}`)}
              >
                {t(`overview.period.${p}`)}
              </button>
            )}
          </For>
        </div>
      </header>

      <Show when={noticeText()}>
        <div class="dash-stale">{noticeText()}</div>
      </Show>
      <Show when={error()}>
        <div class="dash-error" role="alert">
          {error()}
        </div>
      </Show>
      <Show when={pending() || periodLoading()}>
        <span class="sr-only" role="status">
          {t("overview.busy")}
        </span>
      </Show>

      <For each={layout().groups}>
        {(groupId, groupIndex) => (
          <section class="dashboard-module-group" data-group={groupId}>
            <header class="dashboard-group-label">
              <h2>{t(`overview.group.${groupId}`)}</h2>
              <span />
              <Show when={editing()}>
                <div class="dash-group-move">
                  <button
                    type="button"
                    class="button button-compact"
                    data-action={`group-up:${groupId}`}
                    disabled={groupIndex() === 0}
                    onClick={() => void runAction(`group-up:${groupId}`)}
                  >
                    {t("overview.moveUp")}
                  </button>
                  <button
                    type="button"
                    class="button button-compact"
                    data-action={`group-down:${groupId}`}
                    disabled={groupIndex() === layout().groups.length - 1}
                    onClick={() => void runAction(`group-down:${groupId}`)}
                  >
                    {t("overview.moveDown")}
                  </button>
                </div>
              </Show>
            </header>
            <div class="dashboard-grid">
              <For each={layout().tiles[groupId]}>
                {(tileId, tileIndex) => {
                  const [cols, rows] = tileSize[tileId];
                  const title = () => tileTitle(props.data(), tileId, t);
                  return (
                    <section
                      class={`dashboard-tile group dash-cols-${cols} dash-rows-${rows} dash-tile-${tileId} ${tileId === "orbit" ? "dash-hero" : ""}`}
                      data-tile={tileId}
                      aria-label={title()}
                    >
                      <Show when={tileId !== "orbit"}>
                        <h2>
                          {title()}
                          <AvailabilityBadge state={tileAvailability(props.data(), tileId)} t={t} />
                        </h2>
                      </Show>
                      <Show when={editing()}>
                        <div class="dash-tile-edit">
                          <span class="dash-drag-handle" aria-hidden="true" title={t("overview.drag")}>
                            <Icon name="sliders-horizontal" />
                          </span>
                          <button
                            type="button"
                            data-action={`tile-up:${tileId}`}
                            aria-label={t("overview.moveEarlier")}
                            disabled={tileIndex() === 0}
                            onClick={() => void runAction(`tile-up:${tileId}`)}
                          >
                            <Icon name="chevron-left" />
                          </button>
                          <button
                            type="button"
                            data-action={`tile-down:${tileId}`}
                            aria-label={t("overview.moveLater")}
                            disabled={tileIndex() === layout().tiles[groupId].length - 1}
                            onClick={() => void runAction(`tile-down:${tileId}`)}
                          >
                            <Icon name="chevron-right" />
                          </button>
                        </div>
                      </Show>
                      <div class="dash-tile-body" inert={editing()}>
                        {renderTileBody(tileId)}
                      </div>
                    </section>
                  );
                }}
              </For>
            </div>
          </section>
        )}
      </For>
    </div>
  );
}

export function mountDashboard(container: HTMLElement, callbacks: DashboardCallbacks = {}): DashboardHandle {
  const [data, setData] = createSignal<DashboardData>({});
  const [wantedPeriod, setWantedPeriod] = createSignal<DashboardPeriod | undefined>(undefined);
  let destroyed = false;

  container.classList.add("dashboard-host");
  container.replaceChildren();

  const dispose = render(
    () => (
      <OverviewDashboard
        data={data}
        callbacks={callbacks}
        container={container}
        wantedPeriod={wantedPeriod}
        setWantedPeriod={setWantedPeriod}
      />
    ),
    container,
  );

  return {
    update(next) {
      if (destroyed) return;
      const wanted = wantedPeriod();
      if (wanted && (next.period ?? "today") !== wanted) return;
      setData(next);
    },
    destroy() {
      if (destroyed) return;
      destroyed = true;
      dispose();
      container.replaceChildren();
      container.classList.remove("dashboard-host");
    },
  };
}
