import {Events} from "@wailsio/runtime";
import {HostService, ManagerService, ShellService} from "../bindings/github.com/local/dsh-work/internal/desktopclient";
import {
  NodeSelectionKind,
  type DataDirectoryInfo,
  type PluginInfo,
  type PluginResult,
  type ProfileInfo,
  type ProfileRef,
  type RunContext,
  type RuntimeInfo,
  type Snapshot,
} from "../bindings/github.com/local/dsh-work/internal/dshmanager";
import type {Status as HostLifecycleStatus} from "../bindings/github.com/local/dsh-work/internal/lifecycle/models";
import {mountSettings2} from "./features/settings/mountSettings2";
import {
  managerErrorMessage,
  profileLabel,
  runtimeArtifactSourceLabel,
  sameProfileRef,
} from "./features/settings/pages/managerShared";
import type {SettingsSectionId} from "./features/settings/registry";
import {subscribeLocale, t} from "./i18n";
import {buildOverviewModel, sameRunContext, type OverviewLane} from "./overview";
import type {EnvironmentAction} from "./overview-controller";
import {mountRestorePoints} from "./restore-points";

export {
  filterLoaderLayers,
  mergePluginObservation,
  runtimePreparationArtifactKind,
  runtimePreparationProgressPercent,
} from "./features/settings/pages/managerShared";

export type ManagerProfileRef = ProfileRef;
export type ManagerRunContext = RunContext;
export type ManagerPlugin = PluginInfo;
export type ManagerProfile = ProfileInfo;
export type ManagerRuntime = RuntimeInfo;
export type ManagerDataDirectory = DataDirectoryInfo;
export type ManagerSnapshot = Snapshot;
export type ManagerPluginResult = PluginResult;

type ManagerSection = "environment" | SettingsSectionId;

function switchReason(code: string): string {
  if (code === "RUNTIME_PROFILE_INCOMPATIBLE") return t("switch.incompatible");
  if (code === "DSH_EARLY_EXIT") return t("switch.earlyExit");
  if (code === "PROFILE_PREPARATION_FAILED") return t("switch.preparationFailed");
  return t("error.switchRunContext");
}

function sectionName(value: string | null): ManagerSection {
  if (value === "backups") return "profiles";
  if (value === "overview") return "settings";
  if (
    value === "environment" ||
    value === "profiles" ||
    value === "plugins" ||
    value === "runtimes" ||
    value === "data-directories" ||
    value === "diagnostics" ||
    value === "settings" ||
    value === "notifications" ||
    value === "themes" ||
    value === "permissions" ||
    value === "privacy" ||
    value === "browser" ||
    value === "computer" ||
    value === "pets" ||
    value === "splash" ||
    value === "about"
  ) {
    return value;
  }
  return "settings";
}

const sectionCopy: Record<ManagerSection, {title: string}> = {
  environment: {title: "manager.currentEnvironment"},
  settings: {title: "manager.general"},
  themes: {title: "manager.themes"},
  permissions: {title: "manager.permissions"},
  privacy: {title: "manager.privacy"},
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
  about: {title: "manager.about"},
};

