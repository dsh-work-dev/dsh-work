import {createSignal} from "solid-js";
import {render} from "@solidjs/web";
import type {Snapshot as AutomationSnapshot} from "../../../bindings/github.com/local/dsh-work/internal/automation";
import type {
  ProfileRef,
  RunContext,
  Snapshot as ManagerSnapshot,
} from "../../../bindings/github.com/local/dsh-work/internal/dshmanager";
import type {Status as HostLifecycleStatus} from "../../../bindings/github.com/local/dsh-work/internal/lifecycle/models";
import {SettingsSidebar} from "./SettingsSidebar";
import {ThemesPage} from "./ThemesPage";
import {PermissionsPage, PrivacyPage} from "./PrivacyPage";
import {AboutPage, type AboutPageHandle} from "./pages/AboutPage";
import {BrowserPage} from "./pages/BrowserPage";
import {ComputerPage} from "./pages/ComputerPage";
import {DiagnosticsPage} from "./pages/DiagnosticsPage";
import {GeneralPage} from "./pages/GeneralPage";
import {NotificationsPage} from "./pages/NotificationsPage";
import {PetsPage} from "./pages/PetsPage";
import {PluginsPage} from "./pages/PluginsPage";
import {ProfilesPage} from "./pages/ProfilesPage";
import {RuntimesPage} from "./pages/RuntimesPage";
import {SplashPage} from "./pages/SplashPage";
import {StoragePage} from "./pages/StoragePage";
import type {SettingsSectionId} from "./registry";

export interface Settings2Handle {
  setActiveSection: (section: SettingsSectionId) => void;
  setHasUpdateBadge: (visible: boolean) => void;
  setSnapshot: (next: ManagerSnapshot | undefined) => void;
  setHostStatus: (next: HostLifecycleStatus | undefined) => void;
  setMutationBlocked: (blocked: boolean) => void;
  setManagedProfile: (ref: ProfileRef | undefined) => void;
  setProfileView: (view: "list" | "detail") => void;
  setBuiltinComponents: (value: unknown) => void;
  refreshGeneral: () => Promise<boolean>;
  refreshNotifications: () => Promise<boolean>;
  refreshDiagnostics: () => Promise<void>;
  refreshAbout: () => Promise<void>;
  refreshPets: () => Promise<boolean>;
  refreshComputer: () => Promise<void>;
  refreshBrowser: () => Promise<void>;
  triggerUpdateAction: () => Promise<void>;
}

