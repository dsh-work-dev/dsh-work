import type {DashboardTile} from "../../dashboard-layout";
import type {
  DashboardCallbacks,
  DashboardData,
  DashboardPeriod,
} from "../../dashboard-model";

/** Grid span of each tile: columns of 12, rows of 116 px. */
export const tileSize: Record<DashboardTile, [number, number]> = {
  orbit: [7, 4],
  output: [5, 2],
  results: [5, 2],
  timeline: [12, 1],
  cost: [3, 2],
  tokens: [5, 2],
  models: [4, 2],
  host: [4, 3],
  runtime: [4, 3],
  computer: [4, 3],
  health: [12, 1],
};

/** Which data field feeds each tile, for the partial/unavailable marker. */
export const tileSource: Record<DashboardTile, keyof DashboardData> = {
  orbit: "sessions",
  output: "output",
  results: "sessions",
  timeline: "events",
  cost: "cost",
  tokens: "hourlyTokens",
  models: "models",
  host: "host",
  runtime: "runtime",
  computer: "computer",
  health: "health",
};

/** Tool names vary by plugin; the output tile groups them by what the agent was doing. */
export const toolCategories: [string, RegExp][] = [
  ["browser", /browser|web|fetch|navigate/i],
  ["computer", /computer|screen|mouse|keyboard|window/i],
  ["edit", /edit|write|patch|apply|replace|create_file/i],
  ["read", /read|inspect|view|open_file|cat\b|list_dir/i],
  ["search", /grep|glob|search|find/i],
  ["command", /bash|shell|exec|command|terminal|powershell/i],
  ["skill", /skill/i],
];

export const ORBIT = {cx: 400, cy: 250, rx: [180, 290, 365], ry: [110, 175, 220]};
export const NODE_ANGLES = [
  [-30, 150, -90, 90, 30, 210],
  [-118, 28, 205, 112, -62, 165, 350],
  [-40, 140, 40, 220],
];

export const periods: readonly DashboardPeriod[] = ["today", "week", "month"];

export const known = (value: unknown): value is number => typeof value === "number" && Number.isFinite(value);
export const clamp = (value: number) => Math.max(0, Math.min(100, value));
export const reducedMotion = () =>
  typeof window !== "undefined" && window.matchMedia("(prefers-reduced-motion: reduce)").matches;

export type Translator = (key: string, params?: Record<string, string | number>) => string;

