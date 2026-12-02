import {transientStatus} from "./ui/transient-status";
import {mountRestorePoints} from "./restore-points";
import type {EnvironmentAction} from "./overview-controller";
import {runtimePreparationText, acquisitionPreparation, formatRuntimeBytes} from "./acquisition-view";
import {Events} from "@wailsio/runtime";

import {HostService, ManagerService, SettingsService, ShellService, StorageService} from "../bindings/github.com/local/dsh-work/internal/desktopclient";
import {buildBuiltinComponentViews} from "./builtin-components";
import {copyReport, latestProblem} from "./diagnostics";
import type {OperationStatus} from "../bindings/github.com/local/dsh-work/internal/acquisition/models";
import {NodeSelectionKind, type AppProfileMigrationAnalysis, type AppProfileMigrationSource, type DataDirectoryInfo, type LoaderEntry, type LoaderLayer, type PluginInfo, type PluginResult, type ProfileInfo, type ProfileRef, type RunContext, type RuntimeInfo, type Snapshot} from "../bindings/github.com/local/dsh-work/internal/dshmanager";
import {createSettingSwitch} from "./ui/setting-switch";
import {beginControlUpdate} from "./ui/pending-control";
import {mountOperationLog} from "./operation-log";
import {mountStorage} from "./storage";
import {mountRecovery} from "./recovery";
import {mountNotifications, mountSettings} from "./settings";
import type {Snapshot as AutomationSnapshot} from "../bindings/github.com/local/dsh-work/internal/automation";
import {mountAutomation} from "./automation";
import {mountPets} from "./pets";
import {mountDiagnostics} from "./diagnostics-panel";
import {mountSplashSettings} from "./splash/settings";
import {buildOverviewModel, sameRunContext, type OverviewLane} from "./overview";
import {subscribeLocale, t} from "./i18n";
import {icon} from "./ui/icons";
import type {RuntimePreparation} from "./lifecycle";
import type {Status as HostLifecycleStatus} from "../bindings/github.com/local/dsh-work/internal/lifecycle/models";
import {UpdateAction, UpdateInstallMode, UpdatePhase, type UpdateSnapshot} from "../bindings/github.com/local/dsh-work/internal/daemon/models";
import {UpdateChannel} from "../bindings/github.com/local/dsh-work/internal/settings";

export type ManagerProfileRef = ProfileRef;
export type ManagerRunContext = RunContext;
export type ManagerPlugin = PluginInfo;
export type ManagerProfile = ProfileInfo;
export type ManagerRuntime = RuntimeInfo;
export type ManagerDataDirectory = DataDirectoryInfo;
export type ManagerSnapshot = Snapshot;
export type ManagerPluginResult = PluginResult;

const getSnapshot = ManagerService.GetSnapshot;
const getHostStatus = HostService.GetWorkspaceStatus;
const setRunContext = ManagerService.SetRunContext;
const installPlugin = ManagerService.InstallPlugin;
const listPlugins = ManagerService.ListPlugins;
const removePlugin = ManagerService.RemovePlugin;
const setPluginDisabled = ManagerService.SetPluginDisabled;
const allowIncompatiblePlugin = ManagerService.AllowIncompatiblePlugin;
const listLoaderEntries = ManagerService.ListLoaderEntries;
const setLoaderEntryDisabled = ManagerService.SetLoaderEntryDisabled;
const upgradePlugin = ManagerService.UpgradePlugin;
const upgradePlugins = ManagerService.UpgradePlugins;
const renameProfile = ManagerService.RenameProfile;
const cloneProfile = ManagerService.CloneProfile;
const analyzeAppProfileMigration = ManagerService.AnalyzeAppProfileMigration;
const defaultImportDirectory = ManagerService.DefaultImportDirectory;
const migrateToAppProfile = ManagerService.MigrateToAppProfile;
const deleteProfile = ManagerService.DeleteProfile;
const backupProfile = ManagerService.BackupProfile;
const installRuntime = ManagerService.InstallRuntime;
const cancelRuntime = ManagerService.CancelRuntime;
const removeRuntime = ManagerService.RemoveRuntime;
const refreshDSHReleases = ManagerService.RefreshDSHReleases;
const installLatestNode = ManagerService.InstallLatestNode;
const removeNode = ManagerService.RemoveNode;
const restoreKnownGood = ManagerService.RestoreKnownGood;

function managerErrorMessage(error: unknown, fallbackKey: string): string {
  void error;
  return t(fallbackKey);
}

function errorText(error: unknown): string {
  if (error instanceof Error) return error.message;
  if (error && typeof error === "object" && "message" in error) return String((error as {message: unknown}).message);
  return String(error);
}
function isPluginIncompatible(error: unknown): boolean {
  return errorText(error).includes("PLUGIN_INCOMPATIBLE");
}

function switchReason(code: string): string {
  if (code === "RUNTIME_PROFILE_INCOMPATIBLE") return t("switch.incompatible");
  if (code === "DSH_EARLY_EXIT") return t("switch.earlyExit");
  if (code === "PROFILE_PREPARATION_FAILED") return t("switch.preparationFailed");
  return t("error.switchRunContext");
}

function runtimeSourceLabel(value: string): string {
  if (value === "managed") {
    return t("value.installed");
  }
  if (value === "development-fixture") {
    return t("value.development");
  }
  if (value === "system") {
    return t("value.system");
  }
  return t("value.other");
}

function runtimeArtifactSourceLabel(value: string): string {
  if (value === "official") {
    return t("value.officialSource");
  }
  if (value === "mirror") {
    return t("value.mirrorSource");
  }
  if (value === "local") {
    return t("value.localSource");
  }
  return t("value.unknownSource");
}

function pluginSourceLabel(plugin: PluginInfo): string {
  if (plugin.sourceKind === "public-registry") {
    return runtimeArtifactSourceLabel(plugin.successfulRoute ?? "");
  }
  if (plugin.sourceKind === "private-registry") return t("value.customRegistry");
  if (plugin.sourceKind === "git") return t("value.gitSource");
  if (plugin.sourceKind === "url") return t("value.urlSource");
  if (plugin.sourceKind === "local") return t("value.localSource");
  return t("value.unknownSource");
}

export function runtimePreparationArtifactKind(preparation: Pick<RuntimePreparation, "artifactKind" | "state" | "operation">): "node" | "dsh" {
  if (preparation.artifactKind === "node" || preparation.state === "acquiring-node" || preparation.operation === "download-node") {
    return "node";
  }
  return "dsh";
}

export function runtimePreparationProgressPercent(preparation: Pick<RuntimePreparation, "hasTotal" | "receivedBytes" | "totalBytes" | "state">): number | undefined {
  if (preparation.hasTotal && (preparation.totalBytes ?? 0) > 0) {
    return Math.min(100, Math.round((Math.max(0, preparation.receivedBytes ?? 0) / (preparation.totalBytes ?? 1)) * 100));
  }
  return preparation.state === "installed" ? 100 : undefined;
}

type ManagerSection = "environment" | "profiles" | "plugins" | "runtimes" | "data-directories" | "diagnostics" | "settings" | "notifications" | "browser" | "computer" | "pets" | "splash" | "about";

type DesktopUpdateState = UpdateSnapshot;

function sectionName(value: string | null): ManagerSection {
  if (value === "backups") return "profiles";
  if (value === "overview") return "settings";
  if (value === "environment" || value === "profiles" || value === "plugins" || value === "runtimes" || value === "data-directories" || value === "diagnostics" || value === "settings" || value === "notifications" || value === "browser" || value === "computer" || value === "pets" || value === "splash" || value === "about") {
    return value;
  }
  return "settings";
}

// filterLoaderLayers keeps the loader entries whose id or package matches the
// query, dropping layers left without a match.
export function filterLoaderLayers(layers: LoaderLayer[], query: string, modifiedOnly = false): Array<LoaderLayer & {entries: LoaderEntry[]}> {
  const needle = query.trim().toLowerCase();
  return layers
    .map(layer => ({...layer, entries: (layer.entries ?? []).filter(entry => (!modifiedOnly || entry.userModified) && (!needle || entry.id.toLowerCase().includes(needle) || entry.package.toLowerCase().includes(needle)))}))
    .filter(layer => layer.entries.length > 0);
}

// mergePluginObservation adds live DSH activation state and registry details to
// a snapshot listing, which stays authoritative for plugin membership.
export function mergePluginObservation(plugins: PluginInfo[], observed: PluginInfo[]): PluginInfo[] {
  const byPackage = new Map(observed.map(plugin => [plugin.package || plugin.name, plugin]));
  return plugins.map(plugin => {
    const match = byPackage.get(plugin.package || plugin.name);
    if (!match) return plugin;
    return {
      ...plugin,
      disabled: match.canToggle ? match.disabled : plugin.disabled,
      canToggle: match.canToggle,
      sourceKind: match.sourceKind,
      successfulRoute: match.successfulRoute,
      version: match.version || plugin.version,
      currentVersion: match.currentVersion || plugin.currentVersion,
      availableVersion: match.availableVersion,
      updateCheck: match.updateCheck,
      incompatible: match.incompatible
    };
  });
}

/** Short state label next to a row title; the row's selection bar repeats it visually. */
function stateTag(label: string): HTMLSpanElement {
  const tag = document.createElement("span");
  tag.className = "tag";
  tag.textContent = label;
  return tag;
}