export function mountManager() {
  const query = new URLSearchParams(window.location.search);
  const initialDataDirectory = query.get("data-directory")?.trim();
  const initialProfile = query.get("profile")?.trim();
  const initialRuntimeVersion = query.get("version")?.trim() || undefined;
  let currentSection = sectionName(query.get("section"));
  let snapshot: ManagerSnapshot | undefined;
  let hostStatus: HostLifecycleStatus | undefined;
  let managedProfile: ManagerProfileRef | undefined =
    initialDataDirectory && initialProfile
      ? {dataDirectoryId: initialDataDirectory, name: initialProfile}
      : undefined;
  let profileView: "list" | "detail" = initialProfile ? "detail" : "list";
  let contextSwitchInFlight = false;
  let runtimeInstallInFlight = false;
  let runtimeRemovalInFlight = false;

  const managerTitle = document.getElementById("manager-title") as HTMLHeadingElement;
  const sectionPicker = document.getElementById("manager-section-select") as HTMLSelectElement | null;
  const panels = Array.from(document.querySelectorAll<HTMLElement>("[data-manager-panel]"));
  const contentScroller = document.getElementById("manager-content")!;

  // Overview environment dialog elements
  const environmentDialog = document.getElementById("overview-environment-dialog") as HTMLDialogElement;
  const runtime = document.getElementById("manager-runtime") as HTMLSelectElement;
  const node = document.getElementById("manager-node") as HTMLSelectElement;
  const dataDirectory = document.getElementById("manager-data-directory") as HTMLSelectElement;
  const profile = document.getElementById("manager-profile") as HTMLSelectElement;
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
  const switchFailure = document.getElementById("manager-switch-failure") as HTMLElement;
  const switchFailureDetail = document.getElementById("manager-switch-failure-detail") as HTMLParagraphElement;
  const switchRetry = document.getElementById("manager-switch-retry") as HTMLButtonElement;
  const switchRestore = document.getElementById("manager-switch-restore") as HTMLButtonElement;
  const environmentEditor = document.getElementById("environment-editor")!;
  const environmentApply = document.getElementById("environment-apply") as HTMLButtonElement;
  const environmentEdit = document.getElementById("environment-edit") as HTMLButtonElement;
  const environmentCancel = document.getElementById("environment-cancel") as HTMLButtonElement;
  const knownGoodReturn = document.getElementById("known-good-return") as HTMLButtonElement;

  let editingEnvironment = false;
  let directEnvironmentEdit = false;
  let environmentReturnAction: EnvironmentAction["action"] | undefined;

  function mutationBlocked(): boolean {
    return contextSwitchInFlight || runtimeInstallInFlight || runtimeRemovalInFlight;
  }

  function syncSettings2State() {
    settings2.setSnapshot(snapshot);
    settings2.setHostStatus(hostStatus);
    settings2.setMutationBlocked(mutationBlocked());
    settings2.setManagedProfile(managedProfile);
    settings2.setProfileView(profileView);
  }

  function syncManagedProfile(preferred?: ManagerProfileRef) {
    const profiles = (snapshot?.profiles ?? []).filter((item) => item.exists || item.kind === "app");
    const candidate = preferred ?? managedProfile ?? snapshot?.current?.profile ?? snapshot?.configured?.profile;
    const match = candidate && profiles.find((item) => sameProfileRef(item.ref, candidate));
    managedProfile = match ? {...match.ref} : undefined;
    if (!managedProfile) profileView = "list";
  }

  function adoptSnapshot(next: ManagerSnapshot, restoredProfile?: ManagerProfileRef) {
    snapshot = next;
    if (restoredProfile) {
      managedProfile = {...restoredProfile};
      profileView = "detail";
    } else {
      syncManagedProfile();
    }
    syncSettings2State();
    renderSelection();
    renderOverview();
  }

  function selectProfile(ref: ManagerProfileRef) {
    managedProfile = {...ref};
    profileView = "detail";
    syncSettings2State();
    showSection("profiles");
    contentScroller.scrollTop = 0;
  }

  function showProfileList() {
    profileView = "list";
    syncSettings2State();
    contentScroller.scrollTop = 0;
  }

  function switchToProfile(ref: ManagerProfileRef) {
    const base = snapshot?.configured ?? snapshot?.current;
    const runtimeId = base?.runtimeId;
    if (!runtimeId) {
      setFeedback(t("error.selectRunContext"), "error");
      return;
    }
    editEnvironment({
      runtimeId,
      node: base?.node ?? {kind: NodeSelectionKind.NodeSelectionSystem},
      profile: {...ref},
    });
  }

  const settings2 = mountSettings2({
    initialSection: currentSection === "environment" ? "settings" : currentSection,
    initialRuntimeVersion,
    onSelect: (section) => {
      if (section === "profiles" && profileView === "detail") {
        profileView = "list";
        syncSettings2State();
      }
      showSection(section);
    },
    onClose: () => {
      /* #manager-close click listener in shell.ts closes the settings panel */
    },
    onRestartHost: () => HostService.Restart(),
    onAdoptSnapshot: (next, restoredProfile) => {
      adoptSnapshot(next, restoredProfile);
      notifyEnvironmentChanged();
    },
    onRefreshManager: (preferredProfile) => refresh(preferredProfile),
    onEditEnvironment: (target) => editEnvironment(target),
    onRuntimeBusyChange: (kind, busy) => {
      if (kind === "install") runtimeInstallInFlight = busy;
      else runtimeRemovalInFlight = busy;
      syncSettings2State();
      renderEnvironmentControls();
    },
    onSelectProfile: selectProfile,
    onShowProfileList: showProfileList,
    onSwitchToProfile: switchToProfile,
    onOpenProfileFromPlugins: (ref) => {
      if (ref) selectProfile(ref);
      else showSection("profiles");
    },
  });

  function feedbackFor(scope: HTMLElement) {
    const result = document.createElement("p");
    result.className = "result";
    result.setAttribute("role", "status");
    result.hidden = true;
    scope.append(result);

    let anchor: Element | null = null;
    let expiry: number | undefined;
    const clear = () => {
      window.clearTimeout(expiry);
      result.hidden = true;
      result.textContent = "";
    };
    scope.addEventListener(
      "change",
      (event) => {
        clear();
        anchor = (event.target as Element).closest(".row") ?? (event.target as Element);
      },
      true,
    );
    scope.addEventListener(
      "click",
      (event) => {
        const button = (event.target as Element).closest("button");
        if (button) {
          clear();
          anchor = button.closest(".row, .actions") ?? button;
        }
      },
      true,
    );
    return (message: string, tone: "neutral" | "success" | "error" = "neutral", display: boolean | "transient" = false) => {
      clear();
      if (!message || (tone !== "error" && !display)) return;
      if (anchor?.isConnected && scope.contains(anchor)) anchor.after(result);
      else scope.append(result);
      result.textContent = message;
      result.hidden = false;
      if (display === "transient") {
        expiry = window.setTimeout(() => {
          if (result.textContent === message) clear();
        }, 5000);
      }
    };
  }

  const setFeedback = feedbackFor(document.getElementById("overview-environment-controls")!);
  const notifyEnvironmentChanged = () => window.dispatchEvent(new Event("dsh-work:environment-changed"));

  const versionPoints = mountRestorePoints(
    document.getElementById("version-restore-points")!,
    (next) => {
      adoptSnapshot(next);
      notifyEnvironmentChanged();
    },
    false,
    renderEnvironmentControls,
  );

  function environmentMutationBlocked(): boolean {
    return !snapshot || mutationBlocked() || versionPoints.busy() || snapshot.restorePoints?.operation?.status === "running";
  }

  const sectionPositions = new Map<ManagerSection, number>();
  const sectionFocus = new Map<ManagerSection, {element: HTMLElement; selector?: string}>();
  contentScroller.addEventListener("focusin", (event) => {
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

  document.getElementById("overview-environment-close")!.onclick = () => environmentDialog.close();
  function showEnvironment() {
    if (!environmentDialog.open) {
      environmentReturnAction = undefined;
      environmentDialog.showModal();
    }
  }
  window.addEventListener("dsh-work:environment", (event) =>
    void launchEnvironment((event as CustomEvent<EnvironmentAction>).detail),
  );

  async function launchEnvironment(request: EnvironmentAction) {
    showEnvironment();
    environmentReturnAction = request.action;
    if (
      !snapshot ||
      (request.action === "restore" && !snapshot.restorePoints?.points?.some((point) => point.id === request.pointId))
    ) {
      setFeedback(t("view.loading"), "neutral", true);
      try {
        adoptSnapshot(await ManagerService.GetSnapshot());
        setFeedback("");
      } catch {
        setFeedback(t("view.unavailable"), "error");
        return;
      }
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
    if (next === "environment") {
      showEnvironment();
      return;
    }
    const changed = next !== currentSection;
    if (changed) sectionPositions.set(currentSection, contentScroller.scrollTop);
    currentSection = next;
    if (next === "diagnostics") void settings2.refreshDiagnostics();
    const sharedState = document.querySelector<HTMLElement>(".manager-load-state");
    if (sharedState) sharedState.style.display = ["environment", "profiles", "plugins", "runtimes"].includes(next) ? "" : "none";
    managerTitle.textContent = t(sectionCopy[next].title);
    settings2.setActiveSection(next);
    if (sectionPicker) sectionPicker.value = next;
    for (const panel of panels) {
      panel.hidden = panel.dataset.managerPanel !== next;
    }
    if (changed) {
      contentScroller.scrollTop = sectionPositions.get(next) ?? 0;
      const saved = sectionFocus.get(next);
      const previous = saved?.element.isConnected
        ? saved.element
        : saved?.selector
          ? document.querySelector<HTMLElement>(saved.selector)
          : null;
      if (previous?.isConnected && previous.getClientRects().length && !(previous as HTMLButtonElement).disabled) {
        previous.focus({preventScroll: true});
      }
    }
  }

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
    editingEnvironment = directEnvironmentEdit = false;
    environmentEditor.hidden = true;
    renderSelection();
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
    const overview = document.querySelector<HTMLElement>(".overview-shell:not([hidden])");
    const trigger = overview?.querySelector<HTMLButtonElement>(
      `button[data-action="${action}"]:enabled:not([aria-disabled="true"])`,
    );
    (trigger ?? overview)?.focus({preventScroll: true});
  });
  environmentApply.addEventListener("click", () => void switchRunContext());
  knownGoodReturn.addEventListener("click", () => {
    if (snapshot?.knownGood) editEnvironment(snapshot.knownGood);
  });

  const loadState = document.createElement("div");
  loadState.className = "manager-load-state";
  loadState.setAttribute("role", "status");
  const loadMessage = document.createElement("span");
  const loadRetry = document.createElement("button");
  loadRetry.className = "button button-secondary";
  loadRetry.type = "button";
  loadRetry.textContent = t("common.retry");
  loadRetry.hidden = true;
  loadMessage.textContent = t("view.loading");
  loadState.append(loadMessage, loadRetry);
  document.querySelector(".page-head")!.after(loadState);
  loadRetry.addEventListener("click", () => void refresh());

  function renderOverviewLane(
    lane: OverviewLane,
    fields: {runtime: HTMLElement; dataDirectory: HTMLElement; profile: HTMLElement},
  ) {
    fields.runtime.textContent = lane.runtime
      ? `${lane.runtime.version} · ${t(lane.runtime.installed ? "value.verified" : "value.unverified")}`
      : lane.target?.runtimeId || t("value.noRuntime");
    fields.dataDirectory.textContent =
      lane.dataDirectory?.name ?? lane.target?.profile.dataDirectoryId ?? t("value.noDataDirectory");
    fields.profile.textContent = lane.target ? profileLabel(lane.target.profile) : t("value.noProfile");
  }

  function renderOverview() {
    versionPoints.render(snapshot, mutationBlocked());
    renderEnvironmentControls();
    if (!snapshot) return;
    const model = buildOverviewModel(snapshot);
    renderOverviewLane(model.current, {
      runtime: currentRuntime,
      dataDirectory: currentDataDirectory,
      profile: currentProfile,
    });
    const target = model.current.target;
    const selection = hostStatus?.launchSelection;
    const matchingLaunch =
      target &&
      selection?.runtimeId === target.runtimeId &&
      selection.profileName === target.profile.name &&
      selection.nodeId === (target.node.kind === "system" ? "system" : target.node.installationId);
    const nodeVersion = target
      ? (matchingLaunch && selection?.nodeVersion) ||
        (target.node.kind === "system"
          ? snapshot.systemNode?.version
          : snapshot.nodes?.find((n) => n.id === target.node.installationId)?.version)
      : undefined;
    currentNode.textContent = nodeVersion
      ? `${nodeVersion} · ${t(target?.node.kind === "system" ? "value.system" : "value.installed")}`
      : "—";
    const stateKey =
      hostStatus?.state === "Starting" || hostStatus?.state === "Stopping"
        ? "value.switching"
        : hostStatus?.state === "Failed"
          ? "value.failed"
          : {
              active: "value.active",
              "not-running": "value.notRunning",
              "no-context": "value.noRunContext",
            }[model.state];
    currentState.textContent = t(stateKey);
    configuredContext.hidden = !model.configured || sameRunContext(model.current.target, model.configured.target);
    if (model.configured) {
      renderOverviewLane(model.configured, {
        runtime: configuredRuntime,
        dataDirectory: configuredDataDirectory,
        profile: configuredProfile,
      });
    }
    knownGoodContext.hidden = !model.knownGood || sameRunContext(model.current.target, model.knownGood.target);
    knownGoodReturn.hidden = knownGoodContext.hidden;
    if (model.knownGood) {
      renderOverviewLane(model.knownGood, {
        runtime: knownGoodRuntime,
        dataDirectory: knownGoodDataDirectory,
        profile: knownGoodProfile,
      });
    }
    const attempt = snapshot.lastSwitchAttempt;
    switchFailure.hidden = !attempt;
    if (attempt) {
      const targetProfile = snapshot.profiles?.find((item) => sameProfileRef(item.ref, attempt.target.profile));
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

  function fillProfiles(preferred?: ManagerProfileRef) {
    profile.replaceChildren();
    const profiles = (snapshot?.profiles ?? []).filter(
      (item) => item.ref.dataDirectoryId === dataDirectory.value && (item.exists || item.kind === "app"),
    );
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
    if (
      preferred &&
      preferred.dataDirectoryId === dataDirectory.value &&
      profiles.some((item) => item.ref.name === preferred.name)
    ) {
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
    const systemNodeOption = document.createElement("option");
    systemNodeOption.value = "system";
    systemNodeOption.textContent = snapshot?.systemNode
      ? `${t("runtimes.systemNode")} ${snapshot.systemNode.version}`
      : t("runtimes.systemNodeUnavailable");
    systemNodeOption.disabled = !snapshot?.systemNode;
    node.append(systemNodeOption);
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
      node.value =
        configured.node.kind === NodeSelectionKind.NodeSelectionManaged
          ? configured.node.installationId || "system"
          : "system";
      dataDirectory.value = configured.profile.dataDirectoryId;
    }
    if (!runtime.value && runtime.options.length > 0) runtime.selectedIndex = 0;
    if (!dataDirectory.value && dataDirectory.options.length > 0) dataDirectory.selectedIndex = 0;
    fillProfiles(configured?.profile);
  }

  function selectedRunContext(): ManagerRunContext | undefined {
    if (!runtime.value || !node.value || !dataDirectory.value || !profile.value || profile.selectedOptions[0]?.disabled) {
      return undefined;
    }
    if (node.value === "system" && !snapshot?.systemNode) return undefined;
    return {
      runtimeId: runtime.value,
      node:
        node.value === "system"
          ? {kind: NodeSelectionKind.NodeSelectionSystem}
          : {kind: NodeSelectionKind.NodeSelectionManaged, installationId: node.value},
      profile: {dataDirectoryId: dataDirectory.value, name: profile.value},
    };
  }

  function renderEnvironmentControls() {
    const disabled = environmentMutationBlocked();
    environmentApply.disabled = disabled || !selectedRunContext();
    environmentEdit.disabled = knownGoodReturn.disabled = switchRetry.disabled = switchRestore.disabled = disabled;
    environmentCancel.disabled = contextSwitchInFlight;
    runtime.disabled = node.disabled = dataDirectory.disabled = profile.disabled = disabled;
  }

  async function switchRunContext(target?: ManagerRunContext) {
    if (environmentMutationBlocked()) return;
    const next = target ?? selectedRunContext();
    if (!next) {
      setFeedback(t("error.selectRunContext"), "error");
      return;
    }
    contextSwitchInFlight = true;
    syncSettings2State();
    renderOverview();
    setFeedback(t("feedback.switchingRunContext"), "neutral", true);
    try {
      snapshot = await ManagerService.SetRunContext(next);
      editingEnvironment = directEnvironmentEdit = false;
      environmentEditor.hidden = true;
      setFeedback("");
      syncManagedProfile();
      syncSettings2State();
      renderSelection();
      renderOverview();
    } catch (error) {
      await refresh(next.profile).catch(() => undefined);
      const failure = snapshot?.lastSwitchAttempt;
      setFeedback(
        failure
          ? `${t("switch.failedTarget", {profile: failure.target.profile.name})} ${switchReason(failure.failure.code)}`
          : managerErrorMessage(error, "error.switchRunContext"),
        "error",
      );
      console.error("Could not switch DSH Run context", error);
    } finally {
      contextSwitchInFlight = false;
      syncSettings2State();
      renderOverview();
      notifyEnvironmentChanged();
      if (environmentDialog.open && environmentEditor.hidden) environmentEdit.focus();
    }
  }

  async function refresh(preferredProfile?: ManagerProfileRef) {
    loadRetry.disabled = true;
    try {
      [snapshot, hostStatus] = await Promise.all([ManagerService.GetSnapshot(), HostService.GetWorkspaceStatus()]);
      loadState.hidden = true;
      syncManagedProfile(preferredProfile);
      syncSettings2State();
      renderSelection();
      renderOverview();
      showSection(currentSection);
    } catch (error) {
      loadState.hidden = false;
      loadRetry.hidden = false;
      loadMessage.textContent = t("view.unavailable");
      if (!snapshot) {
        for (const field of [currentState, currentRuntime, currentProfile, currentNode]) field.textContent = "—";
        renderEnvironmentControls();
      }
      console.error("Could not read DSH manager snapshot", error);
    }
    loadRetry.disabled = false;
    await Promise.all([
      settings2.refreshGeneral(),
      settings2.refreshNotifications(),
      settings2.refreshAbout(),
      settings2.refreshPets(),
      settings2.refreshComputer(),
      settings2.refreshBrowser(),
    ]);
  }

  Events.On("settings-section", (event) => {
    if (typeof event.data !== "string") return;
    if (event.data === "overview") {
      window.dispatchEvent(new Event("dsh-work:overview-open"));
      return;
    }
    const section = sectionName(event.data);
    if (section === "profiles" && profileView === "detail") {
      profileView = "list";
      syncSettings2State();
    }
    showSection(section);
    window.dispatchEvent(new Event("dsh-work:settings-open"));
  });
  Events.On("builtin-components", (event) => settings2.setBuiltinComponents(event.data));
  void ShellService.GetBuiltinComponents()
    .then((data) => settings2.setBuiltinComponents(data))
    .catch(() => settings2.setBuiltinComponents(undefined));
  Events.On("lifecycle", () => void refresh());

  syncSettings2State();
  renderEnvironmentControls();
  for (const field of [currentState, currentRuntime, currentProfile, currentNode]) field.textContent = "—";
  showSection(currentSection);

  subscribeLocale(() => {
    showSection(currentSection);
    renderSelection();
    renderOverview();
  });

  dataDirectory.addEventListener("change", () => fillProfiles());
  for (const control of [runtime, node, dataDirectory, profile]) {
    control.addEventListener("change", renderEnvironmentControls);
  }
  window.addEventListener("focus", () => {
    void refresh();
  });
  document.addEventListener("visibilitychange", () => {
    if (document.visibilityState === "visible") void refresh();
  });

  document.getElementById("manager-switch-copy")!.addEventListener("click", () =>
    void (async () => {
      try {
        await navigator.clipboard.writeText(document.getElementById("manager-switch-diagnostic")!.textContent ?? "");
        setFeedback(t("logs.copied"), "success");
      } catch {
        setFeedback(t("logs.copyFailed"), "error");
      }
    })(),
  );
  switchRetry.addEventListener("click", () => {
    if (snapshot?.lastSwitchAttempt) void switchRunContext(snapshot.lastSwitchAttempt.target);
  });
  switchRestore.addEventListener("click", () =>
    void (async () => {
      try {
        snapshot = await ManagerService.RestoreKnownGood();
        syncManagedProfile();
        syncSettings2State();
        renderSelection();
        renderOverview();
      } catch (error) {
        await refresh().catch(() => undefined);
        setFeedback(managerErrorMessage(error, "error.switchRunContext"), "error");
      }
    })(),
  );

  void refresh(managedProfile);
}