export function createFormatters(data: () => DashboardData, t: Translator) {
  const locale = () => data().locale || "zh-CN";
  const num = (value: number | null | undefined, compact = false) =>
    known(value)
      ? new Intl.NumberFormat(locale(), {
          maximumFractionDigits: 1,
          notation: compact ? "compact" : "standard",
        }).format(value)
      : "—";
  const percent = (fraction: number | null | undefined) => (known(fraction) ? `${num(fraction * 100)}%` : "—");
  const gigabytes = (bytes: number | null | undefined) => (known(bytes) ? `${num(bytes / 1024 ** 3)} GB` : "—");
  const memory = (bytes: number | null | undefined) =>
    !known(bytes) ? "—" : bytes >= 1024 ** 3 ? gigabytes(bytes) : `${num(Math.round(bytes / 1024 ** 2))} MB`;
  const clock = (at: string | undefined) =>
    at && !Number.isNaN(Date.parse(at))
      ? new Intl.DateTimeFormat(locale(), {hour: "2-digit", minute: "2-digit"}).format(new Date(at))
      : "—";
  const day = (at: number) => new Intl.DateTimeFormat(locale(), {month: "short", day: "numeric"}).format(new Date(at));
  const sameDay = (at: string | undefined) =>
    !!at && new Date(at).toDateString() === new Date(data().now || Date.now()).toDateString();
  const when = (at: string | undefined) => (!at ? "—" : sameDay(at) ? clock(at) : `${day(Date.parse(at))} ${clock(at)}`);
  const duration = (seconds: number | null | undefined) => {
    if (!known(seconds)) return "—";
    const s = Math.max(0, Math.round(seconds));
    if (s < 60) return t("overview.duration.seconds", {n: s});
    if (s < 3600) return t("overview.duration.minutes", {n: Math.floor(s / 60)});
    if (s < 86400) return t("overview.duration.hours", {h: Math.floor(s / 3600), m: Math.floor((s % 3600) / 60)});
    return t("overview.duration.days", {d: Math.floor(s / 86400), h: Math.floor((s % 86400) / 3600)});
  };
  const shortDurationParts = (seconds: number | null | undefined): Array<{type: string; value: string}> | null => {
    if (!known(seconds)) return null;
    const unit = seconds < 60 ? "second" : seconds < 3600 ? "minute" : "hour";
    const value = unit === "second" ? Math.round(seconds) : unit === "minute" ? Math.floor(seconds / 60) : seconds / 3600;
    return new Intl.NumberFormat(locale(), {style: "unit", unit, unitDisplay: "short", maximumFractionDigits: 1}).formatToParts(value);
  };
  const money = (value: number | null | undefined, currency = "CNY") =>
    known(value) ? new Intl.NumberFormat(locale(), {style: "currency", currency, maximumFractionDigits: 2}).format(value) : "—";
  const shownPeriod = (): DashboardPeriod => data().period ?? "today";
  const periodLabel = () => t(`overview.period.${shownPeriod()}`);

  return {
    locale,
    num,
    percent,
    gigabytes,
    memory,
    clock,
    day,
    sameDay,
    when,
    duration,
    shortDurationParts,
    money,
    shownPeriod,
    periodLabel,
  };
}

export type OverviewFormatters = ReturnType<typeof createFormatters>;

export function sessionsKnown(data: DashboardData): boolean {
  return !!data.sessions && (data.sessions.listCoverage ?? data.availability?.sessions?.state) !== "unavailable";
}

export function canOpenSession(data: DashboardData, callbacks: DashboardCallbacks, id: string | undefined): boolean {
  return (
    !!id &&
    !id.startsWith("schedule:") &&
    !!callbacks.onOpenSession &&
    data.host?.state === "running" &&
    sessionsKnown(data) &&
    !data.dshStaleAt
  );
}

export function computeHostActions(data: DashboardData, callbacks: DashboardCallbacks) {
  const host = data.host;
  const available = !!host && !host.environmentBusy;
  const running = available && host.state === "running";
  const down = available && (host.state === "failed" || host.state === "stopped");
  const point = host?.restorePoint;
  const plugin = host?.suspectPluginId;
  return {
    switch: running ? callbacks.onSwitchEnvironment : undefined,
    save: running && host.canSaveRestorePoint ? callbacks.onSaveRestorePoint : undefined,
    restore: down && point && !point.unavailable && callbacks.onRestore ? () => callbacks.onRestore!(point.id) : undefined,
    retry: down && plugin && callbacks.onDisablePluginAndRetry ? () => callbacks.onDisablePluginAndRetry!(plugin) : undefined,
    upgrade: running && known(data.runtime?.pluginUpdates) && data.runtime!.pluginUpdates! > 0 ? callbacks.onUpgradePlugins : undefined,
  };
}

export function tileTitle(data: DashboardData, tile: DashboardTile, t: Translator): string {
  if (tile === "orbit") return t(`overview.tile.orbit.${data.period || "today"}`);
  if (tile === "tokens" && (data.period === "week" || data.period === "month")) return t("overview.tile.tokensDaily");
  return t(`overview.tile.${tile}`);
}

export function tileAvailability(data: DashboardData, tile: DashboardTile): "partial" | "unavailable" | null {
  const key = tileSource[tile];
  const state = (tile === "orbit" ? data.availability?.orbit?.state : undefined) ?? data.availability?.[key]?.state;
  if (state === "partial") return "partial";
  if (state === "unavailable" || data[key] === undefined) return "unavailable";
  return null;
}
