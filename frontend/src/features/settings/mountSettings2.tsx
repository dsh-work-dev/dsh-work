import {createSignal} from "solid-js";
import {render} from "@solidjs/web";
import {CapabilityNotice, type CapabilityKey} from "./CapabilityNotice";
import {SettingsSidebar} from "./SettingsSidebar";
import {ThemesPage} from "./ThemesPage";
import {PermissionsPage, PrivacyPage} from "./PrivacyPage";
import {AboutPage, type AboutPageHandle} from "./pages/AboutPage";
import {DiagnosticsPage} from "./pages/DiagnosticsPage";
import {GeneralPage} from "./pages/GeneralPage";
import {NotificationsPage} from "./pages/NotificationsPage";
import type {SettingsSectionId} from "./registry";

export interface Settings2Handle {
  setActiveSection: (section: SettingsSectionId) => void;
  setHasUpdateBadge: (visible: boolean) => void;
  refreshGeneral: () => Promise<boolean>;
  refreshNotifications: () => Promise<boolean>;
  refreshDiagnostics: () => Promise<void>;
  refreshAbout: () => Promise<void>;
  triggerUpdateAction: () => Promise<void>;
}

function mountCapabilityBanner(panelId: string, capabilities: readonly CapabilityKey[]) {
  const panel = document.getElementById(panelId);
  if (!panel) return;
  const host = document.createElement("div");
  host.dataset.capabilityBannerHost = panelId;
  panel.prepend(host);
  render(
    () => (
      <>
        {capabilities.map((cap) => (
          <CapabilityNotice capability={cap} />
        ))}
      </>
    ),
    host,
  );
}

export function mountSettings2(callbacks: {
  initialSection: SettingsSectionId;
  onSelect: (section: SettingsSectionId) => void;
  onClose: () => void;
  onRestartHost: () => Promise<unknown>;
}): Settings2Handle {
  const [activeSection, setActiveSection] = createSignal<SettingsSectionId>(callbacks.initialSection);
  const [hasUpdateBadge, setHasUpdateBadge] = createSignal(false);

  let refreshGeneralFn: () => Promise<boolean> = async () => true;
  let refreshNotificationsFn: () => Promise<boolean> = async () => true;
  let refreshDiagnosticsFn: () => Promise<void> = async () => {};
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

  // Mount reactive capability-aware guidance banners on panels backed by optional host components.
  mountCapabilityBanner("manager-section-browser", ["embeddedBrowser", "externalBrowser"]);
  mountCapabilityBanner("manager-section-computer", ["computerControl"]);
  mountCapabilityBanner("manager-section-pets", ["pet"]);
  mountCapabilityBanner("manager-section-runtimes", ["runtimeInstall"]);

  return {
    setActiveSection,
    setHasUpdateBadge,
    refreshGeneral: () => refreshGeneralFn(),
    refreshNotifications: () => refreshNotificationsFn(),
    refreshDiagnostics: () => refreshDiagnosticsFn(),
    refreshAbout: () => aboutHandle.refresh(),
    triggerUpdateAction: () => aboutHandle.triggerUpdateAction(),
  };
}
