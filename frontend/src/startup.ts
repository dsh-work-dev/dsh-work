import {mountRestorePoints} from "./restore-points";
import {Events} from "@wailsio/runtime";
import {AutomationService, EmbeddedBrowserService, HostService, ManagerService, PetSettingsService} from "../bindings/github.com/local/dsh-work/internal/desktopclient";
import {NodeSelectionKind, type Snapshot} from "../bindings/github.com/local/dsh-work/internal/dshmanager";
import type {OperationStatus} from "../bindings/github.com/local/dsh-work/internal/acquisition/models";
import type {InstallProgress} from "../bindings/github.com/local/dsh-work/internal/embeddedbrowser/distribution/models";
import {runningLaunchSelection, startupProfileName, type FaultPlugin, type LifecycleStatus} from "./lifecycle";
import {acquisitionPreparation, runtimePreparationText, formatRuntimeBytes} from "./acquisition-view";
import {mountOperationLog} from "./operation-log";
import {applyLocale, subscribeLocale, t} from "./i18n";
import {latestProblem, reportOnGitHub} from "./diagnostics";
import {currentStep, publicSteps, startupAttention, stepStates, type StepInput} from "./splash/steps";
import {splashContainer} from "./splash/container";
import {fetchCapabilities, subscribeCapabilities, type Capabilities} from "./core/capabilities";
import {defaultSetupAddonSelections, isUnconfiguredFirstRun, resolveSetupAddonVisibility, shouldShowFirstRunSetup} from "./first-run-setup";

