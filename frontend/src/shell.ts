import {mountOverview} from "./overview-controller";
import {mountQuickStart} from "./features/quickstart/QuickStartOverlay";
import {shouldShowQuickStart} from "./first-run-setup";
import "./ui/overview-shell.css";
import {Browser, Events, Window} from "@wailsio/runtime";
import {bridgeOrigin} from "../../internal/desktopbridge/origin-policy";
import {HostService, SettingsService, ShellService} from "../bindings/github.com/local/dsh-work/internal/desktopclient";
import {UpdateAction} from "../bindings/github.com/local/dsh-work/internal/daemon/models";
import {currentAppearance, subscribeAppearance} from "./core/theme/appearance";
import {fetchCapabilities, subscribeCapabilities} from "./core/capabilities";
import {copyReport, latestProblem} from "./diagnostics";
import {controlTokenProperty, measureControls} from "./dsh-controls";
import {dshDecorTokens, dshThemeTokens, dshTokenProperty, pageFrame, windowFrame, type Rgba} from "./dsh-theme";
import {currentLocale,subscribeLocale, t} from "./i18n";
import {parseAnswerApprovalCommand, parseFrameMessage} from "./shell-frame";
import {createMenuBar} from "./shell-menu";
import {embeddedBrowserBridge} from "./embedded-browser";
import {createToast} from "./shell-toast";
import {windowKeyAction, type LinkTarget, type MenuAction, type MenuState, type WindowAction} from "./shell-menu-model";
import {icon, type IconName} from "./ui/icons";
import {splashContainer} from "./splash/container";
import {createReveal} from "./splash/reveal";

const links: Record<LinkTarget, string> = {
  "docs": "https://github.com/dsh-work-dev/dsh-work/tree/main/docs",
  "feedback-desktop": "https://github.com/dsh-work-dev/dsh-work/issues",
  "feedback-dsh": "https://github.com/deepseek-ai/deepseek-harness/issues",
};

const windowActions: Record<WindowAction, () => Promise<void>> = {
  "close": () => Window.Close(),
  "zoom-in": () => Window.ZoomIn(),
  "zoom-out": () => Window.ZoomOut(),
  "zoom-reset": () => Window.ZoomReset(),
  "fullscreen": () => Window.ToggleFullscreen(),
};

const report = (what: string) => (error: unknown) => console.warn(`${what} failed`, error);