export function mountSettings2(callbacks: {
  initialSection: SettingsSectionId;
  initialRuntimeVersion?: string;
  onSelect: (section: SettingsSectionId) => void;
  onClose: () => void;
  onRestartHost: () => Promise<unknown>;
  onAdoptSnapshot: (next: ManagerSnapshot, restoredProfile?: ProfileRef) => void;
  onRefreshManager: (preferredProfile?: ProfileRef) => Promise<void>;
  onEditEnvironment: (target: RunContext) => void;
  onRuntimeBusyChange: (kind: "install" | "removal", busy: boolean) => void;
  onSelectProfile: (ref: ProfileRef) => void;
  onShowProfileList: () => void;
  onSwitchToProfile: (ref: ProfileRef) => void;
  onOpenProfileFromPlugins: (ref?: ProfileRef) => void;
}): Settings2Handle {
  const [activeSection, setActiveSection] = createSignal<SettingsSectionId>(callbacks.initialSection);
  const [hasUpdateBadge, setHasUpdateBadge] = createSignal(false);
  const [snapshot, setSnapshot] = createSignal<ManagerSnapshot | undefined>(undefined);
  const [hostStatus, setHostStatus] = createSignal<HostLifecycleStatus | undefined>(undefined);
  const [mutationBlocked, setMutationBlocked] = createSignal(true);
  const [managedProfile, setManagedProfile] = createSignal<ProfileRef | undefined>(undefined);
  const [profileView, setProfileView] = createSignal<"list" | "detail">("list");
  const [automationSnapshot, setAutomationSnapshot] = createSignal<AutomationSnapshot | undefined>(undefined);
  const [builtinComponents, setBuiltinComponents] = createSignal<unknown>(undefined);

  let refreshGeneralFn: () => Promise<boolean> = async () => true;
  let refreshNotificationsFn: () => Promise<boolean> = async () => true;
  let refreshDiagnosticsFn: () => Promise<void> = async () => {};
  let refreshPetsFn: () => Promise<boolean> = async () => true;
  let refreshComputerFn: () => Promise<void> = async () => {};
  let refreshBrowserFn: () => Promise<void> = async () => {};
  let aboutHandle: AboutPageHandle = {
    refresh: async () => {},
    triggerUpdateAction: async () => {},
  };

  const selectSection = (section: SettingsSectionId) => {
    setActiveSection(section);
    callbacks.onSelect(section);
  };

  const navHost = document.getElementById("settings-nav-mount");
  if (navHost) {
    navHost.replaceChildren();
    render(
      () => (
        <SettingsSidebar
          activeSection={activeSection}
          hasUpdateBadge={hasUpdateBadge}
          onSelect={selectSection}
          onClose={callbacks.onClose}
        />
      ),
      navHost,
    );
  }

  const themesHost = document.getElementById("manager-section-themes");
  if (themesHost) {
    themesHost.replaceChildren();
    render(() => <ThemesPage />, themesHost);
  }

  const permissionsHost = document.getElementById("manager-section-permissions");
  if (permissionsHost) {
    permissionsHost.replaceChildren();
    render(() => <PermissionsPage onNavigate={selectSection} />, permissionsHost);
  }

  const privacyHost = document.getElementById("manager-section-privacy");
  if (privacyHost) {
    privacyHost.replaceChildren();
    render(() => <PrivacyPage />, privacyHost);
  }

  const generalHost = document.getElementById("manager-section-settings");
  if (generalHost) {
    generalHost.replaceChildren();
    render(
      () => <GeneralPage onRegisterRefresh={(fn) => { refreshGeneralFn = fn; }} />,
      generalHost,
    );
  }

  const notificationsHost = document.getElementById("manager-section-notifications");
  if (notificationsHost) {
    notificationsHost.replaceChildren();
    render(
      () => <NotificationsPage onRegisterRefresh={(fn) => { refreshNotificationsFn = fn; }} />,
      notificationsHost,
    );
  }

  const diagnosticsHost = document.getElementById("manager-section-diagnostics");
  if (diagnosticsHost) {
    diagnosticsHost.replaceChildren();
    render(
      () => (
        <DiagnosticsPage
          onOpenSection={(section) => selectSection(section)}
          onRestart={callbacks.onRestartHost}
          onCheckUpdates={() => {
            selectSection("about");
            void aboutHandle.triggerUpdateAction();
          }}
          onRegisterRefresh={(fn) => { refreshDiagnosticsFn = fn; }}
        />
      ),
      diagnosticsHost,
    );
  }

  const aboutHost = document.querySelector<HTMLElement>('[data-manager-panel="about"]');
  if (aboutHost) {
    aboutHost.replaceChildren();
    render(
      () => (
        <AboutPage
          onUpdateBadgeChange={setHasUpdateBadge}
          onRegisterHandle={(handle) => { aboutHandle = handle; }}
        />
      ),
      aboutHost,
    );
  }

  const petsHost = document.getElementById("manager-section-pets");
  if (petsHost) {
    petsHost.replaceChildren();
    render(
      () => <PetsPage onRegisterRefresh={(fn) => { refreshPetsFn = fn; }} />,
      petsHost,
    );
  }

  const splashHost = document.getElementById("manager-section-splash");
  if (splashHost) {
    splashHost.replaceChildren();
    render(() => <SplashPage />, splashHost);
  }

  const storageHost = document.getElementById("manager-section-data-directories");
  if (storageHost) {
    storageHost.replaceChildren();
    render(() => <StoragePage />, storageHost);
  }

  const computerHost = document.getElementById("manager-section-computer");
  if (computerHost) {
    computerHost.replaceChildren();
    render(
      () => (
        <ComputerPage
          onRegisterRefresh={(fn) => { refreshComputerFn = fn; }}
          onSnapshotChange={setAutomationSnapshot}
        />
      ),
      computerHost,
    );
  }

  const browserHost = document.getElementById("manager-section-browser");
  if (browserHost) {
    browserHost.replaceChildren();
    render(
      () => (
        <BrowserPage
          onRegisterRefresh={(fn) => { refreshBrowserFn = fn; }}
          onSnapshotChange={setAutomationSnapshot}
        />
      ),
      browserHost,
    );
  }

  const runtimesHost = document.getElementById("manager-section-runtimes");
  if (runtimesHost) {
    runtimesHost.replaceChildren();
    render(
      () => (
        <RuntimesPage
          snapshot={snapshot}
          hostStatus={hostStatus}
          mutationBlocked={mutationBlocked}
          initialRuntimeVersion={callbacks.initialRuntimeVersion}
          onAdoptSnapshot={(next) => callbacks.onAdoptSnapshot(next)}
          onEditEnvironment={callbacks.onEditEnvironment}
          onRuntimeBusyChange={callbacks.onRuntimeBusyChange}
        />
      ),
      runtimesHost,
    );
  }

  const profilesHost = document.getElementById("manager-section-profiles");
  if (profilesHost) {
    profilesHost.replaceChildren();
    render(
      () => (
        <ProfilesPage
          snapshot={snapshot}
          hostStatus={hostStatus}
          mutationBlocked={mutationBlocked}
          managedProfile={managedProfile}
          profileView={profileView}
          onSelectProfile={callbacks.onSelectProfile}
          onShowList={callbacks.onShowProfileList}
          onAdoptSnapshot={callbacks.onAdoptSnapshot}
          onSwitchToProfile={callbacks.onSwitchToProfile}
          onOpenPlugins={() => selectSection("plugins")}
        />
      ),
      profilesHost,
    );
  }

  const pluginsHost = document.getElementById("manager-section-plugins");
  if (pluginsHost) {
    pluginsHost.replaceChildren();
    render(
      () => (
        <PluginsPage
          snapshot={snapshot}
          hostStatus={hostStatus}
          mutationBlocked={mutationBlocked}
          automationSnapshot={automationSnapshot}
          builtinComponents={builtinComponents}
          onRefresh={callbacks.onRefreshManager}
          onOpenProfile={callbacks.onOpenProfileFromPlugins}
          onEditEnvironment={callbacks.onEditEnvironment}
        />
      ),
      pluginsHost,
    );
  }

  return {
    setActiveSection,
    setHasUpdateBadge,
    setSnapshot,
    setHostStatus,
    setMutationBlocked,
    setManagedProfile,
    setProfileView,
    setBuiltinComponents,
    refreshGeneral: () => refreshGeneralFn(),
    refreshNotifications: () => refreshNotificationsFn(),
    refreshDiagnostics: () => refreshDiagnosticsFn(),
    refreshAbout: () => aboutHandle.refresh(),
    refreshPets: () => refreshPetsFn(),
    refreshComputer: () => refreshComputerFn(),
    refreshBrowser: () => refreshBrowserFn(),
    triggerUpdateAction: () => aboutHandle.triggerUpdateAction(),
  };
}
