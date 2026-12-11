// Shell menu bar content as data: host state and the DSH catalog in, menus out.

export const dshMenuCommands: readonly string[] = [
  "session.new", "session.search", "workspace.add", "terminal.new", "browser.new",
  "sidebar.left.toggle", "sidebar.right.toggle", "settings.open", "shortcuts.open",
];

/** Whether the menu can press a DSH command's binding: unbound, or bound in a way it cannot press. */
export type DshCommandState = "ready" | "unbound" | "unavailable";
export interface DshCommand { id: string; keys: string[]; state: DshCommandState }

export type AppearanceModeChoice = "system" | "light" | "dark";

export interface MenuState {
  lifecycle: string;
  busy: boolean;
  pet: {ready: boolean; visible: boolean};
  updatePhase: string;
  /** The workbench window's state; zoom is the WebView factor, 1 at actual size. */
  window: {fullscreen: boolean; zoom: number};
  /** Whether the DSH document is loaded in the frame. */
  framed: boolean;
  /** Reported by the DSH plugin; null until DSH is ready. */
  dsh: Map<string, DshCommand> | null;
  /** Live open state reported by the DSH AppFrame; undefined until its first report. */
  sidebarLeftOpen?: boolean;
  /** Current appearance mode preference for View menu quick switching. */
  appearanceMode?: AppearanceModeChoice;
  /** Host OS platform for native shortcut display ("darwin" uses Command symbols). */
  platform?: "darwin" | "windows" | "linux";
}

export type SettingsSection = "overview" | "settings" | "notifications" | "themes" | "splash" | "pets" | "browser" | "computer" | "runtimes" | "profiles" | "plugins" | "permissions" | "privacy" | "data-directories" | "diagnostics" | "about";
export type WindowAction = "close" | "zoom-in" | "zoom-out" | "zoom-reset" | "fullscreen";
/** Window actions with keys of their own, handled by the shell and forwarded by the DSH plugin. */
export const keyedWindowActions: readonly WindowAction[] = ["zoom-in", "zoom-out", "zoom-reset", "fullscreen"];
const windowKeys: Partial<Record<WindowAction, string[]>> = {
  "zoom-in": ["Ctrl", "+", "="], "zoom-out": ["Ctrl", "+", "-"], "zoom-reset": ["Ctrl", "+", "0"], "fullscreen": ["F11"],
};
const macWindowKeys: Partial<Record<WindowAction, string[]>> = {
  "zoom-in": ["⌘", "="], "zoom-out": ["⌘", "-"], "zoom-reset": ["⌘", "0"], "fullscreen": ["⌃", "⌘", "F"],
};

type KeyFacts = Pick<KeyboardEvent, "code" | "ctrlKey" | "altKey" | "shiftKey" | "metaKey">;

/** The window action a key press asks for; the DSH plugin keeps the same table. */
export function windowKeyAction(event: KeyFacts): WindowAction | undefined {
  if (event.altKey || event.metaKey) return undefined;
  if (!event.ctrlKey) return event.code === "F11" && !event.shiftKey ? "fullscreen" : undefined;
  if (event.code === "Equal" || event.code === "NumpadAdd") return "zoom-in";
  if (event.shiftKey) return undefined;
  if (event.code === "Minus" || event.code === "NumpadSubtract") return "zoom-out";
  if (event.code === "Digit0" || event.code === "Numpad0") return "zoom-reset";
  return undefined;
}
export type LinkTarget = "docs" | "feedback-desktop" | "feedback-dsh";
export type MenuAction =
  | {kind: "settings"; section: SettingsSection} | {kind: "window"; action: WindowAction} | {kind: "link"; target: LinkTarget}
  | {kind: "appearance-mode"; mode: AppearanceModeChoice}
  | {kind: "pet"} | {kind: "refresh"} | {kind: "restart"} | {kind: "quit"} | {kind: "quickstart"}
  | {kind: "update"} | {kind: "about"} | {kind: "diagnostics"} | {kind: "devtools"} | {kind: "dsh"; id: string};
export interface MenuItem { type: "item"; key: string; label: string; enabled: boolean; checked?: boolean; keys?: string[]; hint?: string; action: MenuAction }
export interface MenuSeparator { type: "separator" }
export type MenuEntry = MenuItem | MenuSeparator;
export type MenuId = "file" | "view" | "settings" | "help";
export interface Menu { id: MenuId; label: string; badge: boolean; items: MenuEntry[] }

const updating = new Set(["checking", "downloading", "verifying", "installing"]);
const separator: MenuSeparator = {type: "separator"};

function updateLabelKey(phase: string): string {
  if (phase === "available") return "shell.menu.updateDownload";
  if (phase === "ready") return "shell.menu.updateAvailable";
  return updating.has(phase) ? "shell.menu.updating" : "shell.menu.checkUpdates";
}