export function mountHost() {
  const element = <T extends HTMLElement>(id: string) => document.getElementById(id) as T;
  const node = element<HTMLSelectElement>("startup-node");
  const dsh = element<HTMLSelectElement>("startup-dsh");
  const retry = element<HTMLButtonElement>("retry");
  const cancel = element<HTMLButtonElement>("cancel");
  const downloadNode = element<HTMLButtonElement>("download-node");
  const downloadDsh = element<HTMLButtonElement>("download-dsh");
  const releases = element<HTMLButtonElement>("refresh-releases");
  const errorPanel = element("startup-action-error");
  const output = element("startup-output");
  const resolution = element("startup-resolution");
  const diagnostics = element("startup-diagnostics");
  const restoreDialog = element<HTMLDialogElement>("startup-restore-dialog");
  const restoreButton = element<HTMLButtonElement>("open-startup-restore");
  const startupSetup = element("startup-setup");
  const setupBackRow = element("setup-back-row");
  const setupBack = element<HTMLButtonElement>("setup-back");
  const setupAutoStart = element<HTMLButtonElement>("setup-auto-start");
  const setupCustomize = element<HTMLButtonElement>("setup-customize");
  const setupUseExisting = element<HTMLButtonElement>("setup-use-existing");
  const setupAddonBrowserRow = element("setup-addon-browser-row");
  const setupAddonBrowser = element<HTMLInputElement>("setup-addon-browser");
  const setupAddonComputer = element<HTMLInputElement>("setup-addon-computer");
  const setupComputerModes = element("setup-computer-modes");
  const setupComputerModeOfficial = element<HTMLInputElement>("setup-computer-mode-official");
  const setupComputerModeAuv = element<HTMLInputElement>("setup-computer-mode-auv");
  const setupAddonPet = element<HTMLInputElement>("setup-addon-pet");
  let logsRequested = false;
  const copy = element<HTMLButtonElement>("copy-startup-output");
  const panels = {node: element("startup-node-progress"), dsh: element("startup-dsh-progress")};
  const logs = {node: mountOperationLog(panels.node), dsh: mountOperationLog(panels.dsh)};
  let snapshot: Snapshot | undefined;
  let capabilities: Capabilities | undefined;
  let status: LifecycleStatus = {state: "Starting", phase: "configuration", canRetry: false, canCancel: true};
  let connectionFailed = false;
  let busy = false;
  let acquiring = false;
  let cancelRequested = false;
  let polling = false;
  let disposed = false;
  let customizeMode = false;
  const setupSelections = defaultSetupAddonSelections();
  let selectedNode = "";
  let selectedRuntime = "";
  let lastError = "";
  let lastPhase = "configuration";
  let acquisitionKind: "node" | "dsh" | undefined;
  let acquisitionWithin: number | null = null;
  let starting: ReturnType<typeof ManagerService.SetRunContext> | undefined;
  const progressMessage = element("startup-progress-message");
  const splash = splashContainer();
  const backdrop = document.querySelector<HTMLElement>(".startup-backdrop")!;
  const panel = element("startup-panel");
  const drawer = element("startup-drawer");
  let panelOpen = false;
  let panelRevision = 0;
  void splash.mount(backdrop);
  function setPanel(open: boolean) {
    if (open === panelOpen) return;
    panelOpen = open;
    const revision = ++panelRevision;
    if (open) {
      void splash.finish("failed").then(() => {
        if (revision !== panelRevision) return;
        panel.hidden = false;
        panel.append(diagnostics);
        requestAnimationFrame(() => element("app-title").focus({preventScroll: true}));
      });
    } else {
      panel.hidden = true;
      drawer.append(diagnostics);
      splash.reset();
    }
  }
  const pluginFault = element("startup-plugin-fault");
  const pluginFaultTitle = element("startup-plugin-fault-title");
  const pluginFaultList = element("startup-plugin-fault-list");
  const pluginFaultActions = element("startup-plugin-fault-actions");
  const disablePlugins = element<HTMLButtonElement>("startup-disable-plugins");

  // A failed Worker has no live PluginManager connection, so recovery offers
  // a persisted bundle disable or uninstall of the failed profile's plugins
  // before retrying startup. Plugins named in the output come first.
  function renderPluginFault(plugins: FaultPlugin[]) {
    pluginFault.hidden = plugins.length === 0;
    const titleKey = plugins.some(plugin => plugin.suspected) ? "fault.title" : "fault.titleProfile";
    pluginFaultTitle.dataset.i18n = titleKey;
    pluginFaultTitle.textContent = t(titleKey);
    pluginFaultList.replaceChildren(...plugins.map(plugin => {
      const row = document.createElement("li");
      row.className = "row";
      const text = document.createElement("div");
      text.className = "row-main";
      const name = document.createElement("strong");
      const label = document.createElement("span");
      label.className = "mono";
      label.textContent = plugin.package;
      name.append(label);
      if (plugin.suspected) name.append(tag(t("fault.suspected")));
      if (!plugin.enabled) name.append(tag(t("value.pluginDisabled")));
      text.append(name);
      row.append(text);
      if (plugin.enabled) {
        const disable = document.createElement("button");
        disable.type = "button";
        disable.className = "button button-compact";
        disable.textContent = t("action.disable");
        disable.disabled = busy;
        disable.addEventListener("click", () => void resolvePluginFault(plugin.package, "disable"));
        row.append(disable);
      }
      const remove = document.createElement("button");
      remove.type = "button";
      remove.className = "button button-compact button-quiet";
      remove.textContent = t("action.remove");
      remove.disabled = busy;
      remove.addEventListener("click", () => void resolvePluginFault(plugin.package, "remove"));
      row.append(remove);
      return row;
    }));
    pluginFaultActions.hidden = plugins.filter(plugin => plugin.enabled).length < 2;
    disablePlugins.disabled = busy;
  }

  function tag(label: string) {
    const span = document.createElement("span");
    span.className = "tag";
    span.textContent = label;
    return span;
  }

  function resolvePluginFault(plugin: string, operation: "disable" | "remove") {
    if (!window.confirm(t(operation === "disable" ? "fault.confirmDisable" : "fault.confirmRemove", {plugin}))) return;
    return action(async () => {
      status = await (operation === "disable"
        ? HostService.DisableFaultPlugin(plugin)
        : HostService.RemoveFaultPlugin(plugin)) as LifecycleStatus;
      await prepareAndStart();
    });
  }

  disablePlugins.addEventListener("click", () => {
    const count = status.pluginFault?.plugins.filter(plugin => plugin.enabled).length ?? 0;
    if (!window.confirm(t("fault.confirmDisableAll", {count}))) return;
    void action(async () => {
      status = await HostService.DisableFaultPlugins() as LifecycleStatus;
      await prepareAndStart();
    });
  });

  const installedNode = () => selectedNode === "system" ? !!snapshot?.systemNode : !!snapshot?.nodes?.some(n => n.id === selectedNode && n.installed && n.verified);
  const installedRuntime = () => snapshot?.runtimes?.find(r => r.id === selectedRuntime && r.installed);
  const downloadableVersion = () => snapshot?.dshReleases?.some(r => r.version === selectedVersion());
  const selectedVersion = () => snapshot?.runtimes?.find(r => r.id === selectedRuntime)?.version ?? snapshot?.dshReleases?.find(r => `dsh-${r.version}` === selectedRuntime)?.version;
  const active = () => status.state === "Starting" || status.state === "Stopping" || status.state === "Ready";

  function renderSetupAddons() {
    const vis = resolveSetupAddonVisibility(capabilities, setupSelections);
    setupAddonBrowserRow.hidden = !vis.showEmbeddedBrowser;
    setupAddonBrowser.checked = setupSelections.embeddedBrowser;
    setupAddonComputer.checked = setupSelections.computerControl;
    setupComputerModes.hidden = !vis.showComputerModes;
    setupComputerModeOfficial.checked = setupSelections.computerMode === "official";
    setupComputerModeAuv.checked = setupSelections.computerMode === "auv";
    setupAddonPet.checked = setupSelections.desktopPet;
  }

  const versionPoints = mountRestorePoints(element("startup-restore-points"), next => {snapshot=next;renderEnvironment();}, true);
  function render() {
    const launch = runningLaunchSelection(status);
    if (launch && !acquiring) {
      selectedRuntime = launch.runtimeId;
      selectedNode = launch.nodeId;
    }
    const missing = snapshot && (!installedNode() || !installedRuntime());
    const failed = status.state === "Failed" && !busy;
    const stopped = status.state === "Stopped" && !busy;
    const firstRunUnconfigured = isUnconfiguredFirstRun(snapshot, status);
    const showFirstRunSetup = shouldShowFirstRunSetup({
      snapshot,
      status,
      customizeMode,
      active: active(),
      busy,
      connectionFailed,
    });
    startupSetup.hidden = !showFirstRunSetup;
    setupBackRow.hidden = !(firstRunUnconfigured && customizeMode && !active() && !busy && !connectionFailed);
    renderSetupAddons();
    element("app-title").textContent = t(showFirstRunSetup ? "setup.title" : status.state === "Stopping" ? "startup.stopping" : failed ? "startup.attention" : stopped ? "startup.stopped" : "startup.startTitle");
    const code = status.error?.code ?? "";
    const stepInput: StepInput = {
      ready: status.state === "Ready", starting: status.state === "Starting",
      phase: status.state === "Starting" ? status.phase : lastPhase, acquisition: acquisitionKind,
      failed, errorCode: code, missing: !!missing, nodeInstalled: !!installedNode(), active: active(), busy,
    };
    const current = stopped && !missing ? -1 : currentStep(stepInput);
    const states = stepStates(stepInput, current);
    const ids = ["node", "dsh", "profile", "start"];
    const values = [launch?.nodeVersion || (selectedNode === "system" ? snapshot?.systemNode?.version : snapshot?.nodes?.find(n => n.id === selectedNode)?.version), launch?.runtimeVersion || selectedVersion(), startupProfileName(status, snapshot?.configured?.profile.name), t("startup.ready")];
    const labels = ["startup-node-state", "startup-dsh-state", "startup-profile", "startup-start-state"];
    ids.forEach((id, index) => {
      const row = element(`check-${id}`);
      const done = states[index] === "done";
      const running = states[index] === "active";
      row.dataset.state = states[index];
      row.style.setProperty("--fill", acquiring && acquisitionKind === id && states[index] === "active" ? String(acquisitionWithin ?? 0) : "0");
      element(labels[index]).textContent = done ? index === 1 ? `${values[index] ?? ""} · ${t("startup.localInstalled")}` : values[index] ?? t("startup.available") : running ? t(index === 3 ? "startup.launching" : "startup.checking") : index === current && missing ? t("startup.missingComponent") : index === current && stopped ? t("startup.stopped") : index === current && failed ? t("startup.stepFailed") : t("startup.waiting");
      if (index === 2 && values[index] && !done) element(labels[index]).textContent = `${values[index]} · ${element(labels[index]).textContent}`;
    });
    retry.textContent = t(missing ? "startup.installAndStart" : failed ? "common.retry" : "startup.continue");
    const needsAttention = (failed && !showFirstRunSetup) || !!lastError || connectionFailed;
    resolution.classList.toggle("has-error", needsAttention);
    diagnostics.hidden = !needsAttention && !logsRequested;
    const logToggle = element("show-startup-log");
    logToggle.hidden = needsAttention;
    logToggle.setAttribute("aria-expanded", String(!diagnostics.hidden));
    if (connectionFailed) output.textContent = lastError || t("startup.readError");
    const canInstallRuntime = capabilities?.runtimeInstall.available !== false;
    element("node-controls").hidden = showFirstRunSetup || !(snapshot && !installedNode() && !active() && !busy);
    element("dsh-controls").hidden = showFirstRunSetup || !(snapshot && installedNode() && (!installedRuntime()) && !active() && !busy);
    setupAutoStart.disabled = busy || active() || !snapshot || !canInstallRuntime;
    setupCustomize.disabled = busy || active() || !snapshot;
    setupUseExisting.disabled = busy || active();
    const statusMessage = element("status-message");
    if (!canInstallRuntime && !!missing && !active() && !busy && !lastError) {
      statusMessage.textContent = capabilities?.runtimeInstall.remediation || t("startup.runtimeInstallUnavailable");
      statusMessage.hidden = false;
    } else {
      statusMessage.textContent = t(code.includes("PROFILE") && status.error?.detail?.includes("ERR_MODULE_NOT_FOUND") ? "startup.moduleFailure" : code.includes("PROFILE") ? "startup.profileFailure" : code === "DSH_READINESS_TIMEOUT" ? "startup.timeoutFailure" : "startup.failureMessage");
      statusMessage.hidden = showFirstRunSetup || !failed || !!missing || !!lastError;
    }
    renderPluginFault(failed && !missing && !showFirstRunSetup ? status.pluginFault?.plugins ?? [] : []);
    node.disabled = dsh.disabled = releases.disabled = busy || active() || !snapshot;
    downloadNode.disabled = busy || active() || !snapshot || !canInstallRuntime;
    downloadDsh.disabled = busy || active() || !downloadableVersion() || !!installedRuntime() || !canInstallRuntime;
    const restoring = snapshot?.restorePoints?.operation?.status === "running";
    restoreButton.hidden = showFirstRunSetup || (!failed && !stopped && !restoring);
    restoreButton.disabled = !snapshot || busy || (active() && !restoring);
    restoreButton.textContent = t(restoring ? "startup.restoreProgress" : "startup.restore");
    versionPoints.render(snapshot, busy || active());
    retry.disabled = busy || active() || !snapshot || !selectedVersion();
    retry.hidden = showFirstRunSetup || busy || active() || !!missing;
    errorPanel.hidden = !lastError;
    cancel.hidden = !acquiring && !status.canCancel;
    cancel.disabled = cancelRequested || status.state === "Stopping";
    document.querySelector<HTMLElement>(".startup-checks")!.hidden = connectionFailed;
    if (connectionFailed) {

      element("app-title").textContent = t("startup.attention");
      for (const id of ["startup-node-state", "startup-dsh-state", "startup-profile", "startup-start-state"]) element(id).textContent = "—";
      ids.forEach(id => {
        const row = element(`check-${id}`);
        row.dataset.state = "pending";
      });
      retry.hidden = false; retry.disabled = busy; retry.textContent = t("common.retry");
      cancel.hidden = true; restoreButton.hidden = true;
    }
    const attention = showFirstRunSetup || startupAttention({failed, stopped, error: !!lastError, connectionFailed, missing: !!missing, active: active(), busy});
    setPanel(attention);
    const stepText = (index: number) => `${element(`check-${ids[index]}`).querySelector("strong")!.textContent} · ${element(labels[index]).textContent}`;
    if (!acquiring) {
      progressMessage.textContent = status.state === "Ready" ? t("startup.ready") : connectionFailed ? t("startup.readError") : stopped && !missing ? t("startup.stopped") : current >= 0 ? stepText(current) : t("startup.attention");
    }
    if (current >= 0 && !attention) splash.progress(publicSteps[current], null);
    element("startup-summary").textContent = showFirstRunSetup ? t("setup.subtitle") : current >= 0 && !connectionFailed ? stepText(current) : "";
    drawer.hidden = attention || diagnostics.hidden;
  }

  function renderEnvironment() {
    if (!snapshot) return;
    selectedNode ||= snapshot.configured?.node.kind === "managed" ? snapshot.configured.node.installationId ?? "system" : "system";
    if (snapshot.current && active()) {
      selectedRuntime = snapshot.current.runtimeId;
      selectedNode = snapshot.current.node.kind === "managed" ? snapshot.current.node.installationId ?? "system" : "system";
    }
    const runtimeSnapshot = snapshot;
    const unsupported = (id: string | undefined) => !!id && (
      !!runtimeSnapshot.runtimes?.some(r => r.id === id && r.unsupported) ||
      (!runtimeSnapshot.runtimes?.some(r => r.id === id) && !!runtimeSnapshot.dshReleases?.some(r => `dsh-${r.version}` === id && r.unsupported)));
    const firstSupportedInstalled = snapshot.runtimes?.find(r => r.installed && !r.unsupported)?.id;
    const newestSupportedRelease = snapshot.dshReleases?.find(r => !r.unsupported);
    if (!selectedRuntime || unsupported(selectedRuntime)) {
      const configuredId = snapshot.configured?.runtimeId;
      selectedRuntime = configuredId && !unsupported(configuredId)
        ? configuredId
        : firstSupportedInstalled ?? (newestSupportedRelease ? `dsh-${newestSupportedRelease.version}` : "");
    }
    node.replaceChildren(new Option(`Node.js ${snapshot.systemNode?.version ?? ""} · ${t("startup.systemNode")}`, "system"));
    for (const n of snapshot.nodes ?? []) node.add(new Option(`Node.js ${n.version}`, n.id));
    if (!Array.from(node.options).some(o => o.value === selectedNode)) node.add(new Option(`${selectedNode} · ${t("startup.missingComponent")}`, selectedNode));
    node.value = selectedNode;
    const versions = new Map((snapshot.runtimes ?? []).map(r => [r.id, r.version]));
    for (const release of snapshot.dshReleases ?? []) if (!versions.has(`dsh-${release.version}`)) versions.set(`dsh-${release.version}`, release.version);
    if (selectedRuntime && !versions.has(selectedRuntime)) versions.set(selectedRuntime, selectedRuntime);
    dsh.replaceChildren(...Array.from(versions).map(([id, version]) => {
      const installed = snapshot!.runtimes?.some(r => r.id === id && r.installed);
      const downloadable = snapshot!.dshReleases?.some(r => r.version === version);
      const isUnsupported = unsupported(id);
      const option = new Option(`DSH ${version} · ${t(installed ? "startup.localInstalled" : downloadable ? "startup.remoteDownload" : "startup.notInstalled")}${isUnsupported ? ` · ${t("value.unsupportedRuntime")}` : ""}`, id);
      option.disabled = isUnsupported;
      return option;
    }));
    dsh.value = selectedRuntime;
    render();
  }

  async function refreshEnvironment() {
    snapshot = await ManagerService.GetSnapshot();
    renderEnvironment();
  }


  function showError(error: unknown) {
    const value = error as {message?: string; summary?: string; detail?: string};
    lastError = [value?.summary, value?.detail, value?.message].filter(Boolean).join("\n") || String(error);
    errorPanel.textContent = t(connectionFailed ? "startup.readError" : cancelRequested ? "runtimes.cancelled" : lastError.includes("PROFILE_") ? "startup.profileFailure" : "startup.failureMessage");
    errorPanel.hidden = false;
    render();
  }

  async function action(work: () => Promise<unknown>, acquisition?: "node" | "dsh") {
    if (busy) return;
    element("diagnostic-copy-status").textContent = "";
    logsRequested = false;
    busy = true; acquiring = !!acquisition; acquisitionKind = acquisition; cancelRequested = false; errorPanel.hidden = true; lastError = "";
    if (acquisition) progressMessage.textContent = t("startup.preparing");
    if (acquisition) {

      panels[acquisition].hidden = false;
      panels[acquisition].querySelector("p")!.textContent = t("runtimes.preparing");
      const progress = panels[acquisition].querySelector("progress")!;
      progress.hidden = false; progress.removeAttribute("value");
    }
    render();
    try { await work(); } catch (error) {
      showError(error);
      if (acquisition) panels[acquisition].querySelector("p")!.textContent = t(cancelRequested ? "runtimes.cancelled" : "runtimes.failed");
    }
    finally {
      busy = false; acquiring = false; acquisitionKind = undefined; acquisitionWithin = null; cancelRequested = false;
      Object.values(panels).forEach(panel => { panel.querySelector("progress")!.hidden = true; });
      if (!connectionFailed) {
        try {
          await refreshEnvironment();
          status = await HostService.GetStatus() as LifecycleStatus;
        } catch {
          connectionFailed = true;
          showError(new Error(t("startup.readError")));
        }
      }
      render();
    }
  }

  node.addEventListener("change", () => {
    selectedNode = node.value;
    render();
    refreshStartupReleases();
  });
  dsh.addEventListener("change", () => { selectedRuntime = dsh.value; render(); });
  async function refreshReleases() {
    snapshot = await ManagerService.RefreshDSHReleases();
    if (!installedRuntime() && !downloadableVersion()) {
      const release = snapshot.dshReleases?.find(r => !r.unsupported);
      if (release) selectedRuntime = `dsh-${release.version}`;
    }
    renderEnvironment();
  }
  function refreshStartupReleases() {
    // Release discovery shares the acquisition slot with Node installation.
    if (!busy && !active() && installedNode() && !installedRuntime() && !downloadableVersion()) {
      void action(refreshReleases);
    }
  }
  function prepareInitialEnvironment() {
    if (disposed || busy || active() || !snapshot) return;
    if (capabilities?.runtimeInstall.available === false) return;
    if (shouldShowFirstRunSetup({snapshot, status, customizeMode, active: active(), busy, connectionFailed})) return;
    refreshStartupReleases();
  }
  function formatEmbeddedBrowserProgress(state: InstallProgress): string {
    switch (state.phase) {
      case "downloading": {
        const pct = state.percent > 0
          ? Math.min(100, Math.round(state.percent))
          : state.total > 0
            ? Math.min(100, Math.round((state.downloaded / state.total) * 100))
            : undefined;
        let text = t("browser.install.phase.downloading");
        if (pct !== undefined) text += ` ${pct}%`;
        if (state.total > 0) text += ` (${formatRuntimeBytes(Math.max(0, state.downloaded))} / ${formatRuntimeBytes(state.total)})`;
        return text;
      }
      case "extracting": return t("browser.install.phase.extracting");
      case "verifying": return t("browser.install.phase.verifying");
      case "ready": return t("browser.install.phase.ready");
      default: return "";
    }
  }
  async function runOneClickSetup() {
    if (cancelRequested || !snapshot) return;
    if (setupSelections.computerControl) {
      try {
        await AutomationService.SetComputerEngine(setupSelections.computerMode);
        await AutomationService.SetAutomationEnabled("computer", true);
        if (setupSelections.computerMode === "auv" && !cancelRequested) {
          await AutomationService.InstallAutomationComponent("auv", false);
        }
      } catch (error) {
        console.warn("Optional computer control setup skipped:", error);
      }
    }
    if (setupSelections.desktopPet && !cancelRequested) {
      try {
        await PetSettingsService.SetPetVisibility(true);
      } catch (error) {
        console.warn("Optional desktop pet setup skipped:", error);
      }
    }
    if (cancelRequested) return;
    await prepareAndStart(snapshot.bootstrapDshVersion || undefined);
    if (setupSelections.embeddedBrowser && resolveSetupAddonVisibility(capabilities, setupSelections).showEmbeddedBrowser && !cancelRequested) {
      progressMessage.textContent = t("browser.install.phase.downloading");
      const offInstall = Events.On("embedded-browser-install", event => {
        if (cancelRequested || !event?.data || typeof event.data !== "object") return;
        const text = formatEmbeddedBrowserProgress(event.data as InstallProgress);
        if (text) progressMessage.textContent = text;
      });
      try {
        await EmbeddedBrowserService.InstallComponent();
      } catch (error) {
        console.warn("Optional embedded browser install skipped:", error);
      } finally {
        offInstall();
      }
    }
  }
  setupAddonBrowser.addEventListener("change", () => { setupSelections.embeddedBrowser = setupAddonBrowser.checked; renderSetupAddons(); });
  setupAddonComputer.addEventListener("change", () => { setupSelections.computerControl = setupAddonComputer.checked; renderSetupAddons(); });
  setupComputerModeOfficial.addEventListener("change", () => { if (setupComputerModeOfficial.checked) { setupSelections.computerMode = "official"; renderSetupAddons(); } });
  setupComputerModeAuv.addEventListener("change", () => { if (setupComputerModeAuv.checked) { setupSelections.computerMode = "auv"; renderSetupAddons(); } });
  setupAddonPet.addEventListener("change", () => { setupSelections.desktopPet = setupAddonPet.checked; renderSetupAddons(); });
  setupAutoStart.addEventListener("click", () => void action(runOneClickSetup, installedNode() ? "dsh" : "node"));
  setupCustomize.addEventListener("click", () => { customizeMode = true; render(); refreshStartupReleases(); });
  setupBack.addEventListener("click", () => { customizeMode = false; render(); });
  setupUseExisting.addEventListener("click", () => void HostService.OpenRuntimeSettings().catch(showError));
  releases.addEventListener("click", () => void action(refreshReleases));
  downloadNode.addEventListener("click", () => void action(async () => {
    snapshot = await ManagerService.InstallLatestNode();
    const installed = snapshot.nodes?.find(n => n.version === snapshot?.latestNode?.version && n.installed && n.verified);
    if (installed) selectedNode = installed.id;
    renderEnvironment();
    if (installedNode() && installedRuntime()) await prepareAndStart();
  }, "node").then(refreshStartupReleases));
  downloadDsh.addEventListener("click", () => void action(async () => {
    const version = selectedVersion();
    if (!version) return;
    // Catalog discovery is part of the user's explicit download action.
    panels.dsh.hidden = false;
    panels.dsh.querySelector("p")!.textContent = t("startup.fetchingReleases");
    panels.dsh.querySelector("progress")!.hidden = false;
    panels.dsh.querySelector("progress")!.removeAttribute("value");
    await ManagerService.RefreshDSHReleases();
    if (cancelRequested) return;
    snapshot = await ManagerService.InstallRuntime(version);
    if (!installedNode()) {
      const installed = snapshot.nodes?.find(n => n.version === snapshot?.latestNode?.version && n.installed && n.verified);
      if (installed) selectedNode = installed.id;
    }
    renderEnvironment();
    if (installedNode() && installedRuntime()) await prepareAndStart();
  }, "dsh"));
  async function prepareAndStart(bootstrapVersion?: string) {
    if (cancelRequested || !snapshot) return;
    if (bootstrapVersion) {
      selectedRuntime = snapshot.runtimes?.find(r => r.installed && r.version === bootstrapVersion)?.id ?? `dsh-${bootstrapVersion}`;
    }
    const needsInstallToolchain = !!bootstrapVersion && !installedRuntime() && selectedNode === "system" && !snapshot.systemNode?.npmPath;
    if (!installedNode() || needsInstallToolchain) {
      const available = snapshot.nodes?.find(n => n.installed && n.verified);
      if (available) selectedNode = available.id;
      else {
        snapshot = await ManagerService.InstallLatestNode();
        const installed = snapshot.nodes?.find(n => n.version === snapshot?.latestNode?.version && n.installed && n.verified);
        if (installed) selectedNode = installed.id;
      }
    }
    if (cancelRequested) return;
    if (!installedRuntime()) {
      progressMessage.textContent = t("startup.fetchingReleases");
      snapshot = await ManagerService.RefreshDSHReleases();
      if (cancelRequested) return;
      renderEnvironment();
      const version = bootstrapVersion ?? selectedVersion();
      if (!version) throw new Error(t("startup.noCompatibleDSH"));
      snapshot = await ManagerService.InstallRuntime(version);
      selectedRuntime = snapshot.runtimes?.find(r => r.installed && r.version === version)?.id ?? selectedRuntime;
    }
    if (cancelRequested || !snapshot) return;
    acquiring = false; acquisitionKind = undefined; acquisitionWithin = null;
    const target = {profile: snapshot.configured?.profile ?? {dataDirectoryId: "dsh-work", name: "dsh-work"}, runtimeId: selectedRuntime, node: selectedNode === "system" ? {kind: NodeSelectionKind.NodeSelectionSystem} : {kind: NodeSelectionKind.NodeSelectionManaged, installationId: selectedNode}};
    starting = ManagerService.SetRunContext(target);
    try { await starting; } finally { starting = undefined; }
  }
  retry.addEventListener("click", () => void action(connectionFailed ? initialize : () => prepareAndStart(), connectionFailed ? undefined : !installedNode() ? "node" : !installedRuntime() ? "dsh" : undefined));
  cancel.addEventListener("click", () => {
    cancelRequested = true; render();
    void (async () => {
      if (starting) starting.cancel();
      else if (acquiring) await ManagerService.CancelRuntime();
      else status = await HostService.Cancel() as LifecycleStatus;
      render();
    })().catch(error => { cancelRequested = false; showError(error); render(); });
  });
  element("open-runtime-settings").addEventListener("click", () => void HostService.OpenRuntimeSettings().catch(showError));
  element("quit").addEventListener("click", () => void (async () => {
    if (acquiring) await ManagerService.CancelRuntime();
    await HostService.Quit();
  })().catch(showError));
  element("show-startup-log").addEventListener("click", () => { logsRequested = !logsRequested; render(); });
  restoreButton.addEventListener("click", () => { versionPoints.closePreview(); restoreDialog.showModal(); });
  element("close-startup-restore").addEventListener("click", () => restoreDialog.close());
  copy.addEventListener("click", () => void (async () => {
    await poll();
    const runtime = snapshot?.runtimes?.find(r => r.id === selectedRuntime);
    const nodeInfo = selectedNode === "system" ? snapshot?.systemNode : snapshot?.nodes?.find(n => n.id === selectedNode);
    const attempt = status.launchSelection;
    const report = ["DSH Work startup diagnostics", new Date().toISOString(),
      `Lifecycle: ${status.state} / ${status.phase}`, `Attempt: ${status.correlationId ?? status.generationId ?? ""}`,
      `DSH: ${attempt?.runtimeVersion ?? runtime?.version ?? selectedVersion()} | ${attempt?.runtimePath ?? runtime?.path ?? ""}`,
      `Node: ${attempt?.nodeVersion ?? nodeInfo?.version ?? selectedNode} | ${attempt?.nodePath ?? nodeInfo?.nodePath ?? ""}`,
      `Profile: ${startupProfileName(status, snapshot?.configured?.profile.name) ?? ""}`,
      `DSH_HOME: ${attempt?.dataDirectoryPath ?? snapshot?.dataDirectories?.find(d => d.id === snapshot?.configured?.profile.dataDirectoryId)?.path ?? ""}`,
      status.error ? JSON.stringify(status.error, null, 2) : "", lastError,
      logs.node.text(), logs.dsh.text(), output.textContent ?? ""].filter(Boolean).join("\n\n");
    await navigator.clipboard.writeText(report);
    element("diagnostic-copy-status").textContent = t("common.copied");
  })().catch(() => { element("diagnostic-copy-status").textContent = t("common.copyFailed"); }));

  element("report-startup-problem").addEventListener("click", () => void (async () => {
    const result = element("diagnostic-copy-status");
    try {
      await reportOnGitHub(await latestProblem());
      result.textContent = t("diagnostics.reportCopied");
    } catch {
      result.textContent = t("diagnostics.actionFailed");
    }
  })());
  const offAcquisition = Events.On("acquisition", event => {
    const update = event.data as OperationStatus;
    const preparation = acquisitionPreparation(update);
    if (!preparation) return;
    if (update.artifact.kind === "plugin") return;
    const kind = update.artifact.kind === "node" ? "node" : "dsh";
    if (busy && update.state === "active") acquisitionKind = kind;
    panels[kind].hidden = false;
    if (update.log) {
      logs[kind].append(update.operationId, update.log);
      if (update.step === "output") {
        if (busy && update.log.startsWith("npm http fetch ")) {
          const message = t("startup.downloadingDependencies");
          progressMessage.textContent = message;
          panels[kind].querySelector("p")!.textContent = message;
        }
        return;
      }
    }
    let text = runtimePreparationText(preparation);
    if (update.artifact.version) text += ` · ${update.artifact.version}`;
    if (update.route) text += ` · ${t(`value.${update.route}Source`)}`;
    if (update.receivedBytes) text += ` · ${formatRuntimeBytes(update.receivedBytes)}${update.hasTotal ? ` / ${formatRuntimeBytes(update.totalBytes ?? 0)}` : ""}`;
    panels[kind].querySelector("p")!.textContent = text;
    if (busy && update.state === "active") {
      progressMessage.textContent = text;
      const within = update.hasTotal && update.totalBytes ? (update.receivedBytes ?? 0) / update.totalBytes : null;
      acquisitionWithin = within;
      element(`check-${kind}`).style.setProperty("--fill", String(within ?? 0));
      splash.progress(kind, within);
    }
    const progress = panels[kind].querySelector("progress")!;
    progress.hidden = update.state !== "active";
    if (update.hasTotal && update.totalBytes) { progress.max = update.totalBytes; progress.value = update.receivedBytes ?? 0; }
    else progress.removeAttribute("value");
    const bucket = update.hasTotal && update.totalBytes ? Math.floor((update.receivedBytes ?? 0) / update.totalBytes * 10) : Math.floor((update.receivedBytes ?? 0) / (5 * 1024 * 1024));
    logs[kind].append(update.operationId, text, update.state === "failed", `${update.state}/${update.step}/${update.route}/${bucket}`);
  });
  let lifecycleRevision=0;
  const offLifecycle = Events.On("lifecycle", event => {
    lifecycleRevision++;
    status = event.data as LifecycleStatus;
    if (status.state === "Starting") lastPhase = status.phase;
    render();
    if (!active()) void refreshEnvironment().then(prepareInitialEnvironment).catch(showError);
  });
  // Keep observing later retries and recovery attempts; avoid overlapping calls.
  async function poll() {
    if (polling || disposed || connectionFailed || document.hidden || status.state === "Ready") return;
    polling = true;
    try {
      const data = await HostService.GetStartupOutput();
      const text = [!busy && status.error && [status.error.code, status.error.summary, status.error.detail].filter(Boolean).join("\n"), lastError, logs.node.text(), logs.dsh.text(), data.stdout && `[stdout]\n${data.stdout}`, data.stderr && `[stderr]\n${data.stderr}`].filter(Boolean).join("\n\n");
      const follows = output.scrollHeight - output.scrollTop - output.clientHeight < 32;
      if (output.textContent !== text) { output.textContent = text || t("host.noOutput"); if (follows && active()) output.scrollTop = output.scrollHeight; }
      await refreshEnvironment();
    } catch (error) { console.error("Startup output unavailable", error); }
    finally { polling = false; }
  }
  const offCapabilities = subscribeCapabilities(next => {
    capabilities = next;
    render();
  });
  const timer = window.setInterval(() => void poll(), 500);
  const offLocale = subscribeLocale(() => { renderEnvironment(); Object.values(logs).forEach(log => log.labels()); });
  window.addEventListener("pagehide", () => { disposed = true; splash.dispose(); clearInterval(timer); offAcquisition(); offLifecycle(); offCapabilities(); offLocale(); }, {once: true});
  window.addEventListener("focus", () => void refreshEnvironment().catch(showError));
  render();
  async function initialize() {
    try {
      applyLocale(await HostService.GetLocale());
      const revision=lifecycleRevision;
      const initialStatus=await HostService.GetStatus() as LifecycleStatus;
      if(revision===lifecycleRevision)status=initialStatus;
      // Lifecycle feedback must not wait for the environment inventory, nor may
      // a delayed initial read overwrite a newer event.
      render();
      capabilities = await fetchCapabilities().catch(() => undefined);
      await refreshEnvironment();
      connectionFailed = false; lastError = ""; render();
      prepareInitialEnvironment();
      await poll();
    } catch {
      connectionFailed = true; showError(new Error(t("startup.readError"))); render();
    }
  }
  void initialize();
}