export function mountManager() {
  const runtime = document.getElementById("manager-runtime") as HTMLSelectElement;
  const node = document.getElementById("manager-node") as HTMLSelectElement;
  const dataDirectory = document.getElementById("manager-data-directory") as HTMLSelectElement;
  const profile = document.getElementById("manager-profile") as HTMLSelectElement;
  const packageInput = document.getElementById("manager-plugin-package") as HTMLInputElement;
  const install = document.getElementById("manager-plugin-install") as HTMLButtonElement;
  const runtimeVersion = document.getElementById("manager-runtime-version") as HTMLSelectElement;
  const installRuntimeButton = document.getElementById("manager-runtime-install") as HTMLButtonElement;
  const refreshDSHButton = document.getElementById("manager-dsh-refresh") as HTMLButtonElement;
  let releasesLoading = false;
  const installNodeButton = document.getElementById("manager-node-install") as HTMLButtonElement;
  const dshPreparationPanel = document.getElementById("manager-dsh-preparation") as HTMLElement;
  const dshPreparationDetail = document.getElementById("manager-dsh-preparation-detail") as HTMLParagraphElement;
  const dshPreparationProgress = document.getElementById("manager-dsh-preparation-progress") as HTMLDivElement;
  const dshPreparationProgressFill = document.getElementById("manager-dsh-preparation-progress-fill") as HTMLSpanElement;
  const dshPreparationMeta = document.getElementById("manager-dsh-preparation-meta") as HTMLParagraphElement;
  const nodePreparationPanel = document.getElementById("manager-node-preparation") as HTMLElement;
  const nodePreparationDetail = document.getElementById("manager-node-preparation-detail") as HTMLParagraphElement;
  const nodePreparationProgress = document.getElementById("manager-node-preparation-progress") as HTMLDivElement;
  const nodePreparationProgressFill = document.getElementById("manager-node-preparation-progress-fill") as HTMLSpanElement;
  const nodePreparationMeta = document.getElementById("manager-node-preparation-meta") as HTMLParagraphElement;
  const cancelRuntimeButtons = [
    document.getElementById("manager-dsh-cancel") as HTMLButtonElement,
    document.getElementById("manager-node-cancel") as HTMLButtonElement
  ];
  const managerTitle = document.getElementById("manager-title") as HTMLHeadingElement;
  const aboutUpdateBadge = document.getElementById("about-update-badge") as HTMLElement;
  const aboutUpdateStatus = document.getElementById("about-update-status") as HTMLParagraphElement;
  const aboutUpdateTarget = document.getElementById("about-update-target") as HTMLElement;
  const aboutUpdateProgress = document.getElementById("about-update-progress") as HTMLProgressElement;
  const aboutUpdateProgressMeta = document.getElementById("about-update-progress-meta") as HTMLParagraphElement;
  const aboutUpdateAction = document.getElementById("about-update-action") as HTMLButtonElement;
  const aboutUpdateLastChecked = document.getElementById("about-update-last-checked") as HTMLSpanElement;
  const aboutUpdateChannel = document.getElementById("about-update-channel") as HTMLSelectElement;
  const aboutUpdateChannelDetail = document.getElementById("about-update-channel-detail") as HTMLParagraphElement;
  const currentRuntime = document.getElementById("manager-current-runtime") as HTMLElement;
  const currentDataDirectory = document.getElementById("manager-current-data-directory") as HTMLElement;
  const currentProfile = document.getElementById("manager-current-profile") as HTMLElement;
  const currentNode = document.getElementById("manager-current-node") as HTMLElement;
  const currentState = document.getElementById("manager-current-state") as HTMLElement;
  const configuredContext = document.getElementById("manager-configured-context") as HTMLElement;
  const configuredRuntime = document.getElementById("manager-configured-runtime") as HTMLElement;
  const configuredDataDirectory = document.getElementById("manager-configured-data-directory") as HTMLElement;
  const configuredProfile = document.getElementById("manager-configured-profile") as HTMLElement;
  const knownGoodContext = document.getElementById("manager-known-good-context") as HTMLElement;
  const knownGoodRuntime = document.getElementById("manager-known-good-runtime") as HTMLElement;
  const knownGoodDataDirectory = document.getElementById("manager-known-good-data-directory") as HTMLElement;
  const knownGoodProfile = document.getElementById("manager-known-good-profile") as HTMLElement;
  const selectedProfileLabel = document.getElementById("manager-selected-profile") as HTMLElement;
  const profileScopeNote = document.getElementById("manager-profile-scope-note") as HTMLParagraphElement;
  const profileListView = document.getElementById("profile-list-view") as HTMLElement;
  const profilePluginCount = document.getElementById("profile-plugin-count") as HTMLParagraphElement;
  const dshImport = document.getElementById("dsh-import") as HTMLButtonElement;
  const profileDetail = document.getElementById("manager-profile-detail") as HTMLElement;
  const profileName = document.getElementById("manager-profile-name") as HTMLInputElement;
  const profileRename = document.getElementById("manager-profile-rename") as HTMLButtonElement;
  const profileClone = document.getElementById("manager-profile-clone") as HTMLButtonElement;
  const profileMigrateDialog = document.getElementById("profile-migrate-dialog") as HTMLDialogElement;
  const profileMigrateTitle = document.getElementById("profile-migrate-title") as HTMLElement;
  const profileMigrateSourceRow = document.getElementById("profile-migrate-source-row") as HTMLLabelElement;
  const profileMigrateSource = document.getElementById("profile-migrate-source") as HTMLSelectElement;
  const profileMigratePlugins = document.getElementById("profile-migrate-plugins") as HTMLDivElement;
  const profileMigrateData = document.getElementById("profile-migrate-data") as HTMLDivElement;
  const profileMigrateSubmit = document.getElementById("profile-migrate-submit") as HTMLButtonElement;
  const profileMigrateFeedback = document.getElementById("profile-migrate-feedback") as HTMLParagraphElement;
  let migrationSource: AppProfileMigrationSource | undefined;
  let migrationAnalysisGeneration = 0;
  let migrationAnalyzing = false;
  let migrationSubmitting = false;
  let exportInFlight = false;
  const profileExport = document.getElementById("manager-profile-export") as HTMLButtonElement;
  const renameControls = document.getElementById("profile-rename-controls") as HTMLElement;
  const profileBackup = document.getElementById("manager-profile-backup") as HTMLButtonElement;
  const profileDelete = document.getElementById("manager-profile-delete") as HTMLButtonElement;
  const builtinComponentList = document.getElementById("manager-builtin-components") as HTMLDivElement;
  let builtinComponentSnapshot: unknown;
  let automationSnapshot: AutomationSnapshot | undefined;
  const renderBuiltinComponents = (value: unknown = builtinComponentSnapshot) => {
    builtinComponentSnapshot = value;
    const rows = buildBuiltinComponentViews(value).map(component => {
      const row = document.createElement("div");
      row.className = "row";
      const main = document.createElement("div");
      main.className = "row-main";
      const title = document.createElement("strong");
      title.textContent = t(component.titleKey);
      const detail = document.createElement("p");
      detail.textContent = t(component.descriptionKey);
      main.append(title, detail);
      const trail = document.createElement("div");
      trail.className = "row-trail";
      trail.append(stateTag(t(component.stateKey)));
      row.append(main, trail);
      return row;
    });
    for (const capability of ["browser", "computer"] as const) {
      const state = automationSnapshot?.[capability];
      if (!state?.enabled) continue;
      const row=document.createElement("div");row.className="row";
      const main=document.createElement("div");main.className="row-main";
      const title=document.createElement("strong");title.textContent=t(`automation.${capability}.components`);main.append(title);
      const trail=document.createElement("div");trail.className="row-trail";
      trail.append(stateTag(t(state.dependency === "prepared" ? "automation.prepared" : state.dependency === "failed" ? "automation.componentFailed" : "automation.unprepared")));
      row.append(main,trail);rows.push(row);
    }
    builtinComponentList.replaceChildren(...rows);
  };
  const pluginEmpty = document.getElementById("manager-plugin-empty") as HTMLElement;
  const pluginDetail = document.getElementById("manager-plugin-detail") as HTMLElement;
  const pluginProfileLabel = document.getElementById("manager-plugin-profile") as HTMLElement;
  const pluginScopeNote = document.getElementById("manager-plugin-scope-note") as HTMLParagraphElement;
  const profilePlugins = document.getElementById("manager-profile-plugins") as HTMLDivElement;
  const upgradeAll = document.getElementById("manager-plugin-upgrade-all") as HTMLButtonElement;
  const checkUpdates = document.getElementById("manager-plugin-check-updates") as HTMLButtonElement;
  checkUpdates.disabled = true;
  let pluginControlsDisabled = false;
  let checkingPluginUpdates = false;
  let upgradablePackages: string[] = [];
  const profileList = document.getElementById("manager-profiles") as HTMLDivElement;
  const runtimeList = document.getElementById("manager-runtimes") as HTMLDivElement;
  const nodeList = document.getElementById("manager-nodes") as HTMLDivElement;
  const switchFailure = document.getElementById("manager-switch-failure") as HTMLElement;
  const switchFailureDetail = document.getElementById("manager-switch-failure-detail") as HTMLParagraphElement;
  const switchRetry = document.getElementById("manager-switch-retry") as HTMLButtonElement;
  const switchRestore = document.getElementById("manager-switch-restore") as HTMLButtonElement;
  const sectionPicker = document.getElementById("manager-section-select") as HTMLSelectElement;
  sectionPicker.addEventListener("change", () => showSection(sectionName(sectionPicker.value)));
  const navItems = Array.from(document.querySelectorAll<HTMLButtonElement>("[data-manager-section]"));
  const panels = Array.from(document.querySelectorAll<HTMLElement>("[data-manager-panel]"));
  const query = new URLSearchParams(window.location.search);
  const initialDataDirectory = query.get("data-directory")?.trim();
  const initialProfile = query.get("profile")?.trim();
  const initialRuntimeVersion = query.get("version")?.trim();
  let currentSection = sectionName(query.get("section"));
  let snapshot: ManagerSnapshot | undefined;
  let hostStatus: HostLifecycleStatus | undefined;
  let updateState: DesktopUpdateState = {phase: UpdatePhase.UpdateUnconfigured, currentVersion: __APP_VERSION__, installMode: UpdateInstallMode.UpdateInstallNone};
  // The channel the running updater follows, kept for the render before the first
  // update snapshot and for putting the selector back when a switch is refused.
  let selectedUpdateChannel: string = UpdateChannel.UpdateChannelStable;
  let updateChannelSwitchInFlight = false;
  let updateChannelFailed = false;
  let pluginObservation: {profile: string; plugins?: PluginInfo[]; layers?: LoaderLayer[]} | undefined;
  let pluginObservationGeneration = 0;
  let pluginObservationInFlight: string | undefined;
  let pluginObservationRetryDelay = 0;
  let pluginObservationRetry: number | undefined;
  // Each profile starts with its explicit modifications visible.
  let loaderTree = {profile: "", open: true, showAll: false, query: "", openLayers: new Set<string>()};
  let managedProfile: ManagerProfileRef | undefined = initialDataDirectory && initialProfile
    ? {dataDirectoryId: initialDataDirectory, name: initialProfile}
    : undefined;
  // Profiles show either the list or one profile's detail; a profile named in the URL opens its detail.
  let profileView: "list" | "detail" = initialProfile ? "detail" : "list";
  let contextSwitchInFlight = false;
  let runtimeInstallInFlight = false;
  let runtimeRemovalInFlight = false;
  let runtimeCancelPending = false;
  let activeRuntimeKind: "node" | "dsh" = "dsh";
  let runtimePreparations: Partial<Record<"node" | "dsh", RuntimePreparation>> = {};

  if (initialRuntimeVersion) {
    runtimeVersion.value = initialRuntimeVersion;
  }

  const sectionCopy: Record<ManagerSection, {title: string}> = {
    environment: {title: "manager.currentEnvironment"},
    settings: {title: "manager.general"},
    profiles: {title: "manager.profiles"},
    plugins: {title: "manager.plugins"},
    runtimes: {title: "manager.runtimes"},
    "data-directories": {title: "manager.dataDirectories"},
    diagnostics: {title: "manager.diagnostics"},
    notifications: {title: "manager.notifications"},
 browser: {title: "manager.browser"},
 computer: {title: "manager.computer"},
    pets: {title: "manager.pets"},
    splash: {title: "manager.splash"},
    about: {title: "manager.about"}
  };

  // Feedback belongs to the initiating panel, including asynchronous failures.
  // fallback places the message when the control that triggered it is gone,
  // for example after the removed item's row has been re-rendered away.
  function feedbackFor(section: ManagerSection, scope?: HTMLElement, fallback?: Element) {
    const panel = scope ?? panels.find(item => item.dataset.managerPanel === section)!;
    const result = document.createElement("p");
    result.className = "result";
    result.setAttribute("role", "status");
    result.hidden = true;
    (section === "profiles" ? document.getElementById("manager-profile-detail")! : panel).append(result);

    let anchor: Element | null = null;
    let expiry: number | undefined;
    const clear = () => { window.clearTimeout(expiry); result.hidden = true; result.textContent = ""; };
    panel.addEventListener("change", event => {
      clear(); anchor = (event.target as Element).closest(".row") ?? event.target as Element;
    }, true);
    panel.addEventListener("click", event => {
      const button = (event.target as Element).closest("button");
      if (button) {
        clear();
        anchor = button.closest(".row, .actions") ?? button;
      }
    }, true);
    // Controls already show most successful changes, so other success text is
    // dropped. Failures and actionable results stay; "transient" is for a
    // success whose control disappears and clears after five seconds.
    return (message: string, tone: "neutral" | "success" | "error" = "neutral", display: boolean | "transient" = false) => {
      clear();
      if (!message || (tone !== "error" && !display)) return;
      if (anchor?.isConnected && panel.contains(anchor)) anchor.after(result);
      else if (fallback?.isConnected) fallback.after(result);
      else panel.append(result);
      result.textContent = message;
      result.hidden = false;
      if (display === "transient") expiry = window.setTimeout(() => { if (result.textContent === message) clear(); }, 5000);
    };
  }
  const setFeedback = feedbackFor("environment", document.getElementById("overview-environment-controls")!);
  const settingsFeedback = feedbackFor("settings");
  const profilesFeedback = feedbackFor("profiles");
  const notifyEnvironmentChanged = () => window.dispatchEvent(new Event("dsh-work:environment-changed"));
  function adoptEnvironment(next: ManagerSnapshot) {
    snapshot = next; renderSelection(); renderOverview(); renderProfiles(); renderRuntimes();
  }
  const versionPoints = mountRestorePoints(document.getElementById("version-restore-points")!, next => {adoptEnvironment(next); notifyEnvironmentChanged();}, false, renderEnvironmentControls);
  const recovery = mountRecovery((next, restored) => {
    snapshot = next;
    if (restored) { managedProfile = {...restored}; profileView = "detail"; renameControls.hidden = true; }
    renderSelection(); renderOverview(); renderProfiles(); renderRuntimes();
    if (restored) { selectedProfileLabel.tabIndex = -1; selectedProfileLabel.focus(); }
  });
  const pluginsFeedback = feedbackFor("plugins");
  const runtimesFeedback = feedbackFor("runtimes", document.getElementById("manager-dsh-group")!, document.getElementById("manager-runtimes")!);
  const nodeFeedback = feedbackFor("runtimes", document.getElementById("manager-node-group")!);
  const settings = mountSettings(settingsFeedback);
  mountStorage();
  const notifications = mountNotifications(feedbackFor("notifications"));
  const pets = mountPets();
 const automation = mountAutomation(state=>{automationSnapshot=state;renderBuiltinComponents();});
  const diagnosticsPanel = mountDiagnostics({
    feedback: feedbackFor("diagnostics"),
    open: section => showSection(section),
    restart: () => HostService.Restart(),
    checkUpdates: () => { showSection("about"); void performUpdateAction(); },
  });
  const splashSettings = mountSplashSettings();

  const sectionPositions = new Map<ManagerSection, number>();
  const sectionFocus = new Map<ManagerSection, {element: HTMLElement; selector?: string}>();
  const contentScroller = document.getElementById("manager-content")!;
  contentScroller.addEventListener("focusin", event => {
    const target = event.target as HTMLElement;
    const panel = target.closest<HTMLElement>("[data-manager-panel]");
    if (panel) {
      let selector = target.id ? `#${CSS.escape(target.id)}` : undefined;
      for (const key of ["data-pet-key", "data-profile-key"]) {
        const value = target.closest<HTMLElement>(`[${key}]`)?.getAttribute(key);
        if (!selector && value) selector = `[${key}="${CSS.escape(value)}"]`;
      }
      sectionFocus.set(sectionName(panel.dataset.managerPanel ?? null), {element: target, selector});
    }
  });
  const environmentDialog = document.getElementById("overview-environment-dialog") as HTMLDialogElement;
  let environmentReturnAction: EnvironmentAction["action"] | undefined;
  document.getElementById("overview-environment-close")!.onclick = () => environmentDialog.close();
  function showEnvironment() {
    if (!environmentDialog.open) {
      environmentReturnAction = undefined;
      environmentDialog.showModal();
    }
  }
  window.addEventListener("dsh-work:environment", event => void launchEnvironment((event as CustomEvent<EnvironmentAction>).detail));
  async function launchEnvironment(request: EnvironmentAction) {
    showEnvironment();
    environmentReturnAction = request.action;
    if (!snapshot || (request.action === "restore" && !snapshot.restorePoints?.points?.some(point => point.id === request.pointId))) {
      setFeedback(t("view.loading"), "neutral", true);
      try { adoptEnvironment(await getSnapshot()); setFeedback(""); }
      catch { setFeedback(t("view.unavailable"), "error"); return; }
    }
    if (!environmentDialog.open) return;
    if (request.action === "switch") {
      if (environmentMutationBlocked()) setFeedback(t("view.unavailable"), "error");
      else editEnvironment(undefined, true);
    } else if (request.action === "save") {
      if (!versionPoints.save(() => environmentDialog.close())) setFeedback(t("points.saveFailed"), "error");
    } else if (!versionPoints.preview(request.pointId, () => environmentDialog.close())) {
      setFeedback(t("view.unavailable"), "error");
    }
  }
  function showSection(next: ManagerSection) {
    if (next === "environment") { showEnvironment(); return; }
    const changed = next !== currentSection;
    if (changed) sectionPositions.set(currentSection, contentScroller.scrollTop);
    currentSection = next;
    if (next === "diagnostics") void diagnosticsPanel.refresh();
    const sharedState = document.querySelector<HTMLElement>(".manager-load-state");
    if (sharedState) sharedState.style.display = ["environment", "profiles", "plugins", "runtimes"].includes(next) ? "" : "none";
    managerTitle.textContent = t(sectionCopy[next].title);
    sectionPicker.value = next;
    for (const panel of panels) {
      panel.hidden = panel.dataset.managerPanel !== next;
    }
    for (const item of navItems) {
      const selected = item.dataset.managerSection === next;
      item.classList.toggle("is-active", selected);
      if (selected) {
        item.setAttribute("aria-current", "page");
      } else {
        item.removeAttribute("aria-current");
      }
    }
    if (changed) {
      contentScroller.scrollTop = sectionPositions.get(next) ?? 0;
      const saved = sectionFocus.get(next);
      const previous = saved?.element.isConnected ? saved.element : saved?.selector ? document.querySelector<HTMLElement>(saved.selector) : null;
      if (previous?.isConnected && previous.getClientRects().length && !(previous as HTMLButtonElement).disabled) previous.focus({preventScroll: true});
    }
  }

  function updateActionForState(): UpdateAction | undefined {
    switch (updateState.phase) {
      case UpdatePhase.UpdateAvailable: return UpdateAction.UpdateActionDownload;
      case UpdatePhase.UpdateReady: return UpdateAction.UpdateActionInstall;
      case UpdatePhase.UpdateIdle:
      case UpdatePhase.UpdateUpToDate:
      case UpdatePhase.UpdateError: return UpdateAction.UpdateActionCheck;
      default: return undefined;
    }
  }

  function updateMessage(state: DesktopUpdateState): string {
    const target = state.targetVersion || "";
    switch (state.phase) {
      case UpdatePhase.UpdateChecking: return t("about.update.checking");
      case UpdatePhase.UpdateUpToDate: return t("about.update.upToDate");
      case UpdatePhase.UpdateAvailable: return t("about.update.available", {version: target});
      case UpdatePhase.UpdateDownloading: return t("about.update.downloading", {version: target});
      case UpdatePhase.UpdateVerifying: return t("about.update.verifying", {version: target});
      case UpdatePhase.UpdateReady: return state.errorCode === "shutdown"
        ? t("about.update.shutdownDeferred") : t("about.update.ready", {version: target});
      case UpdatePhase.UpdateInstalling: return t("about.update.installing");
      case UpdatePhase.UpdateError:
        if (state.errorCode === "check") return t("about.update.errorCheck");
        if (state.errorCode === "download") return t("about.update.errorDownload");
        if (state.errorCode === "verify") return t("about.update.errorVerify");
        if (state.errorCode === "install") return t("about.update.errorInstall");
        return t("about.update.error");
      case UpdatePhase.UpdateUnconfigured: return t("about.update.unconfigured");
      default: return t("about.update.check");
    }
  }

  function updateChannelLabel(channel: string): string {
    switch (channel) {
      case UpdateChannel.UpdateChannelBeta: return t("about.update.channelBeta");
      case UpdateChannel.UpdateChannelNightly: return t("about.update.channelNightly");
      case UpdateChannel.UpdateChannelStable: return t("about.update.channelStable");
      default: return channel;
    }
  }

  function renderUpdate() {
    const state = updateState;
    const action = updateActionForState();
    const target = state.targetVersion || "";
    aboutUpdateStatus.textContent = updateMessage(state);
    aboutUpdateTarget.textContent = target ? `v${target}` : "";
    selectedUpdateChannel = state.selectedChannel || selectedUpdateChannel;
    aboutUpdateChannel.value = selectedUpdateChannel;
    aboutUpdateChannel.disabled = updateChannelSwitchInFlight
      || state.phase === UpdatePhase.UpdateUnconfigured
      || state.phase === UpdatePhase.UpdateInstalling;
    const installedVersion = state.currentVersion || __APP_VERSION__;
    aboutUpdateChannelDetail.textContent = updateChannelFailed
      ? t("about.update.channelError")
      : state.buildChannel
        ? t("about.update.channelDetail", {version: installedVersion, channel: updateChannelLabel(state.buildChannel)})
        : t("about.update.channelInstalled", {version: installedVersion});
    aboutUpdateBadge.hidden = state.phase !== UpdatePhase.UpdateReady;
    aboutUpdateProgress.hidden = state.phase !== UpdatePhase.UpdateDownloading && state.phase !== UpdatePhase.UpdateVerifying;
    aboutUpdateProgressMeta.hidden = aboutUpdateProgress.hidden;
    if (!aboutUpdateProgress.hidden) {
      const received = Math.max(0, state.receivedBytes ?? 0);
      const total = Math.max(0, state.totalBytes ?? 0);
      if (total > 0) {
        aboutUpdateProgress.value = Math.min(100, Math.round(received / total * 100));
        aboutUpdateProgressMeta.textContent = `${formatRuntimeBytes(received)} / ${formatRuntimeBytes(total)}`;
      } else {
        aboutUpdateProgress.removeAttribute("value");
        aboutUpdateProgressMeta.textContent = formatRuntimeBytes(received);
      }
    }
    if (state.lastCheckedAt) {
      const checked = new Date(state.lastCheckedAt);
      aboutUpdateLastChecked.textContent = Number.isNaN(checked.valueOf()) ? "" : t("about.update.lastChecked", {time: checked.toLocaleString()});
    } else {
      aboutUpdateLastChecked.textContent = "";
    }
    aboutUpdateAction.textContent = state.phase === UpdatePhase.UpdateReady && state.installMode === UpdateInstallMode.UpdateInstallInstaller
      ? t("about.update.openInstaller")
        : action === UpdateAction.UpdateActionDownload ? t("about.update.download")
        : action === UpdateAction.UpdateActionInstall ? t("about.update.install")
          : state.phase === UpdatePhase.UpdateError ? t("about.update.retry") : t("about.update.check");
    aboutUpdateAction.disabled = action === undefined || state.phase === UpdatePhase.UpdateUnconfigured || state.phase === UpdatePhase.UpdateChecking || state.phase === UpdatePhase.UpdateDownloading || state.phase === UpdatePhase.UpdateVerifying || state.phase === UpdatePhase.UpdateInstalling;
  }

  async function performUpdateAction() {
    const action = updateActionForState();
    if (!action || aboutUpdateAction.disabled) return;
    aboutUpdateAction.disabled = true;
    try {
      updateState = await HostService.UpdateAction(action) as unknown as DesktopUpdateState;
      renderUpdate();
    } catch (error) {
      console.error("Could not start application update", error);
      aboutUpdateStatus.textContent = t("about.update.error");
      aboutUpdateAction.disabled = false;
    }
  }

  async function switchUpdateChannel(next: string) {
    if (updateChannelSwitchInFlight || next === selectedUpdateChannel) return;
    const previous = selectedUpdateChannel;
    const finishUpdate = beginControlUpdate(aboutUpdateChannel);
    updateChannelSwitchInFlight = true;
    updateChannelFailed = false;
    renderUpdate();
    try {
      const values = await SettingsService.SetUpdateChannel(next);
      selectedUpdateChannel = values.updateChannel;
      updateState = await HostService.GetUpdateState() as unknown as DesktopUpdateState;
    } catch (error) {
      console.error("Could not change the update channel", error);
      selectedUpdateChannel = previous;
      updateChannelFailed = true;
      try {
        updateState = await HostService.GetUpdateState() as unknown as DesktopUpdateState;
      } catch (snapshotError) {
        console.error("Could not read application update state", snapshotError);
      }
    } finally {
      updateChannelSwitchInFlight = false;
      finishUpdate();
      renderUpdate();
    }
  }
  aboutUpdateChannel.addEventListener("change", () => void switchUpdateChannel(aboutUpdateChannel.value));

  const environmentEditor = document.getElementById("environment-editor")!;
  const environmentApply = document.getElementById("environment-apply") as HTMLButtonElement;
  const environmentEdit = document.getElementById("environment-edit") as HTMLButtonElement;
  const environmentCancel = document.getElementById("environment-cancel") as HTMLButtonElement;
  const knownGoodReturn = document.getElementById("known-good-return") as HTMLButtonElement;
  let editingEnvironment = false;
  let directEnvironmentEdit = false;
  function editEnvironment(target?: ManagerRunContext, fromOverview = false) {
    if (environmentMutationBlocked()) return;
    editingEnvironment = false;
    renderSelection();
    if (target) {
      runtime.value = target.runtimeId;
      node.value = target.node.kind === "system" ? "system" : target.node.installationId ?? "";
      dataDirectory.value = target.profile.dataDirectoryId;
      fillProfiles(target.profile);
    }
    editingEnvironment = true;
    directEnvironmentEdit = fromOverview;
    environmentEditor.hidden = false;
    showSection("environment");
    renderEnvironmentControls();
    runtime.focus();
  }
  function cancelEnvironmentEdit() {
    editingEnvironment = directEnvironmentEdit = false; environmentEditor.hidden = true; renderSelection();
  }
  environmentEdit.addEventListener("click", () => editEnvironment());
  environmentCancel.addEventListener("click", () => {
    const closeDialog = directEnvironmentEdit;
    cancelEnvironmentEdit();
    if (closeDialog) environmentDialog.close();
    else environmentEdit.focus();
  });
  environmentDialog.addEventListener("close", () => {
    if (environmentDialog.open) return;
    if (editingEnvironment && !contextSwitchInFlight) cancelEnvironmentEdit();
    const action = environmentReturnAction;
    environmentReturnAction = undefined;
    if (!action) return;
    // Overview refreshes after mutations, so the button that opened the
    // dialog may no longer be the one currently in the document.
    const overview = document.querySelector<HTMLElement>(".overview-shell:not([hidden])");
    const trigger = overview?.querySelector<HTMLButtonElement>(`button[data-action="${action}"]:enabled:not([aria-disabled="true"])`);
    (trigger ?? overview)?.focus({preventScroll: true});
  });
  environmentApply.addEventListener("click", () => void switchRunContext());
  knownGoodReturn.addEventListener("click", () => { if (snapshot?.knownGood) editEnvironment(snapshot.knownGood); });
  document.getElementById("plugins-restart")!.addEventListener("click", () => { if (snapshot?.current) editEnvironment(snapshot.current); });
  const renameStart = document.getElementById("profile-rename-start") as HTMLButtonElement;
  const renameRow = document.getElementById("profile-rename-row")!;
  const finishRename = () => { renameControls.hidden = true; renameRow.hidden = false; renameStart.focus(); };
  renameStart.addEventListener("click", () => { renameControls.hidden = false; renameRow.hidden = true; profileName.focus(); profileName.select(); });
  document.getElementById("profile-rename-cancel")!.addEventListener("click", finishRename);
  profileName.addEventListener("keydown", event => {
    if (event.key === "Escape") finishRename();
    if (event.key === "Enter" && !profileRename.disabled) profileRename.click();
  });
  document.getElementById("profile-back-to-list")!.addEventListener("click", showProfileList);
  document.getElementById("profile-switch")!.addEventListener("click", () => { if (managedProfile) void switchToProfile(managedProfile); });
  document.getElementById("profile-plugins-link")!.addEventListener("click", () => showSection("plugins"));
  document.getElementById("plugins-profile-link")!.addEventListener("click", () => {
    if (snapshot?.current) selectProfile(snapshot.current.profile); else showSection("profiles");
  });
  const loadState = document.createElement("div");
  loadState.className = "manager-load-state";
  loadState.setAttribute("role", "status");
  const loadMessage = document.createElement("span");
  const loadRetry = document.createElement("button");
  loadRetry.className = "button button-secondary"; loadRetry.type = "button";
  loadRetry.textContent = t("common.retry"); loadRetry.hidden = true;
  loadMessage.textContent = t("view.loading");
  loadState.append(loadMessage, loadRetry);
  document.querySelector(".page-head")!.after(loadState);
  loadRetry.addEventListener("click", () => void refresh());
  document.getElementById("about-version")!.textContent = `DSH Work ${__APP_VERSION__}`;
  aboutUpdateAction.addEventListener("click", () => void performUpdateAction());
  document.getElementById("about-copy")!.addEventListener("click", () => void (async () => {
    const result = document.getElementById("about-result")!;
    try {
      await copyReport(await latestProblem());
      transientStatus(result, t("logs.copied"));
    } catch { result.textContent = t("logs.copyFailed"); }
  })());
  renderUpdate();

  function sameProfileRef(left: ManagerProfileRef | undefined, right: ManagerProfileRef | undefined): boolean {
    return !!left && !!right && left.dataDirectoryId === right.dataDirectoryId && left.name === right.name;
  }

  function managedProfileItem(): ManagerProfile | undefined {
    if (!managedProfile) {
      return undefined;
    }
    return (snapshot?.profiles ?? []).find((item) => sameProfileRef(item.ref, managedProfile) && (item.exists || item.kind === "app"));
  }

  function currentProfileItem(): ManagerProfile | undefined {
    const current = currentRunContext();
    if (!current) {
      return undefined;
    }
    return (snapshot?.profiles ?? []).find((item) => sameProfileRef(item.ref, current.profile));
  }

  function currentRunContext(): ManagerRunContext | undefined {
    return snapshot?.current ?? undefined;
  }

  function mutationBlocked(): boolean {
    return contextSwitchInFlight || runtimeInstallInFlight || runtimeRemovalInFlight;
  }

  function environmentMutationBlocked(): boolean {
    return !snapshot || mutationBlocked() || versionPoints.busy() || snapshot.restorePoints?.operation?.status === "running";
  }

  function currentIsAppProfile(): boolean {
    const current = currentRunContext();
    return current?.profile.dataDirectoryId === "dsh-work" && current.profile.name === "dsh-work";
  }

  function migrationOptions(): HTMLInputElement[] {
    return Array.from(profileMigrateDialog.querySelectorAll<HTMLInputElement>("[data-profile-migration-option]"));
  }

  function updateMigrationSubmit() {
    profileMigrateSubmit.disabled = migrationSubmitting || migrationAnalyzing || !migrationOptions().some(option => option.checked && !option.disabled) ||
      !migrationSource || !currentIsAppProfile() || hostStatus?.state !== "Ready" || mutationBlocked();
  }

  function appendMigrationRow(label: string, checked: boolean, disabled: boolean, status?: string, packageName?: string, dataKind?: string) {
    const row = document.createElement("label");
    row.className = "row";
    const main = document.createElement("div");
    main.className = "row-main";
    const title = document.createElement("span");
    title.textContent = label;
    main.append(title);
    if (status) {
      const detail = document.createElement("span");
      detail.className = "row-hint";
      detail.textContent = status;
      main.append(detail);
    }
    const trail = document.createElement("div");
    trail.className = "row-trail";
    const checkbox = document.createElement("input");
    checkbox.type = "checkbox";
    checkbox.checked = checked;
    checkbox.disabled = disabled;
    checkbox.setAttribute("data-profile-migration-option", "true");
    if (packageName !== undefined) checkbox.dataset.profileMigrationPackage = packageName;
    if (dataKind !== undefined) checkbox.dataset.profileMigrationKind = dataKind;
    checkbox.addEventListener("change", updateMigrationSubmit);
    trail.append(checkbox);
    row.append(main, trail);
    if (status) row.setAttribute("aria-label", `${label}, ${status}`);
    profileMigratePlugins.append(row);
  }

  function renderMigrationAnalysis(analysis: AppProfileMigrationAnalysis) {
    profileMigratePlugins.replaceChildren();
    profileMigrateData.replaceChildren();
    for (const plugin of analysis.plugins ?? []) {
      const installed = plugin.alreadyInstalled;
      appendMigrationRow(`${plugin.package} ${plugin.version}`, !installed, installed,
        installed ? t("migrate.installed") : undefined, plugin.package);
    }
    for (const item of analysis.data ?? []) {
      if (item.kind !== "patch" && item.kind !== "sessions" && item.kind !== "workspaces" && item.kind !== "credentials") continue;
      const covered = item.covered;
      const label = item.kind === "patch" ? t("migrate.patch", {count: item.count ?? 0})
        : item.kind === "sessions" ? t("migrate.sessions", {count: item.count ?? 0})
          : item.kind === "workspaces" ? t("migrate.workspaces", {count: item.count ?? 0})
            : t("migrate.credentials");
      const row = document.createElement("label");
      row.className = "row";
      const main = document.createElement("div");
      main.className = "row-main";
      const title = document.createElement("span");
      title.textContent = label;
      main.append(title);
      if (item.kind === "patch") {
        const detail = document.createElement("span");
        detail.className = "row-hint";
        detail.textContent = t("migrate.patchHint");
        main.append(detail);
      }
      if (covered) {
        const detail = document.createElement("span");
        detail.className = "row-hint";
        detail.textContent = t("migrate.covered");
        main.append(detail);
      }
      const trail = document.createElement("div");
      trail.className = "row-trail";
      const checkbox = document.createElement("input");
      checkbox.type = "checkbox";
      checkbox.checked = !covered && (item.kind === "patch" || item.kind === "sessions" || item.kind === "workspaces");
      checkbox.disabled = covered;
      checkbox.setAttribute("data-profile-migration-option", "true");
      checkbox.dataset.profileMigrationKind = item.kind;
      checkbox.addEventListener("change", updateMigrationSubmit);
      trail.append(checkbox);
      row.append(main, trail);
      if (covered) row.setAttribute("aria-label", `${label}, ${t("migrate.covered")}`);
      profileMigrateData.append(row);
    }
    if ((analysis.plugins?.length ?? 0) === 0 && (analysis.data?.length ?? 0) === 0) {
      const row = document.createElement("div");
      row.className = "row";
      const main = document.createElement("div");
      main.className = "row-main";
      main.textContent = t("migrate.nothing");
      row.append(main);
      profileMigratePlugins.append(row);
    }
    updateMigrationSubmit();
  }

  async function analyzeMigrationSource(source: AppProfileMigrationSource) {
    const generation = ++migrationAnalysisGeneration;
    migrationSource = {...source};
    migrationAnalyzing = true;
    profileMigratePlugins.replaceChildren();
    profileMigrateData.replaceChildren();
    profileMigrateFeedback.textContent = "";
    updateMigrationSubmit();
    try {
      let analysis = await analyzeAppProfileMigration(source);
      if (generation !== migrationAnalysisGeneration) return;
      const profiles = analysis.profiles ?? [];
      if (profiles.length > 0) {
        const selectedProfile = source.profile || (profiles.includes("web") ? "web" : profiles[0]);
        profileMigrateSource.replaceChildren(...profiles.map((name) => {
          const option = document.createElement("option");
          option.value = name;
          option.textContent = name;
          return option;
        }));
        profileMigrateSource.value = selectedProfile;
        profileMigrateSourceRow.hidden = false;
        if (!source.profile) {
          const selectedSource = {home: source.home, profile: selectedProfile};
          migrationSource = selectedSource;
          analysis = await analyzeAppProfileMigration(selectedSource);
          if (generation !== migrationAnalysisGeneration) return;
        }
      } else {
        profileMigrateSource.replaceChildren();
        profileMigrateSourceRow.hidden = true;
        migrationSource = {home: source.home, profile: ""};
      }
      renderMigrationAnalysis(analysis);
    } catch (error) {
      if (generation === migrationAnalysisGeneration) {
        profileMigrateFeedback.textContent = managerErrorMessage(error, "error.migrateAnalyze");
        console.error("Could not analyze DSH profile migration", error);
      }
    } finally {
      if (generation === migrationAnalysisGeneration) {
        migrationAnalyzing = false;
        updateMigrationSubmit();
      }
    }
  }

  async function openMigrationDialog(source: AppProfileMigrationSource, title: string) {
    migrationSubmitting = false;
    profileMigrateTitle.textContent = title;
    profileMigrateSourceRow.hidden = true;
    profileMigrateSource.replaceChildren();
    if (!profileMigrateDialog.open) profileMigrateDialog.showModal();
    await analyzeMigrationSource(source);
  }

  function canMutateProfile(ref: ManagerProfileRef | undefined): boolean {
    const current = currentRunContext();
    return !mutationBlocked() && !!ref && !!current && hostStatus?.state === "Ready" && sameProfileRef(ref, current.profile);
  }

  function profileLabel(ref: ManagerProfileRef): string {
    if (ref.dataDirectoryId === "dsh-work" && ref.name === "dsh-work") return "DSH Work";
    return ref.name;
  }

  function renderOverviewLane(lane: OverviewLane, fields: {runtime: HTMLElement; dataDirectory: HTMLElement; profile: HTMLElement}) {
    fields.runtime.textContent = lane.runtime
      ? `${lane.runtime.version} · ${t(lane.runtime.installed ? "value.verified" : "value.unverified")}`
      : lane.target?.runtimeId || t("value.noRuntime");
    fields.dataDirectory.textContent = lane.dataDirectory?.name ?? lane.target?.profile.dataDirectoryId ?? t("value.noDataDirectory");
    fields.profile.textContent = lane.target ? profileLabel(lane.target.profile) : t("value.noProfile");
  }

  function renderOverview() {
    recovery.render(snapshot, mutationBlocked());
    versionPoints.render(snapshot, mutationBlocked());
    renderEnvironmentControls();
    if (!snapshot) {
      return;
    }
    const model = buildOverviewModel(snapshot);
    renderOverviewLane(model.current, {
      runtime: currentRuntime,
      dataDirectory: currentDataDirectory,
      profile: currentProfile
    });
    const target = model.current.target;
    const selection = hostStatus?.launchSelection;
    const matchingLaunch = target && selection?.runtimeId === target.runtimeId && selection.profileName === target.profile.name
      && selection.nodeId === (target.node.kind === "system" ? "system" : target.node.installationId);
    const nodeVersion = target ? matchingLaunch && selection?.nodeVersion || (target.node.kind === "system"
      ? snapshot.systemNode?.version
      : snapshot.nodes?.find(node => node.id === target.node.installationId)?.version) : undefined;
    currentNode.textContent = nodeVersion ? `${nodeVersion} · ${t(target?.node.kind === "system" ? "value.system" : "value.installed")}` : "—";
    const stateKey = hostStatus?.state === "Starting" || hostStatus?.state === "Stopping"
      ? "value.switching"
      : hostStatus?.state === "Failed"
        ? "value.failed"
        : {
          active: "value.active",
          "not-running": "value.notRunning",
          "no-context": "value.noRunContext"
        }[model.state];
    currentState.textContent = t(stateKey);
    configuredContext.hidden = !model.configured || sameRunContext(model.current.target, model.configured.target);
    if (model.configured) {
      renderOverviewLane(model.configured, {
        runtime: configuredRuntime,
        dataDirectory: configuredDataDirectory,
        profile: configuredProfile
      });
    }
    knownGoodContext.hidden = !model.knownGood || sameRunContext(model.current.target, model.knownGood.target);
    knownGoodReturn.hidden = knownGoodContext.hidden;
    if (model.knownGood) {
      renderOverviewLane(model.knownGood, {
        runtime: knownGoodRuntime,
        dataDirectory: knownGoodDataDirectory,
        profile: knownGoodProfile
      });
    }
    const attempt = snapshot.lastSwitchAttempt;
    switchFailure.hidden = !attempt;
    if (attempt) {
      const targetProfile = snapshot.profiles?.find(item => sameProfileRef(item.ref, attempt.target.profile));
      const reason = targetProfile?.launchable === false ? t("switch.incompatible") : switchReason(attempt.failure.code);
      switchFailureDetail.textContent = `${t("switch.failedTarget", {profile: attempt.target.profile.name})} ${reason} ${snapshot.current ? t("switch.stillRunning", {profile: snapshot.current.profile.name}) : t("switch.stopped")}`;
      const diagnostic = document.getElementById("manager-switch-diagnostic")!;
      const report = JSON.stringify(attempt, null, 2);
      if (diagnostic.textContent !== report) diagnostic.closest("details")!.open = true;
      diagnostic.textContent = report;
      switchRetry.hidden = !attempt.failure.retryable || targetProfile?.launchable === false;
      switchRestore.hidden = !!snapshot.current || !snapshot.knownGood || attempt.rollback === "restored";
    }
  }

  function syncManagedProfile(preferred?: ManagerProfileRef) {
    const profiles = (snapshot?.profiles ?? []).filter((item) => item.exists || item.kind === "app");
    const candidate = preferred ?? managedProfile ?? snapshot?.current?.profile ?? snapshot?.configured?.profile;
    const match = candidate && profiles.find((item) => sameProfileRef(item.ref, candidate));
    if (match) {
      managedProfile = {...match.ref};
      return;
    }
    managedProfile = undefined;
  }

  function renderPluginList(item: ManagerProfile, mutable: boolean) {
    profilePlugins.replaceChildren();
    const plugins = item.plugins ?? [];
    if (plugins.length === 0) {
      const empty = document.createElement("p");
      empty.className = "empty";
      empty.textContent = item.exists ? t("profiles.noPlugins") : t("value.notInitialized");
      profilePlugins.append(empty);
    }
    for (const plugin of plugins) {
      profilePlugins.append(pluginRow(item, plugin, mutable));
    }
    upgradablePackages = mutable
      ? plugins.filter(plugin => plugin.updateCheck === "available").map(plugin => plugin.package || plugin.name)
      : [];
    upgradeAll.hidden = upgradablePackages.length < 2;
    upgradeAll.textContent = t("action.upgradeAll", {count: String(upgradablePackages.length)});
    renderLoaderTree(item, mutable);
  }

  function pluginRow(item: ManagerProfile, plugin: PluginInfo, mutable: boolean): HTMLDivElement {
    const row = document.createElement("div");
    row.className = "row";
    const text = document.createElement("div");
    text.className = "row-main";
    const name = document.createElement("strong");
    name.textContent = plugin.name;
    const detail = document.createElement("span");
    const currentVersion = plugin.currentVersion || plugin.version;
    const details = [
      plugin.disabled ? t("value.pluginDisabled") : "",
      pluginSourceLabel(plugin),
      currentVersion ? t("value.currentVersion", {version: currentVersion}) : t("value.installed"),
      plugin.availableVersion ? t("value.availableVersion", {version: plugin.availableVersion}) : "",
    ].filter(Boolean);
    detail.textContent = [
      plugin.incompatible ? t("plugins.incompatible", {dsh: plugin.incompatible.dshVersion}) : "",
      item.launchable ? details.join(" · ") : t("profiles.noDesktop"),
    ].filter(Boolean).join(" · ");

    text.append(name, detail);
    row.append(text);
    if (!mutable) return row;
    const packageName = plugin.package || plugin.name;
    if (plugin.updateCheck === "available") {
      row.append(pluginButton("action.upgrade", "button-secondary", () => mutatePlugin("upgrade", packageName)));
    }
    row.append(pluginButton("action.remove", "button-secondary", () => mutatePlugin("remove", packageName)));
    if (plugin.canToggle) {
      row.append(pluginToggleSwitch(!plugin.disabled, plugin.name, (enabled) => mutatePlugin(enabled ? "enable" : "disable", packageName)));
    }
    if (plugin.incompatible) {
      row.append(pluginButton("action.allowIncompatible", "button-secondary", () => allowIncompatible(plugin)));
    }
    return row;
  }

  function pluginButton(label: string, tone: string, action: () => Promise<void>): HTMLButtonElement {
    const button = document.createElement("button");
    button.className = `button ${tone}`;
    button.type = "button";
    button.textContent = t(label);
    button.dataset.pluginControl = "true";
    button.addEventListener("click", () => {
      button.disabled = true;
      void action().finally(() => {
        if (button.isConnected && !pluginControlsDisabled) button.disabled = false;
      });
    });
    return button;
  }

  function pluginToggleSwitch(enabled: boolean, label: string, action: (enabled: boolean) => Promise<void>): HTMLLabelElement {
    const control = createSettingSwitch({
      checked: enabled,
      ariaLabel: label,
      onChange: (nextEnabled) => {
        const input = control.querySelector<HTMLInputElement>("input");
        if (input) input.disabled = true;
        void action(nextEnabled);
      },
    });
    control.querySelector<HTMLInputElement>("input")!.dataset.pluginControl = "true";
    return control;
  }

  // renderLoaderTree shows the current profile's official loader entries as
  // official layer -> entry, initially showing only explicit profile edits.
  function renderLoaderTree(item: ManagerProfile, mutable: boolean) {
    const key = `${item.ref.dataDirectoryId}/${item.ref.name}`;
    const layers = pluginObservation?.profile === key ? pluginObservation.layers : undefined;
    if (!layers || layers.length === 0) return;
    if (loaderTree.profile !== key) loaderTree = {profile: key, open: true, showAll: false, query: "", openLayers: new Set()};
    const section = document.createElement("details");
    section.className = "plugin-official";
    section.open = loaderTree.open;
    section.addEventListener("toggle", () => {
      loaderTree.open = section.open;
    });
    const summary = document.createElement("summary");
    const toolbar = document.createElement("div");
    toolbar.className = "loader-toolbar";
    const scope = document.createElement("span");
    const showAll = document.createElement("button");
    showAll.type = "button";
    showAll.className = "button button-secondary";
    showAll.setAttribute("aria-pressed", String(loaderTree.showAll));
    toolbar.append(scope, showAll);
    const search = document.createElement("input");
    search.type = "search";
    search.className = "loader-search";
    search.placeholder = t("plugins.searchEntries");
    search.setAttribute("aria-label", t("plugins.searchEntries"));
    search.value = loaderTree.query;
    const tree = document.createElement("div");
    tree.className = "loader-tree";
    const renderTree = () => {
      tree.replaceChildren();
      const searching = !!loaderTree.query.trim();
      const scoped = filterLoaderLayers(layers, "", !loaderTree.showAll);
      summary.textContent = t("plugins.official", {count: scoped.reduce((total, layer) => total + layer.entries.length, 0)});
      scope.textContent = t(loaderTree.showAll ? "plugins.allEntries" : "plugins.modifiedEntries");
      showAll.textContent = t(loaderTree.showAll ? "plugins.showModified" : "action.showAll");
      showAll.setAttribute("aria-pressed", String(loaderTree.showAll));
      const visible = filterLoaderLayers(layers, loaderTree.query, !loaderTree.showAll);
      if (visible.length === 0) {
        const empty = document.createElement("p");
        empty.className = "empty";
        empty.textContent = t(!loaderTree.showAll && scoped.length === 0 ? "plugins.unmodified" : "plugins.noMatches");
        tree.append(empty);
        return;
      }
      for (const layer of visible) {
        const group = document.createElement("details");
        group.className = "loader-layer";
        // Modified entries are immediately visible; searches open matching layers.
        group.open = !loaderTree.showAll || searching || loaderTree.openLayers.has(layer.package);
        group.addEventListener("toggle", () => {
          if (searching || !loaderTree.showAll) return;
          if (group.open) loaderTree.openLayers.add(layer.package);
          else loaderTree.openLayers.delete(layer.package);
        });
        const title = document.createElement("summary");
        title.textContent = `${layer.package} (${layer.entries.length})`;
        group.append(title);
        for (const entry of layer.entries) {
          const row = document.createElement("div");
          row.className = "row";
          const text = document.createElement("div");
          text.className = "row-main";
          const name = document.createElement("strong");
          name.textContent = entry.id;
          const detail = document.createElement("span");
          detail.textContent = [
            entry.disabled ? t("value.pluginDisabled") : entry.defaultDisabled ? t("value.defaultOff") : entry.conditional ? t("value.conditional") : "",
            entry.package
          ].filter(Boolean).join(" · ");
          text.append(name, detail);
          row.append(text);
          if (mutable && entry.canToggle && entry.entryId) {
            row.append(pluginToggleSwitch(!entry.disabled, entry.id, (enabled) => mutatePlugin(enabled ? "enable-entry" : "disable-entry", entry.entryId)));
          }
          group.append(row);
        }
        tree.append(group);
      }
    };
    search.addEventListener("input", () => {
      loaderTree.query = search.value;
      renderTree();
    });
    showAll.addEventListener("click", () => {
      loaderTree.showAll = !loaderTree.showAll;
      renderTree();
    });
    renderTree();
    section.append(summary, toolbar, search, tree);
    profilePlugins.append(section);
  }

  function renderProfileDetail() {
    recovery.selectProfile(managedProfile);
    const item = managedProfileItem();
    if (!item) profileView = "list";
    profileListView.hidden = profileView !== "list";
    profileDetail.hidden = profileView !== "detail";
    if (!item) {
      profileName.value = "";
      profileClone.disabled = true;
      document.getElementById("profile-delete-row")!.hidden = true;
      profileBackup.disabled = true;
      profileExport.disabled = true;
      profileDelete.disabled = true;
      return;
    }
    selectedProfileLabel.textContent = profileLabel(item.ref);
    const current = currentRunContext();
    const isCurrent = !!current && sameProfileRef(item.ref, current.profile);
    const canRename = item.renamable && !isCurrent && !mutationBlocked();
    profileScopeNote.textContent = isCurrent ? t("profiles.current") : "";
    profilePluginCount.textContent = t("profiles.pluginCount", {count: item.pluginCount, plural: item.pluginCount === 1 ? "" : "s"});
    document.getElementById("profile-rename-row")!.hidden = !item.renamable || !renameControls.hidden;
    document.getElementById("profile-delete-row")!.hidden = item.kind === "app" || item.kind === "built-in";
    renameStart.disabled = !canRename;
    const switchProfile = document.getElementById("profile-switch") as HTMLButtonElement;
    switchProfile.hidden = isCurrent;
    switchProfile.disabled = !item.launchable || mutationBlocked();
    document.getElementById("profile-plugins-link")!.hidden = !isCurrent;
    if (renameControls.hidden) profileName.value = item.ref.name;
    profileName.disabled = !canRename;
    profileRename.disabled = !canRename;
    profileClone.disabled = (!item.exists && !item.autoInitialize) || mutationBlocked();
    profileBackup.disabled = !item.exists || mutationBlocked();
    profileExport.disabled = !item.exists || mutationBlocked() || exportInFlight;
    profileDelete.disabled = !item.deletable || mutationBlocked();
  }

  function renderPluginPanel() {
    const item = currentProfileItem();
    pluginEmpty.hidden = !!item;
    pluginDetail.hidden = !item;
    if (!item) {
      pluginProfileLabel.textContent = "—";
      profilePlugins.replaceChildren();
      return;
    }
    pluginProfileLabel.textContent = profileLabel(item.ref);
    const mutable = canMutateProfile(item.ref);
    pluginScopeNote.hidden = mutable || mutationBlocked();
    pluginScopeNote.textContent = t("plugins.startToEdit");
    renderPluginList(item, mutable);
    install.disabled = !mutable;
    packageInput.disabled = !mutable;
  }

  function fillProfiles(preferred?: ManagerProfileRef) {
    profile.replaceChildren();
    const profiles = (snapshot?.profiles ?? []).filter((item) => item.ref.dataDirectoryId === dataDirectory.value && (item.exists || item.kind === "app"));
    if (profiles.length === 0) {
      const option = document.createElement("option");
      option.value = "";
      option.textContent = t("profiles.noInDataDirectory");
      option.disabled = true;
      option.selected = true;
      profile.append(option);
      return;
    }
    for (const item of profiles) {
      const option = document.createElement("option");
      option.value = item.ref.name;
      const label = profileLabel(item.ref);
      option.textContent = !item.launchable ? `${label} · ${t("profiles.noDesktop")}` : label;
      option.disabled = !item.launchable;
      profile.append(option);
    }
    if (preferred && preferred.dataDirectoryId === dataDirectory.value && profiles.some((item) => item.ref.name === preferred.name)) {
      profile.value = preferred.name;
    } else if (!profiles.some((item) => item.ref.name === profile.value)) {
      profile.value = profiles[0].ref.name;
    }
  }

  function renderSelection() {
    if (editingEnvironment) return;
    const configured = snapshot?.configured;
    runtime.replaceChildren();
    for (const item of snapshot?.runtimes ?? []) {
      const option = document.createElement("option");
      option.value = item.id;
      option.textContent = `${item.version}${item.installed ? "" : ` · ${t("value.unverified")}`}`;
      runtime.append(option);
    }
    node.replaceChildren();
    const systemNode = document.createElement("option");
    systemNode.value = "system";
    systemNode.textContent = snapshot?.systemNode ? `${t("runtimes.systemNode")} ${snapshot.systemNode.version}` : t("runtimes.systemNodeUnavailable");
    systemNode.disabled = !snapshot?.systemNode;
    node.append(systemNode);
    for (const item of snapshot?.nodes ?? []) {
      if (item.ownership !== "managed" || !item.installed) continue;
      const option = document.createElement("option");
      option.value = item.id;
      option.textContent = `${item.version} · ${runtimeArtifactSourceLabel(item.installSource)}`;
      node.append(option);
    }
    dataDirectory.replaceChildren();
    for (const item of snapshot?.dataDirectories ?? []) {
      const option = document.createElement("option");
      option.value = item.id;
      option.textContent = item.name;
      dataDirectory.append(option);
    }
    if (configured) {
      runtime.value = configured.runtimeId;
      node.value = configured.node.kind === NodeSelectionKind.NodeSelectionManaged ? configured.node.installationId || "system" : "system";
      dataDirectory.value = configured.profile.dataDirectoryId;
    }
    if (!runtime.value && runtime.options.length > 0) {
      runtime.selectedIndex = 0;
    }
    if (!dataDirectory.value && dataDirectory.options.length > 0) {
      dataDirectory.selectedIndex = 0;
    }
    fillProfiles(configured?.profile);
  }

  function renderRuntimePreparations() {
    const hostPreparation = (hostStatus as (HostLifecycleStatus & {runtimePreparation?: RuntimePreparation}) | undefined)?.runtimePreparation;
    const hostKind = hostPreparation ? preparationKind(hostPreparation) : undefined;
    const preparations: Partial<Record<"node" | "dsh", RuntimePreparation>> = {...runtimePreparations};
    if (hostPreparation && hostKind && !Object.hasOwn(preparations, hostKind)) {
      preparations[hostKind] = hostPreparation;
    }
    renderRuntimePreparationCard("dsh", preparations.dsh, {
      panel: dshPreparationPanel,
      detail: dshPreparationDetail,
      progress: dshPreparationProgress,
      fill: dshPreparationProgressFill,
      meta: dshPreparationMeta,
      cancel: cancelRuntimeButtons[0]
    });
    renderRuntimePreparationCard("node", preparations.node, {
      panel: nodePreparationPanel,
      detail: nodePreparationDetail,
      progress: nodePreparationProgress,
      fill: nodePreparationProgressFill,
      meta: nodePreparationMeta,
      cancel: cancelRuntimeButtons[1]
    });
  }

  function preparationKind(preparation: RuntimePreparation): "node" | "dsh" {
    return runtimePreparationArtifactKind(preparation);
  }

  function renderRuntimePreparationCard(kind: "node" | "dsh", preparation: RuntimePreparation | undefined, view: {
    panel: HTMLElement;
    detail: HTMLParagraphElement;
    progress: HTMLDivElement;
    fill: HTMLSpanElement;
    meta: HTMLParagraphElement;
    cancel: HTMLButtonElement;
  }) {
    if (!preparation) {
      view.panel.hidden = true;
      return;
    }
    view.panel.hidden = false;
    const cancelling = runtimeCancelPending && runtimeInstallInFlight && kind === activeRuntimeKind;
    const detail = cancelling ? t("runtimes.cancelling") : runtimePreparationText(preparation);
    view.detail.textContent = detail;
    const hasProgress = preparation.hasTotal && (preparation.totalBytes ?? 0) > 0;
    const active = preparation.state !== "installed" && preparation.state !== "failed" && preparation.state !== "cancelled";
    view.progress.className = `progress-track${preparation.state === "installed" ? " complete" : preparation.state === "failed" ? " failed" : active && !hasProgress ? " indeterminate" : ""}`;
    const percentage = runtimePreparationProgressPercent(preparation);
    if (hasProgress && percentage !== undefined) {
      view.fill.style.setProperty("--progress", `${percentage}%`);
      view.progress.setAttribute("aria-valuenow", String(percentage));
      view.progress.setAttribute("aria-valuetext", `${detail} ${percentage}%`);
    } else if (preparation.state === "installed") {
      view.fill.style.setProperty("--progress", "100%");
      view.progress.setAttribute("aria-valuenow", "100");
      view.progress.setAttribute("aria-valuetext", detail);
    } else {
      view.fill.style.removeProperty("--progress");
      view.progress.removeAttribute("aria-valuenow");
      view.progress.setAttribute("aria-valuetext", detail);
    }
    const meta = [
      kind === "node" ? "Node" : "DSH",
      preparation.targetVersion ? `${t("field.version")}: ${preparation.targetVersion}` : "",
      preparation.source !== "none" ? runtimeArtifactSourceLabel(preparation.source) : ""
    ].filter(Boolean);
    if (percentage !== undefined) {
      meta.push(`${percentage}%`);
    }
    if (hasProgress) {
      meta.push(`${formatRuntimeBytes(preparation.receivedBytes ?? 0)} / ${formatRuntimeBytes(preparation.totalBytes ?? 0)}`);
    }
    if (preparation.result) {
      if (preparation.result.succeeded) {
        meta.push(t("runtimes.resultSucceeded"));
      } else if (preparation.state === "cancelled") {
        meta.push(t("runtimes.resultCancelled"));
      } else if (preparation.result.failure?.retryable) {
        meta.push(t("runtimes.resultFailedRetryable"));
      } else {
        meta.push(t("runtimes.resultFailed"));
      }
    }
    view.meta.textContent = meta.join(" · ");
    view.cancel.hidden = !preparation.canCancel || !runtimeInstallInFlight;
    view.cancel.disabled = cancelling;
    view.cancel.textContent = t(cancelling ? "runtimes.cancelling" : "common.cancel");
  }

  function selectedRunContext(): ManagerRunContext | undefined {
    if (!runtime.value || !node.value || !dataDirectory.value || !profile.value || profile.selectedOptions[0]?.disabled) {
      return undefined;
    }
    if (node.value === "system" && !snapshot?.systemNode) {
      return undefined;
    }
    return {
      runtimeId: runtime.value,
      node: node.value === "system" ? {kind: NodeSelectionKind.NodeSelectionSystem} : {kind: NodeSelectionKind.NodeSelectionManaged, installationId: node.value},
      profile: {dataDirectoryId: dataDirectory.value, name: profile.value}
    };
  }

  function setContextControlsDisabled(disabled: boolean) {
    disabled = disabled || !snapshot || runtimeInstallInFlight || runtimeRemovalInFlight;
    renderEnvironmentControls();
    runtimeVersion.disabled = disabled || runtimeInstallInFlight || releasesLoading || !snapshot?.dshReleases?.length;
    installRuntimeButton.disabled = disabled || runtimeInstallInFlight || releasesLoading || !runtimeVersion.value || !!snapshot?.runtimes?.some(item => item.version === runtimeVersion.value && item.installed);
    refreshDSHButton.disabled = disabled || runtimeInstallInFlight || releasesLoading;
    installNodeButton.disabled = disabled || runtimeInstallInFlight;
    for (const button of Array.from(profileList.querySelectorAll<HTMLButtonElement>("[data-run-context-switch]"))) {
      button.disabled = disabled;
    }
    for (const button of Array.from(document.querySelectorAll<HTMLButtonElement>("[data-context-mutation]"))) {
      button.disabled = disabled;
    }
    if (!disabled) {
      renderProfileDetail();
      renderPluginPanel();
    }
  }

  function renderEnvironmentControls() {
    const disabled = environmentMutationBlocked();
    environmentApply.disabled = disabled || !selectedRunContext();
    environmentEdit.disabled = knownGoodReturn.disabled = switchRetry.disabled = switchRestore.disabled = disabled;
    environmentCancel.disabled = contextSwitchInFlight;
    runtime.disabled = node.disabled = dataDirectory.disabled = profile.disabled = disabled;
  }

  async function switchRunContext(target?: ManagerRunContext) {
    if (environmentMutationBlocked()) {
      return;
    }
    const next = target ?? selectedRunContext();
    if (!next) {
      setFeedback(t("error.selectRunContext"), "error");
      return;
    }
    contextSwitchInFlight = true;
    setContextControlsDisabled(true);
    renderOverview();
    setFeedback(t("feedback.switchingRunContext"), "neutral", true);
    try {
      snapshot = await setRunContext(next);
      editingEnvironment = directEnvironmentEdit = false; environmentEditor.hidden = true;
      await refreshCurrentPluginObservation();
      setFeedback("");
      renderSelection();
      renderOverview();
      renderProfiles();
      renderRuntimes();
    } catch (error) {
      await refresh(next.profile).catch(() => undefined);
      const failure = snapshot?.lastSwitchAttempt;
      setFeedback(failure ? `${t("switch.failedTarget", {profile: failure.target.profile.name})} ${switchReason(failure.failure.code)}` : managerErrorMessage(error, "error.switchRunContext"), "error");
      console.error("Could not switch DSH Run context", error);
    } finally {
      contextSwitchInFlight = false;
      setContextControlsDisabled(false);
      renderOverview();
      renderProfileDetail();
      notifyEnvironmentChanged();
      if (environmentDialog.open && environmentEditor.hidden) environmentEdit.focus();
    }
  }

  async function switchToProfile(ref: ManagerProfileRef) {
	const base = snapshot?.configured ?? snapshot?.current;
	const runtimeId = base?.runtimeId;
    if (!runtimeId) {
      settingsFeedback(t("error.selectRunContext"), "error");
      return;
    }
	editEnvironment({runtimeId, node: base?.node ?? {kind: NodeSelectionKind.NodeSelectionSystem}, profile: {...ref}});
  }

  function selectProfile(ref: ManagerProfileRef) {
    managedProfile = {...ref};
    profileView = "detail";
    renameControls.hidden = true;
    document.getElementById("profile-result")!.textContent = "";
    renderProfiles();
    showSection("profiles");
    contentScroller.scrollTop = 0;
    selectedProfileLabel.tabIndex = -1;
    selectedProfileLabel.focus({preventScroll: true});
  }

  function showProfileList() {
    profileView = "list";
    renderProfiles();
    contentScroller.scrollTop = 0;
    const key = managedProfile ? `${managedProfile.dataDirectoryId}/${managedProfile.name}` : "";
    profileList.querySelector<HTMLButtonElement>(`[data-profile-key="${CSS.escape(key)}"]`)?.focus({preventScroll: true});
  }

  function renderProfiles() {
    const focusedKey = (document.activeElement as HTMLElement)?.dataset.profileKey;
    profileList.replaceChildren();
    const profiles = (snapshot?.profiles ?? []).filter((item) => item.exists || item.kind === "app");
    const current = currentRunContext();
    if (!managedProfileItem()) {
      syncManagedProfile();
    }
    if (profiles.length === 0) {
      const empty = document.createElement("p");
      empty.className = "empty";
      empty.textContent = t(snapshot ? "profiles.noProfiles" : "view.loading");
      profileList.append(empty);
      renderProfileDetail();
      renderPluginPanel();
      return;
    }
    for (const item of profiles) {
      const row = document.createElement("div");
      row.className = "row";
      const text = document.createElement("div");
      text.className = "row-main";
      const name = document.createElement("strong");
      name.textContent = profileLabel(item.ref);
      if (current && sameProfileRef(item.ref, current.profile)) name.append(stateTag(t("profiles.current")));
      const detail = document.createElement("span");
      detail.textContent = t("profiles.pluginDetail", {
        count: item.pluginCount,
        plural: item.pluginCount === 1 ? "" : "s"
      });
      text.append(name, detail);
      const choose = document.createElement("button");
      choose.className = "row-select row-drill";
      choose.type = "button";
      choose.dataset.profileKey = `${item.ref.dataDirectoryId}/${item.ref.name}`;
      choose.setAttribute("aria-label", t("profile.inspect", {profile: profileLabel(item.ref)}));
      choose.append(text, icon("chevron-right"));
      choose.addEventListener("click", () => selectProfile(item.ref));
      row.append(choose);
      profileList.append(row);
    }
    renderProfileDetail();
    renderPluginPanel();
    if (focusedKey) profileList.querySelector<HTMLButtonElement>(`[data-profile-key="${CSS.escape(focusedKey)}"]`)?.focus({preventScroll: true});
  }

  function renderRuntimes() {
    renderRuntimePreparations();
    const selectedRelease = runtimeVersion.value;
    runtimeVersion.replaceChildren();
    if (!snapshot?.dshReleases?.length) runtimeVersion.add(new Option(t(releasesLoading ? "startup.fetchingReleases" : "runtimes.fetchFirst"), ""));
    for (const release of snapshot?.dshReleases ?? []) {
      const option = document.createElement("option");
      option.value = release.version;
      option.textContent = `${release.version} · ${t(snapshot?.runtimes?.some(r => r.version === release.version && r.installed) ? "startup.localInstalled" : "startup.remoteDownload")}${release.tags?.length ? ` · ${release.tags.join(", ")}` : ""}${release.unsupported ? ` · ${t("value.unsupportedRuntime")}` : ""}`;
      option.disabled = !!release.unsupported;
      runtimeVersion.append(option);
    }
    if (selectedRelease && snapshot?.dshReleases?.some(item => item.version === selectedRelease && !item.unsupported)) runtimeVersion.value = selectedRelease;
    setContextControlsDisabled(contextSwitchInFlight);
    runtimeList.replaceChildren();
    const runtimes = snapshot?.runtimes ?? [];
    if (runtimes.length === 0) {
      const empty = document.createElement("p");
      empty.className = "empty";
      empty.textContent = t("runtimes.noRuntimes");
      runtimeList.append(empty);
    }
    for (const item of runtimes) {
      const selected = item.id === snapshot?.configured?.runtimeId;
      const row = document.createElement("div");
      row.className = `row${selected ? " is-selected" : ""}`;
      const text = document.createElement("div");
      text.className = "row-main";
      const name = document.createElement("strong");
      name.textContent = item.version;
      if (selected) name.append(stateTag(t("action.selected")));
      const detail = document.createElement("span");
      const artifactSource = item.installSource && item.installSource !== "none" ? runtimeArtifactSourceLabel(item.installSource) : "";
      detail.textContent = [item.unsupported ? t("value.unsupportedRuntime") : "", runtimeSourceLabel(item.source), t(item.installed ? "value.verified" : "value.unverified"), artifactSource]
        .filter(Boolean)
        .join(" · ");
      text.append(name, detail);
      row.append(text);
      if (!selected && item.installed && !item.unsupported && snapshot?.configured) {
        const switchButton = document.createElement("button");
        switchButton.className = "button";
        switchButton.type = "button";
        switchButton.textContent = t("action.switch");
        switchButton.disabled = contextSwitchInFlight || runtimeInstallInFlight || runtimeRemovalInFlight;
        switchButton.addEventListener("click", () => editEnvironment({...snapshot!.configured!, runtimeId: item.id}));
        row.append(switchButton);
      }
      if (item.removable) {
        const removeButton = document.createElement("button");
        removeButton.className = "button button-secondary";
        removeButton.type = "button";
        removeButton.textContent = t("action.remove");
        removeButton.dataset.contextMutation = "true";
        const protectedRuntime = [snapshot?.configured, snapshot?.current, snapshot?.knownGood].some((target) => target?.runtimeId === item.id);
        removeButton.disabled = contextSwitchInFlight || runtimeInstallInFlight || runtimeRemovalInFlight || protectedRuntime;
        removeButton.addEventListener("click", () => void (async () => {
          if (contextSwitchInFlight || runtimeInstallInFlight || runtimeRemovalInFlight) {
            return;
          }
          runtimeRemovalInFlight = true;
          runtimesFeedback("");
          renderRuntimes();
          try {
            snapshot = await removeRuntime(item.id);
            runtimesFeedback(t("feedback.removedRuntime", {version: item.version}), "success", "transient");
            runtimePreparations.dsh = undefined;
            operationLogs.dsh.clear();
            renderSelection();
            renderProfiles();
            renderRuntimes();
          } catch (error) {
            runtimesFeedback(managerErrorMessage(error, "error.removeRuntime"), "error");
            console.error("Could not remove DSH runtime", error);
          } finally {
            runtimeRemovalInFlight = false;
            renderRuntimes();
          }
        })());
        row.append(removeButton);
      }
      runtimeList.append(row);
    }
    nodeList.replaceChildren();
    const nodes = snapshot?.nodes ?? [];
    const systemNode = snapshot?.systemNode;
    if (systemNode) {
      const selectedSystemNode = snapshot?.configured?.node.kind === NodeSelectionKind.NodeSelectionSystem;
      const row = document.createElement("div");
      row.className = `row${selectedSystemNode ? " is-selected" : ""}`;
      const text = document.createElement("div");
      text.className = "row-main";
      const name = document.createElement("strong");
      name.textContent = `${t("runtimes.systemNode")} ${systemNode.version}`;
      if (selectedSystemNode) name.append(stateTag(t("action.selected")));
      const detail = document.createElement("span");
      detail.textContent = `${t("value.system")} · ${t("value.verified")}`;
      text.append(name, detail);
      row.append(text);
      if (!selectedSystemNode && snapshot?.configured) {
        const useButton = document.createElement("button");
        useButton.className = "button";
        useButton.type = "button";
        useButton.textContent = t("action.switch");
        useButton.disabled = contextSwitchInFlight || runtimeInstallInFlight || runtimeRemovalInFlight;
        useButton.addEventListener("click", () => editEnvironment({...snapshot!.configured!, node: {kind: NodeSelectionKind.NodeSelectionSystem}}));
        row.append(useButton);
      }
      nodeList.append(row);
    }
    if (nodes.length === 0) {
      const empty = document.createElement("p");
      empty.className = "empty";
      empty.textContent = t("runtimes.noNodes");
      nodeList.append(empty);
    }
    for (const item of nodes) {
      const selectedNode = snapshot?.configured?.node.kind === NodeSelectionKind.NodeSelectionManaged && snapshot.configured.node.installationId === item.id;
      const row = document.createElement("div");
      row.className = `row${selectedNode ? " is-selected" : ""}`;
      const text = document.createElement("div");
      text.className = "row-main";
      const name = document.createElement("strong");
      name.textContent = item.version;
      if (selectedNode) name.append(stateTag(t("action.selected")));
      const detail = document.createElement("span");
      detail.textContent = [t("value.installed"), runtimeArtifactSourceLabel(item.installSource), t(item.verified ? "value.verified" : "value.unverified")].join(" · ");
      text.append(name, detail);
      row.append(text);
      if (!selectedNode && item.installed && snapshot?.configured) {
        const switchButton = document.createElement("button");
        switchButton.className = "button";
        switchButton.type = "button";
        switchButton.textContent = t("action.switch");
        switchButton.disabled = contextSwitchInFlight || runtimeInstallInFlight || runtimeRemovalInFlight;
        switchButton.addEventListener("click", () => editEnvironment({...snapshot!.configured!, node: {kind: NodeSelectionKind.NodeSelectionManaged, installationId: item.id}}));
        row.append(switchButton);
      }
      if (item.removable) {
        const removeButton = document.createElement("button");
        removeButton.className = "button button-secondary";
        removeButton.type = "button";
        removeButton.textContent = t("action.remove");
        const protectedNode = [snapshot?.configured, snapshot?.current, snapshot?.knownGood].some((target) => target?.node.kind === NodeSelectionKind.NodeSelectionManaged && target.node.installationId === item.id);
        removeButton.disabled = contextSwitchInFlight || runtimeInstallInFlight || runtimeRemovalInFlight || protectedNode;
        removeButton.addEventListener("click", () => void (async () => {
          if (contextSwitchInFlight || runtimeInstallInFlight || runtimeRemovalInFlight) return;
          runtimeRemovalInFlight = true;
          nodeFeedback("");
          renderRuntimes();
          try {
            snapshot = await removeNode(item.id);
            nodeFeedback("");
            runtimePreparations.node = undefined;
            operationLogs.node.clear();
            renderSelection();
          } catch (error) {
            nodeFeedback(managerErrorMessage(error, "error.removeNode"), "error");
          } finally {
            runtimeRemovalInFlight = false;
            renderRuntimes();
          }
        })());
        row.append(removeButton);
      }
      nodeList.append(row);
    }
  }

  // The snapshot lists plugins without their registry source or update check.
  // ListPlugins observes both; the result is kept per profile and re-applied
  // to each later snapshot until a plugin change invalidates it.
  function currentPluginProfileKey(): string | undefined {
    const current = snapshot?.current;
    return current ? `${current.profile.dataDirectoryId}/${current.profile.name}` : undefined;
  }

  function applyPluginObservation() {
    const current = snapshot?.current;
    if (!current || !pluginObservation?.plugins || pluginObservation.profile !== currentPluginProfileKey()) return;
    const item = snapshot?.profiles?.find((profileItem) => sameProfileRef(profileItem.ref, current.profile));
    if (item) item.plugins = mergePluginObservation(item.plugins ?? [], pluginObservation.plugins);
  }

  function invalidatePluginObservation() {
    pluginObservation = undefined;
    pluginObservationGeneration++;
  }

  // Loader entries are local files and render first; the registry check
  // behind the plugin details can take longer.
  async function refreshCurrentPluginObservation() {
    const current = snapshot?.current;
    const profile = currentPluginProfileKey();
    if (!snapshot || !current || !profile || hostStatus?.state !== "Ready") return;
    const generation = ++pluginObservationGeneration;
    const observation: {profile: string; plugins?: PluginInfo[]; layers?: LoaderLayer[]} = {profile};
    pluginObservation = observation;
    // A plugin change or newer observation supersedes this one.
    const stale = () => generation !== pluginObservationGeneration;
    const layers = listLoaderEntries({target: {profile: current.profile}}).then((result) => {
      if (stale()) return;
      observation.layers = result ?? [];
      renderProfiles();
    }, (error) => console.error("Could not list official loader entries", error));
    const plugins = listPlugins({target: {profile: current.profile}}).then((result) => {
      if (stale()) return;
      observation.plugins = result ?? [];
      pluginObservationRetryDelay = 0;
      applyPluginObservation();
    }, (error) => {
      console.error("Could not refresh current plugin observation", error);
      if (stale()) return;
      // A Worker that just became Ready may not answer yet; retry with backoff
      // instead of keeping the snapshot listing for this profile.
      pluginObservation = undefined;
      pluginObservationRetryDelay = Math.min(Math.max(pluginObservationRetryDelay * 2, 2000), 60000);
      window.clearTimeout(pluginObservationRetry);
      pluginObservationRetry = window.setTimeout(observePluginsIfNeeded, pluginObservationRetryDelay);
    });
    await Promise.all([layers, plugins]);
  }

  function observePluginsIfNeeded() {
    const profile = currentPluginProfileKey();
    if (!profile || hostStatus?.state !== "Ready" || pluginObservation?.profile === profile || pluginObservationInFlight === profile) return;
    pluginObservationInFlight = profile;
    void refreshCurrentPluginObservation().finally(() => {
      if (pluginObservationInFlight === profile) pluginObservationInFlight = undefined;
      renderProfiles();
    });
  }

  async function refresh(preferredProfile?: ManagerProfileRef) {
    loadRetry.disabled = true;
    try {
      [snapshot, hostStatus] = await Promise.all([getSnapshot(), getHostStatus()]);
      syncPluginCheckUpdatesDisabled();
      try {
        updateState = await HostService.GetUpdateState() as unknown as DesktopUpdateState;
      } catch (error) {
        console.error("Could not read application update state", error);
      }
      applyPluginObservation();
      loadState.hidden = true;
      setContextControlsDisabled(mutationBlocked());
      renderSelection();
      syncManagedProfile(preferredProfile);
      renderOverview();
      renderProfiles();
      renderRuntimes();
      renderUpdate();
      showSection(currentSection);
      observePluginsIfNeeded();
    } catch (error) {
      loadState.hidden = false; loadRetry.hidden = false;
      loadMessage.textContent = t("view.unavailable");
      if (!snapshot) {
        for (const field of [currentState, currentRuntime, currentProfile, currentNode]) field.textContent = "—";
        profileList.textContent = "";
        pluginEmpty.hidden = true;
        setContextControlsDisabled(true);
      }
      console.error("Could not read DSH manager snapshot", error);
    }
    loadRetry.disabled = false;
    await Promise.all([settings.refresh(), notifications.refresh(), pets.refresh(), automation.refresh()]);
  }

  for (const item of navItems) {
    item.addEventListener("click", () => {
      const section = sectionName(item.dataset.managerSection ?? null);
      if (section === "profiles" && profileView === "detail") { profileView = "list"; renderProfiles(); }
      showSection(section);
    });
  }
  Events.On("settings-section", event => {
    if (typeof event.data !== "string") return;
    if (event.data === "overview") { window.dispatchEvent(new Event("dsh-work:overview-open")); return; }
    const section = sectionName(event.data);
    if (section === "profiles" && profileView === "detail") { profileView = "list"; renderProfiles(); }
    showSection(section);
    window.dispatchEvent(new Event("dsh-work:settings-open"));
  });
  Events.On("builtin-components", event => renderBuiltinComponents(event.data));
  void ShellService.GetBuiltinComponents().then(renderBuiltinComponents).catch(() => renderBuiltinComponents(undefined));
  Events.On("lifecycle", () => void refresh());
  Events.On("update-state", (event) => {
    if (event.data && typeof event.data === "object") {
      updateState = event.data as DesktopUpdateState;
      renderUpdate();
    }
  });
  const operationLogs = {
    node: mountOperationLog(nodePreparationPanel),
    dsh: mountOperationLog(dshPreparationPanel),
    plugin: mountOperationLog(document.querySelector("#manager-plugin-detail") as HTMLElement),
  };
  function beginRuntimeInstall(kind: "node" | "dsh", version?: string) {
    activeRuntimeKind = kind;
    runtimeInstallInFlight = true;
    runtimeCancelPending = false;
    (kind === "node" ? nodeFeedback : runtimesFeedback)("");
    operationLogs[kind].clear();
    runtimePreparations[kind] = {artifactKind: kind, state: "resolving-toolchain", operation: "none", targetVersion: version, source: "none", hasTotal: false, canCancel: false};
    renderRuntimes();
  }
  Events.On("acquisition", (event) => {
    const status = event.data as OperationStatus;
    const preparation = acquisitionPreparation(status);
    if (!preparation) return;
    const kind = status.artifact.kind === "plugin" ? "plugin" : status.artifact.kind === "node" ? "node" : "dsh";
    const log = operationLogs[kind];
    if (status.log) {
      log.append(status.operationId, status.log);
      if (status.step === "output") return;
    }
    let message = kind === "plugin" && status.state === "active" ? t("logs.pluginApplying") : runtimePreparationText(preparation);
    if (status.state === "active" && status.step.startsWith("detect-")) message = t("runtimes.checkingTools");
    if (status.state === "succeeded") message = t("runtimes.resultSucceeded");
    if (kind === "plugin") {
      const result = document.getElementById("plugin-operation-status")!;
      if (status.state === "succeeded") transientStatus(result, message);
      else result.textContent = message;
    }
    if (status.route) message += ` · ${runtimeArtifactSourceLabel(status.route)}`;
    if (status.artifact.version) message += ` · ${status.artifact.version}`;
    if (status.receivedBytes) message += ` · ${formatRuntimeBytes(status.receivedBytes)}${status.hasTotal ? ` / ${formatRuntimeBytes(status.totalBytes ?? 0)}` : ""}`;
    const bucket = status.hasTotal && status.totalBytes ? Math.floor((status.receivedBytes ?? 0) / status.totalBytes * 10) : Math.floor((status.receivedBytes ?? 0) / (5 * 1024 * 1024));
    log.append(status.operationId, message, status.state === "failed", `${status.state}/${status.step}/${status.route}/${bucket}`);
    if (kind !== "plugin") {
      runtimePreparations[kind] = preparation;
      if (status.state !== "active") (kind === "node" ? nodeFeedback : runtimesFeedback)("");
      renderRuntimePreparations();
    }
  });
  setContextControlsDisabled(true);
  for (const field of [currentState, currentRuntime, currentProfile, currentNode]) field.textContent = "—";
  pluginEmpty.hidden = true;
  showSection(currentSection);
  subscribeLocale(() => {
    Object.values(operationLogs).forEach(log => log.labels());
    showSection(currentSection);
    renderSelection();
    renderOverview();
    renderProfiles();
    renderRuntimes();
    renderUpdate();
    renderBuiltinComponents();
    pets.renderLocale();
    splashSettings.renderLocale();
  });

  dataDirectory.addEventListener("change", () => fillProfiles());
  for (const control of [runtime, node, dataDirectory, profile]) control.addEventListener("change", renderEnvironmentControls);
  window.addEventListener("focus", () => {
    void refresh();
  });
  document.addEventListener("visibilitychange", () => {
    if (document.visibilityState === "visible") {
      void refresh();
    }
  });

  function explicitPluginTarget() {
    const current = currentRunContext();
    if (!current) {
      throw new Error(t("error.selectPluginTarget"));
    }
    if (!canMutateProfile(current.profile)) {
      throw new Error(t("error.profileReadOnly"));
    }
    return {profile: {...current.profile}};
  }

  function setPluginControlsDisabled(disabled: boolean) {
    const item = managedProfileItem();
    const currentItem = currentProfileItem();
    const current = currentRunContext();
    const isCurrent = !!item && !!current && sameProfileRef(item.ref, current.profile);
    const canRename = !!item?.renamable && !isCurrent && !mutationBlocked();
    install.disabled = disabled || !canMutateProfile(currentItem?.ref);
    packageInput.disabled = disabled || !canMutateProfile(currentItem?.ref);
    profileName.disabled = disabled || !canRename;
    profileRename.disabled = disabled || !canRename;
    profileClone.disabled = disabled || (!item?.exists && !item?.autoInitialize) || mutationBlocked();
    profileBackup.disabled = disabled || !item?.exists || mutationBlocked();
    profileDelete.disabled = disabled || !item?.deletable || mutationBlocked();
    for (const control of Array.from(profilePlugins.querySelectorAll<HTMLButtonElement | HTMLInputElement>("[data-plugin-control]"))) {
      control.disabled = disabled;
    }
    upgradeAll.disabled = disabled;
    pluginControlsDisabled = disabled;
    syncPluginCheckUpdatesDisabled();
  }

  function syncPluginCheckUpdatesDisabled() {
    checkUpdates.disabled = pluginControlsDisabled || checkingPluginUpdates || hostStatus?.state !== "Ready";
  }

  // Upgrades every plugin with an available update in one Worker restart.
  async function upgradeAllPlugins() {
    const packages = [...upgradablePackages];
    if (packages.length === 0) return;
    let target: {profile: ProfileRef} | undefined;
    try {
      target = explicitPluginTarget();
      setPluginControlsDisabled(true);
      const result = await upgradePlugins({target, packages});
      invalidatePluginObservation();
      await refresh(target.profile);
      document.getElementById("plugins-restart")!.hidden = !result.restartRequired;
      pluginsFeedback(t("feedback.pluginsUpgraded", {profile: result.profile.name, count: String(packages.length)}), "success");
    } catch (error) {
      // A failed candidate may have restored the previous environment.
      await Promise.allSettled([refresh()]);
      if (target && isPluginIncompatible(error)) {
        if (!window.confirm(t("confirm.upgradeAllIncompatible"))) {
          pluginsFeedback(t("error.pluginIncompatible"), "error");
          return;
        }
        try {
          const result = await upgradePlugins({target, packages, acceptIncompatible: true});
          invalidatePluginObservation();
          await refresh(target.profile);
          document.getElementById("plugins-restart")!.hidden = !result.restartRequired;
          pluginsFeedback(t("feedback.pluginsUpgraded", {profile: result.profile.name, count: String(packages.length)}), "success");
        } catch (retryError) {
          await Promise.allSettled([refresh()]);
          pluginsFeedback(managerErrorMessage(retryError, "error.changePlugins"), "error");
          console.error("Could not upgrade profile plugins", retryError);
        }
        return;
      }
      pluginsFeedback(managerErrorMessage(error, "error.changePlugins"), "error");
      console.error("Could not upgrade profile plugins", error);
    } finally {
      setPluginControlsDisabled(false);
    }
  }

  async function mutatePlugin(operation: "install" | "upgrade" | "remove" | "disable" | "enable" | "disable-entry" | "enable-entry", packageOverride?: string) {
    const packageSpec = (packageOverride ?? packageInput.value).trim();
    if (!packageSpec) {
      pluginsFeedback(t("error.enterPackage"), "error");
      if (operation === "install") {
        packageInput.focus();
      }
      return;
    }
    let target: {profile: ProfileRef} | undefined;
    try {
      target = explicitPluginTarget();
      setPluginControlsDisabled(true);
      const result = operation === "disable-entry" || operation === "enable-entry"
        ? await setLoaderEntryDisabled({target, id: packageSpec, disabled: operation === "disable-entry"})
        : operation === "install"
        ? await installPlugin({target, package: packageSpec})
        : operation === "upgrade"
          ? await upgradePlugin({target, package: packageSpec})
          : operation === "remove"
            ? await removePlugin({target, package: packageSpec})
            : await setPluginDisabled({target, package: packageSpec, disabled: operation === "disable"});
      invalidatePluginObservation();
      await refresh(target.profile);
      document.getElementById("plugins-restart")!.hidden = !result.restartRequired;
      const feedbackKey = {install: "feedback.pluginInstalled", upgrade: "feedback.pluginUpgraded", remove: "feedback.pluginRemoved", disable: "feedback.pluginDisabled", enable: "feedback.pluginEnabled", "disable-entry": "feedback.entryDisabled", "enable-entry": "feedback.entryEnabled"}[operation];
      pluginsFeedback(result.restartRequired
        ? t("feedback.pluginChangedRestart")
        : t(feedbackKey, {profile: result.profile.name}), "success", result.restartRequired);
    } catch (error) {
      // A failed candidate may have restored the previous environment.
      await Promise.allSettled([refresh()]);
      if (target && (operation === "install" || operation === "upgrade") && isPluginIncompatible(error)) {
        if (!window.confirm(t("confirm.installIncompatible", {plugin: packageSpec}))) {
          pluginsFeedback(t("error.pluginIncompatible"), "error");
          return;
        }
        try {
          const result = operation === "install"
            ? await installPlugin({target, package: packageSpec, acceptIncompatible: true})
            : await upgradePlugin({target, package: packageSpec, acceptIncompatible: true});
          invalidatePluginObservation();
          await refresh(target.profile);
          document.getElementById("plugins-restart")!.hidden = !result.restartRequired;
          const feedbackKey = operation === "install" ? "feedback.pluginInstalled" : "feedback.pluginUpgraded";
          pluginsFeedback(result.restartRequired
            ? t("feedback.pluginChangedRestart")
            : t(feedbackKey, {profile: result.profile.name}), "success", result.restartRequired);
        } catch (retryError) {
          await Promise.allSettled([refresh()]);
          pluginsFeedback(managerErrorMessage(retryError, "error.changePlugins"), "error");
          console.error("Could not change profile plugin", retryError);
        }
        return;
      }
      pluginsFeedback(managerErrorMessage(error, "error.changePlugins"), "error");
      console.error("Could not change profile plugin", error);
    } finally {
      setPluginControlsDisabled(false);
    }
  }

  async function allowIncompatible(plugin: PluginInfo) {
    const incompatible = plugin.incompatible;
    if (!incompatible || !window.confirm(t("confirm.allowIncompatible", {plugin: plugin.name, dsh: incompatible.dshVersion}))) return;
    try {
      const target = explicitPluginTarget();
      setPluginControlsDisabled(true);
      const result = await allowIncompatiblePlugin({
        target,
        package: plugin.package || plugin.name,
        version: incompatible.version,
        dshVersion: incompatible.dshVersion,
      });
      invalidatePluginObservation();
      await refresh(target.profile);
      document.getElementById("plugins-restart")!.hidden = !result.restartRequired;
      pluginsFeedback(t("feedback.pluginEnabled", {profile: result.profile.name}), "success", true);
    } catch (error) {
      await Promise.allSettled([refresh()]);
      pluginsFeedback(managerErrorMessage(error, "error.changePlugins"), "error");
      console.error("Could not allow incompatible plugin", error);
    } finally {
      setPluginControlsDisabled(false);
    }
  }

  install.addEventListener("click", () => void mutatePlugin("install"));
  upgradeAll.addEventListener("click", () => void upgradeAllPlugins());
  checkUpdates.addEventListener("click", () => void (async () => {
    checkingPluginUpdates = true;
    checkUpdates.disabled = true;
    checkUpdates.textContent = t("feedback.checkingPluginUpdates");
    try {
      invalidatePluginObservation();
      await refreshCurrentPluginObservation();
      renderProfiles();
      // A failed listing clears the observation; an unreachable registry leaves
      // public plugins without an update verdict. Either way the check failed.
      const checked = pluginObservation?.plugins;
      if (!checked || checked.some((plugin) => plugin.sourceKind === "public-registry" && plugin.updateCheck === "unknown")) {
        pluginsFeedback(t("error.checkPluginUpdates"), "error");
      }
    } finally {
      checkingPluginUpdates = false;
      checkUpdates.textContent = t("action.checkPluginUpdates");
      checkUpdates.disabled = false;
      syncPluginCheckUpdatesDisabled();
    }
  })());

  profileRename.addEventListener("click", () => void (async () => {
    const item = managedProfileItem();
    if (!item || !item.renamable) {
      return;
    }
    const nextName = profileName.value.trim();
    if (!nextName) {
      profilesFeedback(t("error.profileNameRequired"), "error");
      profileName.focus();
      return;
    }
    profileRename.disabled = true;
    profileName.disabled = true;
    try {
      snapshot = await renameProfile({profile: item.ref, newName: nextName});
      managedProfile = {dataDirectoryId: item.ref.dataDirectoryId, name: nextName};
      renderSelection();
      renderOverview();
      renderProfiles();
      renderRuntimes();
      renameControls.hidden = true;
      renameStart.focus();
      profilesFeedback(t("feedback.profileRenamed", {profile: nextName}), "success");
    } catch (error) {
      profilesFeedback(managerErrorMessage(error, "error.renameProfile"), "error");
      console.error("Could not rename DSH profile", error);
    } finally {
      renderProfileDetail();
    }
  })());

  profileClone.addEventListener("click", () => void (async () => {
    const item = managedProfileItem();
    if ((!item?.exists && !item?.autoInitialize) || contextSwitchInFlight) {
      return;
    }
    profileClone.disabled = true;
    try {
      const result = await cloneProfile({profile: item.ref});
      snapshot = result.snapshot;
      managedProfile = {...result.profile};
      renameControls.hidden = true;
      renderSelection();
      renderOverview();
      renderProfiles();
      renderRuntimes();
      showSection("profiles");
      profilesFeedback(t("feedback.profileCloned", {profile: result.profile.name}), "success");
    } catch (error) {
      profilesFeedback(managerErrorMessage(error, "error.cloneProfile"), "error");
      console.error("Could not clone DSH profile", error);
    } finally {
      renderProfileDetail();
    }
  })());

  document.getElementById("profile-migrate-close")!.addEventListener("click", () => profileMigrateDialog.close());

  profileMigrateSource.addEventListener("change", () => {
    if (!migrationSource) return;
    const source = {home: migrationSource.home, profile: profileMigrateSource.value};
    void analyzeMigrationSource(source);
  });

  dshImport.addEventListener("click", () => void (async () => {
    if (!currentIsAppProfile() || hostStatus?.state !== "Ready" || mutationBlocked()) {
      profilesFeedback(t("migrate.switchFirst"), "error");
      return;
    }
    try {
      const start = await defaultImportDirectory();
      const chosen = await StorageService.ChooseDirectory(start);
      if (!chosen) return;
      await openMigrationDialog({home: chosen, profile: ""}, t("migrate.titleFolder", {path: chosen}));
    } catch (error) {
      profilesFeedback(managerErrorMessage(error, "error.migrateAnalyze"), "error");
      console.error("Could not choose DSH import folder", error);
    }
  })());

  profileMigrateSubmit.addEventListener("click", () => void (async () => {
    if (!migrationSource || profileMigrateSubmit.disabled) return;
    const options = migrationOptions().filter(option => option.checked && !option.disabled);
    const request = {
      source: {...migrationSource},
      plugins: options.map(option => option.dataset.profileMigrationPackage).filter((name): name is string => name !== undefined),
      patch: options.some(option => option.dataset.profileMigrationKind === "patch"),
      credentials: options.some(option => option.dataset.profileMigrationKind === "credentials"),
      sessions: options.some(option => option.dataset.profileMigrationKind === "sessions"),
      workspaces: options.some(option => option.dataset.profileMigrationKind === "workspaces"),
    };
    migrationSubmitting = true;
    profileMigrateFeedback.textContent = "";
    updateMigrationSubmit();
    try {
      const result = await migrateToAppProfile(request);
      profileMigrateDialog.close();
      migrationSource = undefined;
      snapshot = result.snapshot;
      renderSelection();
      renderOverview();
      renderProfiles();
      renderRuntimes();
      const failures = result.report.failures ?? [];
      if (failures.length === 0) {
        profilesFeedback(t("feedback.profileMigrated"), "success");
      } else {
        const items = failures.map(failure => `${failure.item}: ${failure.message}`).join("; ");
        profilesFeedback(t("feedback.profileMigratedPartly", {items}), "error");
      }
    } catch (error) {
      profileMigrateFeedback.textContent = managerErrorMessage(error, "error.migrateProfile");
      console.error("Could not migrate DSH profile", error);
    } finally {
      migrationSubmitting = false;
      updateMigrationSubmit();
    }
  })());

  profileDelete.addEventListener("click", () => void (async () => {
    const item = managedProfileItem();
    if (!item?.deletable || contextSwitchInFlight) {
      return;
    }
    if (!window.confirm(t("confirm.deleteProfile", {profile: profileLabel(item.ref)}))) {
      return;
    }
    profileDelete.disabled = true;
    try {
      snapshot = await deleteProfile({profile: item.ref});
      managedProfile = undefined;
      renderSelection();
      renderOverview();
      renderProfiles();
      renderRuntimes();
      showSection("profiles");
      profilesFeedback(t("feedback.profileDeleted", {profile: profileLabel(item.ref)}), "success");
    } catch (error) {
      profilesFeedback(managerErrorMessage(error, "error.deleteProfile"), "error");
      console.error("Could not delete DSH profile", error);
    } finally {
      renderProfileDetail();
    }
  })());

  profileExport.addEventListener("click", () => void (async () => {
    const item = managedProfileItem();
    if (!item?.exists || mutationBlocked() || exportInFlight) return;
    exportInFlight = true;
    profileExport.disabled = true;
    try {
      const file = await ManagerService.ExportProfile(item.ref);
      if (file) profilesFeedback(t("feedback.profileExported", {file}), "success", true);
    } catch (error) { profilesFeedback(managerErrorMessage(error, "error.exportProfile"), "error"); }
    finally { exportInFlight = false; renderProfileDetail(); }
  })());

  profileBackup.addEventListener("click", () => void (async () => {
    const item = managedProfileItem();
    if (!item?.exists || contextSwitchInFlight) {
      return;
    }
    profileBackup.disabled = true;
    try {
      const result = await backupProfile({profile: item.ref});
      recovery.backupCreated(result);
    } catch (error) {
      profilesFeedback(managerErrorMessage(error, "error.backupProfile"), "error");
      console.error("Could not back up DSH profile", error);
    } finally {
      renderProfileDetail();
    }
  })());

  installRuntimeButton.addEventListener("click", () => void (async () => {
    if (contextSwitchInFlight || runtimeInstallInFlight || runtimeRemovalInFlight) {
      return;
    }
    const version = runtimeVersion.value.trim();
    if (!version) {
      runtimesFeedback(t("error.noDshRelease"), "error");
      return;
    }
    beginRuntimeInstall("dsh", version);
    try {
      snapshot = await installRuntime(version);
      runtimesFeedback(t("feedback.installedRuntime", {version}), "success");
      runtimeVersion.value = "";
      renderSelection();
      renderOverview();
      renderProfiles();
      renderRuntimes();
    } catch (error) {
      if (!runtimePreparations.dsh?.result && runtimePreparations.dsh?.state !== "cancelled") {
        runtimePreparations.dsh = undefined;
        runtimesFeedback(managerErrorMessage(error, "error.installRuntime"), "error");
      }
      console.error("Could not install DSH runtime", error);
    } finally {
      runtimeInstallInFlight = false;
      runtimeCancelPending = false;
      renderRuntimes();
    }
  })());

  runtimeVersion.addEventListener("change", () => setContextControlsDisabled(contextSwitchInFlight));
  refreshDSHButton.addEventListener("click", () => void (async () => {
	releasesLoading = true;
	renderRuntimes();
	refreshDSHButton.textContent = t("startup.fetchingReleases");
	try { snapshot = await refreshDSHReleases(); renderRuntimes(); runtimesFeedback(t("feedback.dshReleasesRefreshed"), "success"); }
	catch (error) { runtimesFeedback(managerErrorMessage(error, "error.refreshDshReleases"), "error"); }
	finally { releasesLoading = false; refreshDSHButton.textContent = t("action.refresh"); renderRuntimes(); }
  })());

  installNodeButton.addEventListener("click", () => void (async () => {
	if (contextSwitchInFlight || runtimeInstallInFlight || runtimeRemovalInFlight) return;
	beginRuntimeInstall("node");
	try { snapshot = await installLatestNode(); renderSelection(); nodeFeedback(""); }
	catch (error) {
	    if (!runtimePreparations.node?.result && runtimePreparations.node?.state !== "cancelled") {
        runtimePreparations.node = undefined;
        nodeFeedback(managerErrorMessage(error, "error.installNode"), "error");
      }
    }
	finally { runtimeInstallInFlight = false; runtimeCancelPending = false; renderRuntimes(); }
  })());

  document.getElementById("manager-switch-copy")!.addEventListener("click", () => void (async () => {
    try {
      await navigator.clipboard.writeText(document.getElementById("manager-switch-diagnostic")!.textContent ?? "");
      settingsFeedback(t("logs.copied"), "success");
    } catch { settingsFeedback(t("logs.copyFailed"), "error"); }
  })());
  switchRetry.addEventListener("click", () => {
    if (snapshot?.lastSwitchAttempt) void switchRunContext(snapshot.lastSwitchAttempt.target);
  });

  switchRestore.addEventListener("click", () => void (async () => {
	try { snapshot = await restoreKnownGood(); await refreshCurrentPluginObservation(); renderSelection(); renderOverview(); renderProfiles(); renderRuntimes(); }
	catch (error) { await refresh().catch(() => undefined); settingsFeedback(managerErrorMessage(error, "error.switchRunContext"), "error"); }
  })());

  for (const cancelRuntimeButton of cancelRuntimeButtons) {
    cancelRuntimeButton.addEventListener("click", () => void (async () => {
      if (!runtimeInstallInFlight || runtimeCancelPending) {
        return;
      }
      runtimeCancelPending = true;
      renderRuntimePreparations();
      try {
        await cancelRuntime();
      } catch (error) {
        runtimeCancelPending = false;
        (activeRuntimeKind === "node" ? nodeFeedback : runtimesFeedback)(managerErrorMessage(error, "error.cancelRuntime"), "error");
        renderRuntimePreparations();
        console.error("Could not cancel runtime preparation", error);
      }
    })());
  }

  void refresh(managedProfile);
}