export function buildMenus(state: MenuState, t: (key: string) => string): Menu[] {
  const mac = state.platform === "darwin";
  const activeKeys = mac ? macWindowKeys : windowKeys;
  const restartable = !state.busy && state.lifecycle !== "Starting" && state.lifecycle !== "Stopping";
  const quittable = !state.busy && state.lifecycle !== "Stopping";
  const host = (key: string, action: MenuAction, enabled = true): MenuItem => ({type: "item", key, label: t(`shell.menu.${key}`), enabled, action});
  const settings = (section: SettingsSection, label: string): MenuItem => ({
    type: "item", key: `settings.${section}`, label: t(`manager.${label}`), enabled: true,
    action: {kind: "settings", section},
  });
  const appearanceMode = (mode: AppearanceModeChoice): MenuItem => ({
    type: "item", key: `appearance.${mode}`, label: t(`appearance.${mode}`), enabled: true,
    checked: state.appearanceMode === mode,
    action: {kind: "appearance-mode", mode},
  });
  const windowItem = (key: string, action: WindowAction, enabled = true): MenuItem => ({...host(key, {kind: "window", action}, enabled), keys: activeKeys[action]});
  const dsh = (id: string): MenuItem => {
    const command = state.dsh?.get(id);
    const ready = command?.state === "ready";
    return {
      type: "item", key: id, label: t(`shell.command.${id}`), enabled: ready,
      keys: ready ? command.keys : undefined, hint: command && !ready ? t(`shell.menu.${command.state}`) : undefined,
      ...(id === "sidebar.left.toggle" && state.sidebarLeftOpen !== undefined ? {checked: state.sidebarLeftOpen} : {}),
      action: {kind: "dsh", id},
    };
  };
  return [
    {id: "file", label: t("shell.menu.file"), badge: false, items: [
      dsh("session.new"), dsh("session.search"), dsh("workspace.add"),
      separator,
      dsh("terminal.new"), dsh("browser.new"),
      separator,
      host("refresh", {kind: "refresh"}, state.framed),
      host("restart", {kind: "restart"}, restartable),
      separator,
      host("closeWindow", {kind: "window", action: "close"}),
      host("quit", {kind: "quit"}, quittable),
    ]},
    {id: "view", label: t("shell.menu.view"), badge: false, items: [
      settings("overview", "overview"), separator,
      dsh("sidebar.left.toggle"), dsh("sidebar.right.toggle"),
      separator,
      windowItem("zoomIn", "zoom-in"),
      // WebView2 zoom in Wails stops at actual size, so there is nothing below it.
      windowItem("zoomOut", "zoom-out", state.window.zoom > 1),
      windowItem("zoomReset", "zoom-reset", state.window.zoom !== 1),
      {...windowItem("fullscreen", "fullscreen"), checked: state.window.fullscreen},
      separator,
      appearanceMode("system"), appearanceMode("light"), appearanceMode("dark"),
      separator,
      {...host("showPet", {kind: "pet"}, !state.busy && state.pet.ready), checked: state.pet.visible},
    ]},
    {id: "settings", label: t("shell.menu.settings"), badge: false, items: [
      {...host("openSettings", {kind: "settings", section: "themes"}), key: "settings.settings", keys: mac ? ["⌘", ","] : ["Ctrl", "+", ","]},
      separator,
      dsh("settings.open"),
    ]},
    {id: "help", label: t("shell.menu.help"), badge: state.updatePhase === "ready", items: [
      host("docs", {kind: "link", target: "docs"}), dsh("shortcuts.open"),
      {type: "item", key: "quickStart", label: t("general.quickStart"), enabled: true, action: {kind: "quickstart"}},
      separator,
      host("feedbackDesktop", {kind: "link", target: "feedback-desktop"}),
      host("feedbackDsh", {kind: "link", target: "feedback-dsh"}),
      separator,
      {...settings("diagnostics", "diagnostics"), key: "logs", label: t("shell.menu.logs")},
      host("copyDiagnostics", {kind: "diagnostics"}),
      host("devtools", {kind: "devtools"}),
      separator,
      {...host("checkUpdates", {kind: "update"}), key: "update", label: t(updateLabelKey(state.updatePhase))},
      host("about", {kind: "about"}),
    ]},
  ];
}

/** Next item for arrow-key navigation; separators are skipped and focus wraps. */
export function stepItem(items: readonly MenuEntry[], from: number, delta: 1 | -1): number {
  const count = items.length;
  for (let step = 1; step <= count; step++) {
    const index = (((from + delta * step) % count) + count) % count;
    if (items[index].type === "item") return index;
  }
  return from;
}

/** DSH's readable keys already carry their separators ("Ctrl", "+", "B" on Windows; "⌃", "B" on macOS). */
export function formatKeys(keys: readonly string[] | undefined): string {
  return keys?.join("") ?? "";
}