/** Trusted shell chrome (top bar and menus) around the framed DSH document. */
export function mountShell() {
  document.documentElement.dataset.shell = "true";
  const bar = document.createElement("header");
  bar.className = "shell-bar";
  const brand = document.createElement("div");
  brand.className = "shell-brand";
  const mark = document.createElement("img");
  mark.src = "/branding/dsh-work-appicon.png";
  mark.alt = "DSH Work";
  brand.append(mark);
  const drag = document.createElement("div");
  drag.className = "shell-drag";
  const statusSlot = document.createElement("div");
  statusSlot.className = "shell-status-slot";
  statusSlot.dataset.shellStatusSlot = "true";
  const controls = document.createElement("div");
  controls.className = "shell-controls";
  const modalMask = document.createElement("div");
  modalMask.className = "shell-modal-mask";
  modalMask.setAttribute("aria-hidden", "true");
  modalMask.hidden = true;
  const control = (labelKey: string, name: IconName, action: () => unknown) => {
    const button = document.createElement("button");
    button.type = "button";
    button.dataset.labelKey = labelKey;
    button.setAttribute("aria-label", t(labelKey));
    button.append(icon(name));
    button.addEventListener("click", () => void action());
    controls.append(button);
    return button;
  };
  control("shell.window.minimise", "minus", () => Window.Minimise());
  const maximise = control("shell.window.maximise", "square", () => Window.ToggleMaximise());
  control("shell.window.close", "x", () => Window.Close()).classList.add("shell-close");

  const frame = document.createElement("iframe");
  frame.className = "shell-frame";
  frame.title = "DSH";
  frame.setAttribute("sandbox", "allow-scripts allow-same-origin allow-forms allow-popups allow-downloads allow-modals");
  frame.setAttribute("allow", "microphone; clipboard-read; clipboard-write; fullscreen");
  frame.hidden = true;
  const managerSurface = document.getElementById("manager-surface");
  const hostSurface = document.getElementById("host-surface");

  const isMac = /Mac|iPhone|iPad|iPod/i.test(navigator.platform || navigator.userAgent);
  document.documentElement.dataset.platform = isMac ? "darwin" : "other";
  if (isMac) {
    controls.hidden = true;
    drag.addEventListener("dblclick", () => void Window.ToggleMaximise());
  }
  let menuState: MenuState = {
    lifecycle: "Starting", busy: false, pet: {ready: false, visible: false}, updatePhase: "idle",
    window: {fullscreen: false, zoom: 1}, framed: false, dsh: null,
    appearanceMode: currentAppearance().mode,
    platform: isMac ? "darwin" : "windows",
  };
  let sendCommand: (id: string) => void = () => {};
  let quickStartChecked = false;
  let quickStartDismissed = false;
  let quickStartDispose: (() => void) | undefined;
  let quickStartContainer: HTMLDivElement | undefined;
  const closeQuickStart = () => {
    quickStartDismissed = true;
    quickStartDispose?.();
    quickStartDispose = undefined;
    quickStartContainer?.remove();
    quickStartContainer = undefined;
    void embeddedBrowser.setOcclusion("quickstart", false).catch(report("resume browser"));
  };
  const openQuickStart = (reopened = false) => {
    if (quickStartContainer) return;
    if (settingsOpen) closeSettingsPanel();
    const container = document.createElement("div");
    container.className = "quickstart-host";
    document.body.append(container);
    quickStartContainer = container;
    void embeddedBrowser.setOcclusion("quickstart", true).catch(report("pause browser"));
    quickStartDispose = mountQuickStart(
      container,
      () => {
        closeQuickStart();
        if (!frame.hidden) frame.contentWindow?.focus();
      },
      {reopened},
    );
  };
  const maybeShowQuickStart = () => {
    if (quickStartChecked || quickStartDismissed) return;
    quickStartChecked = true;
    void SettingsService.GetQuickStartCompleted()
      .then((completed) => {
        if (!shouldShowQuickStart({framed: menuState.framed, quickStartCompleted: completed, dismissed: quickStartDismissed})) return;
        openQuickStart(false);
      })
      .catch(report("check quick start state"));
  };
  const setMenu = (patch: Partial<MenuState>) => {
    menuState = {...menuState, ...patch};
    menuBar.render(menuState);
    if (patch.framed) maybeShowQuickStart();
  };
  const refreshPet = async () => {
    try {
      setMenu({pet: await ShellService.GetPet()});
    } catch (error) {
      console.warn("pet state unavailable", error);
    }
  };
  const toast = createToast();
  const copyDiagnostics = async () => {
    try {
      await copyReport(await latestProblem());
      toast.show(t("shell.toast.diagnosticsCopied"));
    } catch (error) {
      toast.show(t("shell.toast.diagnosticsFailed"));
      throw error;
    }
  };
  // A check started from the menu reports its outcome here; other phases are shown in About.
  let checkingFromMenu = false;
  const checkUpdates = async () => {
    if (!["idle", "up-to-date", "error"].includes(menuState.updatePhase)) {
      await ShellService.OpenSettings("about");
      return;
    }
    checkingFromMenu = true;
    toast.show(t("about.update.checking"));
    try {
      await HostService.UpdateAction(UpdateAction.UpdateActionCheck);
    } catch (error) {
      checkingFromMenu = false;
      toast.show(t("about.update.error"));
      throw error;
    }
  };
  const reportCheck = (update: {phase?: string; targetVersion?: string}) => {
    if (!checkingFromMenu || update.phase === "checking") return;
    checkingFromMenu = false;
    if (update.phase === "up-to-date") toast.show(t("about.update.upToDate"));
    else if (update.phase === "available" || update.phase === "ready") toast.show(t("about.update.available", {version: update.targetVersion ?? ""}));
    else if (update.phase === "error") toast.show(t("about.update.error"));
  };
  const runWindow = async (action: WindowAction) => {
    await windowActions[action]();
    await syncWindow();
    if (action.startsWith("zoom")) await ShellService.SaveZoom(menuState.window.zoom);
  };
  const busyAction = async (work: () => Promise<unknown>) => {
    if (menuState.busy) return;
    setMenu({busy: true});
    try {
      await work();
    } catch (error) {
      console.warn("menu action failed", error);
    } finally {
      setMenu({busy: false});
    }
  };
  const run = (action: MenuAction) => {
    switch (action.kind) {
      case "window": void runWindow(action.action).catch(report(action.action)); break;
      case "link": void Browser.OpenURL(links[action.target]).catch(report("open link")); break;
      case "devtools": void Window.OpenDevTools().catch(report("developer tools")); break;
      case "diagnostics": void copyDiagnostics().catch(report("copy diagnostics")); break;
      case "settings": void ShellService.OpenSettings(action.section).catch(report("open settings")); break;
      case "appearance-mode": void SettingsService.SetAppearance(currentAppearance().theme, action.mode).catch(report("set appearance mode")); break;
      case "update": void checkUpdates().catch(report("check updates")); break;
      case "about": void ShellService.OpenSettings("about"); break;
      case "pet": void busyAction(async () => { menuState.pet = await ShellService.SetPetVisible(!menuState.pet.visible); }); break;
      case "refresh": reloadFrame(); break;
      case "restart": void busyAction(async () => { menuState.lifecycle = (await HostService.Restart()).state; }); break;
      case "quit": void busyAction(() => HostService.Quit()); break;
      case "quickstart": openQuickStart(true); break;
      // A DSH command shows its result in DSH, so Settings steps aside.
      case "dsh": closeOverview(); closeSettingsPanel(); sendCommand(action.id); break;
    }
  };
  const menuBar = createMenuBar(t, run, (id, bounds, refresh) => {
    if (refresh && id === "view") { void refreshPet(); void syncWindow(); }
    return embeddedBrowser.menuOverlaps(bounds);
  }, () => {
    if (settingsOpen) document.getElementById("manager-title")?.focus();
    else if (overviewOpen) focusOverview();
    else if (frame.hidden) hostSurface?.focus();
    else frame.contentWindow?.focus();
  }, () => { void embeddedBrowser.closeMenu().catch(report("resume browser")); });
  const settingsButton = document.createElement("button");
  settingsButton.type = "button";
  settingsButton.className = "shell-utility-button";
  settingsButton.dataset.shellUtility = "settings";
  settingsButton.append(icon("settings"));
  const labelSettingsButton = () => {
    const label = t("shell.menu.settings");
    settingsButton.title = label;
    settingsButton.setAttribute("aria-label", label);
  };
  labelSettingsButton();
  settingsButton.addEventListener("click", () => void ShellService.OpenSettings("themes").catch(report("open settings")));
  menuBar.render(menuState);
  bar.append(brand, menuBar.element, statusSlot, drag, settingsButton, modalMask, controls);
  document.body.prepend(bar);
  document.body.append(toast.element);
  document.body.append(frame);

  const embeddedBrowser=embeddedBrowserBridge(frame);
  Events.On("browser-display-changed", () => embeddedBrowser.layoutChanged(true));
  let settingsRound=0;
  let overviewOpen = false;
  let sidebarWidth = 0;
  // Offline comes from the Host lifecycle and is forwarded to DSH's sidebar badge.
  let overviewOffline = true;
  let overview: ReturnType<typeof mountOverview> | undefined;
  const overviewPanel = document.createElement("section");
  overviewPanel.className = "overview-shell"; overviewPanel.hidden = true;
  const overviewContent = document.createElement("div"); overviewPanel.append(overviewContent);
  document.body.append(overviewPanel);
  let settingsOpen = false;
  let overviewVisit = 0;
  let externalSessionRequest = "";
  let overviewReturnSelector = "";
  overviewPanel.tabIndex = -1;
  const focusOverview = (selector = "") => {
    const target = selector ? overviewPanel.querySelector<HTMLElement>(selector) : null;
    (target && !target.matches(":disabled") ? target : overviewPanel).focus({preventScroll:true});
  };
  let dshModal = {active: false, background: "", blur: ""};
  const sendFrameMessage = (message: Record<string, unknown>) => {
    const src = frame.getAttribute("src");
    if (!src) return;
    const origin=bridgeOrigin(src);if(!origin)return;
    frame.contentWindow?.postMessage({version: 1, ...message}, origin);
  };
  const syncOverview = () => {
    overviewPanel.hidden = !overviewOpen || settingsOpen;
    const activeSidebarWidth = frame.hidden ? 0 : sidebarWidth;
    overviewPanel.style.left = `${activeSidebarWidth}px`;
    document.documentElement.style.setProperty("--shell-sidebar-width", `${activeSidebarWidth}px`);
    overview?.setVisible(overviewOpen && !settingsOpen);
    if (hostSurface) {
      hostSurface.inert = settingsOpen || overviewOpen;
      if (settingsOpen || overviewOpen) hostSurface.setAttribute("aria-hidden","true");
      else hostSurface.removeAttribute("aria-hidden");
    }
    updateModalMask();
  };
  let overviewRequest = 0;
  let overviewOpening = false;
  const closeOverview = () => {
    overviewRequest++;
    overviewOpening = false;
    overviewOpen = false;
    syncOverview();
    sendFrameMessage({type:"dsh-work/overview-closed"});
    void embeddedBrowser.setOcclusion("overview", false).catch(report("resume browser"));
  };
  const openOverview = () => {
    const request = ++overviewRequest;
    overviewOpening = true;
    const covered = embeddedBrowser.setOcclusion("overview", true);
    // Transfer pending intent only after holding the new occlusion source.
    // An already visible Settings panel stays until Overview is ready.
    if (!settingsOpen) closeSettingsPanel();
    else ++settingsRound;
    void covered.then(() => {
      if (request !== overviewRequest) return;
      overviewOpening = false;
      closeSettingsPanel();
      overviewVisit++;
      externalSessionRequest = "";
      overviewOpen = true;
      syncOverview();
      sendFrameMessage({type:"dsh-work/overview-opened"});
      focusOverview();
    }, error => {
      if (request === overviewRequest) closeOverview();
      report("pause browser")(error);
    });
  };
  const syncOverviewBadge = () => {
    sendFrameMessage({type:"dsh-work/overview-badge",offline:overviewOffline});
  };
  // Overview navigation is local to this window; Pet commands acknowledge the daemon.
  const sessionRequests = new Map<string, (error?: string) => void>();
  overview = mountOverview(overviewContent, {
    openSession: sessionId => new Promise<void>((resolve,reject) => {
      if (frame.hidden || !frame.getAttribute("src")) { reject(new Error(t("overview.sessionUnavailable"))); return; }
      const id = "overview:" + crypto.randomUUID();
      const visit = overviewVisit;
      const finish = (error?: string) => {
        clearTimeout(timer); sessionRequests.delete(id);
        if (error) reject(new Error(t("overview.sessionUnavailable")));
        else {if (visit === overviewVisit && overviewOpen && !settingsOpen) closeOverview(); resolve();}
      };
      const timer = window.setTimeout(() => finish("timeout"), 10000);
      sessionRequests.set(id, finish);
      sendFrameMessage({type:"dsh-work/open-session", id, sessionId});
    }),
  });
  Events.On("lifecycle", event => {
    overviewOffline = (event.data as {state?: string} | undefined)?.state !== "Ready";
    syncOverviewBadge();
  });
  void HostService.GetWorkspaceStatus().then(status => {overviewOffline = status.state !== "Ready";syncOverviewBadge();}).catch(() => {});
  window.addEventListener("dsh-work:overview-open",openOverview);
  // Any CSS colour (color-mix, transparent, nested var()) resolved to RGBA by painting one pixel.
  const pixel = document.createElement("canvas").getContext("2d", {willReadFrequently: true});
  const resolveColor = (value: string): Rgba | undefined => {
    if (!pixel || !CSS.supports("color", value)) return undefined;
    pixel.clearRect(0, 0, 1, 1);
    pixel.fillStyle = value;
    pixel.fillRect(0, 0, 1, 1);
    const data = pixel.getImageData(0, 0, 1, 1).data;
    return [data[0], data[1], data[2], data[3] / 255];
  };
  // dsh-work decides the window frame (title bar and DSH sidebar) from its own
  // theme, paints its title bar with it and sends DSH the same frame and tokens.
  const sendAppearance = () => {
    const root = document.documentElement;
    const style = getComputedStyle(root);
    const read = (name: string) => style.getPropertyValue(name).trim();
    const setFrame = (prefix: string, values: Record<string, string> | undefined) => {
      for (const [key, name] of Object.entries({fill: "bg", text: "fg", hover: "hover", active: "active", activeText: "active-fg"})) {
        const value = values?.[key];
        if (value) root.style.setProperty(`${prefix}-${name}`, value);
        else root.style.removeProperty(`${prefix}-${name}`);
      }
    };
    setFrame("--shell-page", pageFrame(read, resolveColor));
    setFrame("--shell-frame", windowFrame(read, resolveColor));
    const mode = root.dataset.theme === "dark" ? "dark" : "light";
    if (root.dataset.themeId === "dsh") {
      sendFrameMessage({type: "dsh-work/appearance", mode, tokens: {}});
      return;
    }
    const supports = (property: string, value: string) => CSS.supports(property, value);
    const tokens = dshThemeTokens(read, supports, resolveColor);
    // A probe resolves theme borders (shorthands, nested var()) to a width and colour.
    const probe = document.createElement("div");
    probe.style.cssText = "position:absolute;visibility:hidden;pointer-events:none";
    document.body.append(probe);
    const border = (name: string) => {
      probe.style.border = `var(${name})`;
      const computed = getComputedStyle(probe);
      const width = computed.borderTopWidth;
      const invisible = computed.borderTopStyle === "none" || parseFloat(width) === 0 || resolveColor(computed.borderTopColor)?.[3] === 0;
      return invisible ? undefined : {width, color: computed.borderTopColor};
    };
    for (const [name, value] of Object.entries(dshDecorTokens(read, border))) if (supports(dshTokenProperty(name), value)) tokens[name] = value;
    probe.remove();
    for (const [name, value] of Object.entries(measureControls(document, read))) if (supports(controlTokenProperty(name), value)) tokens[name] = value;
    sendFrameMessage({type: "dsh-work/appearance", mode, tokens});
  };
  let previewCovered: boolean | undefined;
  const syncPreviewCoverage = () => {
    const covered = settingsOpen || overviewOpen || dshModal.active || frame.hidden || !!document.querySelector("dialog[open]");
    if (covered === previewCovered) return;
    previewCovered = covered;
    void ShellService.SetPreviewCovered(covered).catch(report("update preview visibility"));
  };
  document.addEventListener("toggle", event => {
    if (event.target instanceof HTMLDialogElement) syncPreviewCoverage();
  }, true);
  const updateModalMask = () => {
    syncPreviewCoverage();
    const visible = dshModal.active && !settingsOpen && !overviewOpen;
    modalMask.hidden = !visible;
    if (visible) {
      modalMask.style.removeProperty("--shell-modal-mask");
      modalMask.style.removeProperty("--shell-modal-blur");
      if (CSS.supports("color", dshModal.background)) modalMask.style.setProperty("--shell-modal-mask", dshModal.background);
      if (CSS.supports("backdrop-filter", dshModal.blur)) modalMask.style.setProperty("--shell-modal-blur", dshModal.blur);
      menuBar.close();
    } else {
      modalMask.style.removeProperty("--shell-modal-mask");
      modalMask.style.removeProperty("--shell-modal-blur");
    }
  };
  const applySettingsPanel = () => {
    if (!settingsOpen) {
      overviewVisit++;
      externalSessionRequest = "";
      overviewReturnSelector = "";
      const active = document.activeElement;
      if (overviewOpen && active instanceof HTMLElement && overviewPanel.contains(active) && active.dataset.action) {
        const tile = active.closest<HTMLElement>("[data-tile]")?.dataset.tile;
        overviewReturnSelector = (tile ? `[data-tile="${CSS.escape(tile)}"] ` : "") + `[data-action="${CSS.escape(active.dataset.action)}"]`;
      }
    }
    settingsOpen = true;
    syncOverview();
    managerSurface?.removeAttribute("hidden");
    if (hostSurface) {
      hostSurface.inert = true;
      hostSurface.setAttribute("aria-hidden", "true");
    }
    frame.inert = true;
    frame.setAttribute("aria-hidden", "true");
    menuBar.close();
    updateModalMask();
    requestAnimationFrame(() => document.getElementById("manager-title")?.focus({focusVisible: false} as FocusOptions));
  };
  const openSettingsPanel = () => {
    const round = ++settingsRound;
    const covered = embeddedBrowser.setOcclusion("settings", true);
    if (overviewOpening) closeOverview();
    void covered.then(() => {
      if (round === settingsRound) applySettingsPanel();
    }, error => {
      if (round !== settingsRound) return;
      void embeddedBrowser.setOcclusion("settings", false).catch(report("resume browser"));
      report("pause browser")(error);
    });
  };
  const closeSettingsPanel = () => {
    settingsRound++;
    if (!settingsOpen) {void embeddedBrowser.setOcclusion("settings",false).catch(report("resume browser"));return;}
    settingsOpen = false;
    syncOverview();
    void embeddedBrowser.setOcclusion("settings",false).catch(report("resume browser"));
    managerSurface?.setAttribute("hidden", "");
    if (hostSurface) {
      hostSurface.inert = overviewOpen;
      if (!overviewOpen) hostSurface.removeAttribute("aria-hidden");
    }
    frame.inert = false;
    frame.removeAttribute("aria-hidden");
    updateModalMask();
    if (overviewOpen) focusOverview(overviewReturnSelector);
    else if (frame.hidden) hostSurface?.focus();
    else frame.contentWindow?.focus();
  };
  const clearDshModal = () => {
    dshModal = {active: false, background: "", blur: ""};
    void embeddedBrowser.setOcclusion("dsh-modal",false).catch(report("resume browser"));
    void embeddedBrowser.setOcclusion("provider-modal",false).catch(report("resume browser"));
    updateModalMask();
  };
  modalMask.addEventListener("click", () => {
    sendFrameMessage({type: "dsh-work/modal-mask-click"});
    frame.contentWindow?.focus();
  });
  window.addEventListener("dsh-work:settings-open", openSettingsPanel);
  window.addEventListener("dsh-work:settings-close", closeSettingsPanel);
  window.addEventListener("dsh-work:open-quickstart", () => openQuickStart(true));
  window.addEventListener("dsh-work:appearance", sendAppearance);
  sendAppearance();

  let linkOpenTarget: "external" | "embedded" = "external";
  let embeddedBrowserAvailable = false;
  const sendLinkPolicy = () => {
    const target = linkOpenTarget === "embedded" && embeddedBrowserAvailable ? "embedded" : "external";
    sendFrameMessage({type: "dsh-work/link-policy", target});
  };
  const applySettingsLinkTarget = (value: unknown) => {
    const raw = (value as {linkOpenTarget?: unknown} | undefined)?.linkOpenTarget;
    linkOpenTarget = raw === "embedded" ? "embedded" : "external";
    sendLinkPolicy();
  };
  Events.On("settings", event => applySettingsLinkTarget(event.data));
  subscribeCapabilities(caps => {
    embeddedBrowserAvailable = Boolean(caps?.embeddedBrowser?.available);
    sendLinkPolicy();
  });
  void SettingsService.GetSettings().then(applySettingsLinkTarget).catch(() => {});
  void fetchCapabilities().then(caps => {
    embeddedBrowserAvailable = Boolean(caps?.embeddedBrowser?.available);
    sendLinkPolicy();
  }).catch(() => {});
  Events.On("settings-close", closeSettingsPanel);
  Events.On("shell-menu-action", event => {
    const action = typeof event.data === "string" ? event.data : "";
    switch (action) {
      case "check-updates": run({kind: "update"}); break;
      case "open-quickstart": run({kind: "quickstart"}); break;
      case "restart": run({kind: "restart"}); break;
      case "quit": run({kind: "quit"}); break;
      case "refresh": run({kind: "refresh"}); break;
      case "zoom-in": run({kind: "window", action: "zoom-in"}); break;
      case "zoom-out": run({kind: "window", action: "zoom-out"}); break;
      case "zoom-reset": run({kind: "window", action: "zoom-reset"}); break;
      case "fullscreen": run({kind: "window", action: "fullscreen"}); break;
      case "copy-diagnostics": run({kind: "diagnostics"}); break;
      case "devtools": run({kind: "devtools"}); break;
    }
  });
  if (new URLSearchParams(window.location.search).get("section") === "overview") openOverview();
  else if (new URLSearchParams(window.location.search).has("section")) openSettingsPanel();

  subscribeLocale(() => {
    menuBar.render(menuState);
    labelSettingsButton();
    controls.querySelectorAll<HTMLElement>("[data-label-key]").forEach(button => button.setAttribute("aria-label", t(button.dataset.labelKey!)));
    void syncMaximised();
  });
  subscribeAppearance(appearance => setMenu({appearanceMode: appearance.mode}));
  Events.On("lifecycle", event => setMenu({lifecycle: String((event.data as {state?: string} | undefined)?.state ?? menuState.lifecycle)}));
  Events.On("update-state", event => {
    const update = (event.data ?? {}) as {phase?: string; targetVersion?: string};
    setMenu({updatePhase: String(update.phase ?? "idle")});
    reportCheck(update);
  });
  void HostService.GetStatus().then(status => setMenu({lifecycle: status.state})).catch(() => {});
  void HostService.GetUpdateState().then(update => setMenu({updatePhase: update.phase})).catch(() => {});
  void refreshPet();

  let frameRevision = 0;
  let eventSeen = false;
  const reducedMotion = () => window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  const startupReveal = createReveal({
    finish: () => splashContainer().finish("ready"),
    fadeOut: () => new Promise<void>(resolve => {
      if (!hostSurface || reducedMotion()) return resolve();
      hostSurface.classList.add("is-leaving");
      window.setTimeout(resolve, 300);
    }),
    hide: () => { hostSurface?.setAttribute("hidden", "true"); hostSurface?.classList.remove("is-leaving"); },
    show: () => { hostSurface?.classList.remove("is-leaving"); hostSurface?.removeAttribute("hidden"); },
    reset: () => splashContainer().reset(),
    dispose: () => splashContainer().dispose(),
    mount: () => {
      const backdrop = document.querySelector<HTMLElement>(".startup-backdrop");
      if (backdrop) void splashContainer().mount(backdrop);
    },
  });
  let desiredWorkerURL="";
  const replaceFrame=(url:string,force=false)=>{
    if(!force&&desiredWorkerURL===url)return;
    if (!url || desiredWorkerURL !== url) {
      syncOverviewBadge();
    }
    desiredWorkerURL=url;
    const revision=++frameRevision, token=crypto.randomUUID();
    // Stop old document messages synchronously. Hide/close ACK precedes either
    // the fallback host or a new iframe document becoming visible.
    clearDshModal();
    const retired=embeddedBrowser.retireDocument(token);
    void retired.then(async candidate=>{
      if(revision!==frameRevision)return;
      if(!url){
        await ShellService.ResetBuiltinComponents();if(revision!==frameRevision)return;
        setMenu({dsh:null,framed:false,sidebarLeftOpen:undefined});
        document.documentElement.removeAttribute("data-shell-framed");frame.hidden=true;frame.removeAttribute("src");syncOverview();startupReveal.restore();return;
      }
      setMenu({dsh:null,sidebarLeftOpen:undefined});
      await ShellService.BeginBuiltinComponents();if(revision!==frameRevision)return;
      const next=new URL(url,location.href);if(candidate)next.hash=(next.hash?next.hash.slice(1)+"&":"")+"__dsh_work_doc="+encodeURIComponent(token);
      frame.src=next.href;embeddedBrowser.activateDocument(token);
      setMenu({framed:true});document.documentElement.setAttribute("data-shell-framed","");frame.hidden=false;syncOverview();startupReveal.reveal();
    }).catch(report("replace DSH page"));
  };
  const show=(url:string)=>replaceFrame(url);
  // Reloads the DSH document only; the Worker keeps running.
  const reloadFrame=()=>{if(desiredWorkerURL)replaceFrame(desiredWorkerURL,true)};
  Events.On("worker-url", event => {
    eventSeen = true;
    show(String(event.data ?? ""));
  });
  Events.On("dsh-open-session", event => {
    const command = event.data as {id?: unknown; sessionId?: unknown; parentSessionId?: unknown} | undefined;
    const src = frame.getAttribute("src");
    if (!src || typeof command?.id !== "string" || typeof command.sessionId !== "string" || typeof command.parentSessionId !== "string") return;
    externalSessionRequest = overviewOpen && !settingsOpen ? command.id : "";
    sendFrameMessage({type: "dsh-work/open-session", id: command.id,
      sessionId: command.sessionId, parentSessionId: command.parentSessionId});
  });
  Events.On("dsh-answer-approval", event => {
    const command = parseAnswerApprovalCommand(event.data);
    const src = frame.getAttribute("src");
    if (!src || !command) return;
    sendFrameMessage({type: "dsh-work/answer-approval", ...command});
  });
  void fetch("/__shell/worker").then(response => response.json()).then((value: {url: string}) => {
    if (!eventSeen) show(value.url);
  }).catch(() => {});

  // Only the framed DSH document talks to the shell: colours, its command catalog and menu keys.
  window.addEventListener("message", event => {
    const src = frame.getAttribute("src");
    const origin=src?bridgeOrigin(src):undefined;
    if (!origin || event.source !== frame.contentWindow || event.origin !== origin) return;
    if(embeddedBrowser.handle(event))return;
    if (event.data?.version === 1) {
      if (event.data.type === "dsh-work/component-ready" && event.data.id === "overview") {
        syncOverviewBadge();
        sendFrameMessage({type:overviewOpen?"dsh-work/overview-opened":"dsh-work/overview-closed"});
        return;
      }
      if (event.data.type === "dsh-work/open-overview") {openOverview();return;}
      if (event.data.type === "dsh-work/overview-activity" && Number.isInteger(event.data.pending) && event.data.pending >= 0 && typeof event.data.running === "boolean") {
        syncOverviewBadge();return;
      }
      if (event.data.type === "dsh-work/close-overview") {closeOverview();return;}
      if (event.data.type === "dsh-work/overview-geometry" && typeof event.data.sidebarWidth === "number" && Number.isFinite(event.data.sidebarWidth)) {
        sidebarWidth=Math.max(0,Math.min(event.data.sidebarWidth,window.innerWidth/2));syncOverview();return;
      }
    }
    const message = parseFrameMessage(event.data,currentLocale());
    if (!message) return;
    if (message.type === "catalog") setMenu({dsh: message.commands});
    else if (message.type === "component-ready") {
      void ShellService.ReportBuiltinComponent(message.id).catch(report(`component ${message.id}`));
      if (message.id === "shell") {
        sendAppearance();
        sendLinkPolicy();
      }
    }
    else if (message.type === "open-session-result") {
      if (message.id.startsWith("overview:")) {sessionRequests.get(message.id)?.(message.error);return;}
      if (message.id === externalSessionRequest) {
        externalSessionRequest = "";
        if (!message.error && overviewOpen && !settingsOpen) closeOverview();
      }
      void ShellService.ReportSessionOpened(message.id, message.error).catch(report("report opened conversation"));
    }
    else if (message.type === "interaction") {
      void ShellService.ReportInteraction(message.report).catch(report("report pending interaction"));
    }
    else if (message.type === "interaction-reset") {
      void ShellService.ResetInteractions(message.instance).catch(report("reset pending interactions"));
    }
    else if (message.type === "sidebar-state") {
      setMenu({sidebarLeftOpen: message.open});
      embeddedBrowser.layoutChanged();
    }
    else if (message.type === "modal-mask") {
      if(!embeddedBrowser.acceptsDocument(event.data?.document))return;
      dshModal = {active: message.active, background: message.background, blur: message.blur};
      void embeddedBrowser.setOcclusion("dsh-modal",dshModal.active).then(updateModalMask,report("pause browser"));
      if (dshModal.active && !settingsOpen && !overviewOpen) frame.contentWindow?.focus();
    }
    else if (message.type === "window-key") void runWindow(message.action).catch(report(message.action));
    // A cancelled save dialog was the user's own choice and needs no message.
    else if (message.type === "account-signout") {
      toast.show(t({pending: "shell.toast.signOutPending", success: "shell.toast.signedOut", error: "shell.toast.signOutFailed"}[message.state]));
    }
    else if (message.type === "export-result") {
      if (message.result !== "cancelled") toast.show(t(message.result === "saved" ? "shell.toast.exportSaved" : "shell.toast.exportFailed"));
    }
    else if (message.type === "command-result") {
      if (!message.handled) toast.show(t("shell.toast.commandFailed", {command: t(`shell.command.${message.id}`)}));
    }
    else if (message.type === "menu-key") menuBar.focus();
  });
  sendCommand = id => {
    sendFrameMessage({type: "dsh-work/command", id});
  };

  // Alt pressed alone or F10 focuses the menu bar, as in a native window.
  let altAlone = false;
  window.addEventListener("keydown", event => {
    if (event.key === "Escape" && settingsOpen && !(event.target instanceof Element && event.target.closest(".shell-menu,.shell-menubar")) && !document.querySelector("dialog[open]")) {
      event.preventDefault();
      closeSettingsPanel();
      return;
    }
    if (dshModal.active && !settingsOpen && !overviewOpen && (event.key === "F10" || event.key === "Alt")) {
      event.preventDefault();
      frame.contentWindow?.focus();
      return;
    }
    if (event.code === "Comma" && !event.altKey && !event.shiftKey && (isMac ? event.metaKey && !event.ctrlKey : event.ctrlKey && !event.metaKey)) {
      event.preventDefault();
      void ShellService.OpenSettings("themes");
      return;
    }
    const windowAction = windowKeyAction(event);
    if (windowAction && !event.defaultPrevented) {
      event.preventDefault();
      void runWindow(windowAction).catch(report(windowAction));
      return;
    }
    if (event.key === "F10" && !event.ctrlKey && !event.altKey && !event.shiftKey && !event.metaKey) {
      event.preventDefault();
      altAlone = false;
      menuBar.focus();
      return;
    }
    altAlone = event.key === "Alt" && !event.repeat;
  }, true);
  window.addEventListener("keyup", event => {
    if (event.key === "Alt" && altAlone) {
      event.preventDefault();
      if (dshModal.active && !settingsOpen && !overviewOpen) frame.contentWindow?.focus();
      else menuBar.focus();
    }
    altAlone = false;
  }, true);

  // Full screen hides the window buttons; 视图 → 全屏 leaves it.
  const syncWindow = async () => {
    const [fullscreen, zoom] = await Promise.all([Window.IsFullscreen(), Window.GetZoom()]);
    const layoutChanged = fullscreen !== menuState.window.fullscreen || zoom !== menuState.window.zoom;
    controls.hidden = fullscreen || isMac;
    document.documentElement.toggleAttribute("data-shell-fullscreen", fullscreen);
    setMenu({window: {fullscreen, zoom}});
    if (layoutChanged) embeddedBrowser.layoutChanged(true);
  };
  const syncMaximised = async () => {
    void syncWindow().catch(() => {});
    const maximised = await Window.IsMaximised();
    maximise.replaceChildren(icon(maximised ? "copy" : "square"));
    maximise.dataset.labelKey = maximised ? "shell.window.restore" : "shell.window.maximise";
    maximise.setAttribute("aria-label", t(maximise.dataset.labelKey));
  };
  window.addEventListener("resize", () => {
    embeddedBrowser.layoutChanged();
    void syncMaximised();
  });
  void syncMaximised();
}
