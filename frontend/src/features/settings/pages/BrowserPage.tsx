import {Events} from "@wailsio/runtime";
import {createEffect, createSignal, For, Show} from "solid-js";
import {Portal} from "@solidjs/web";
import {AutomationService, EmbeddedBrowserService, SettingsService, ShellService} from "../../../../bindings/github.com/local/dsh-work/internal/desktopclient";
import type {Component, Snapshot} from "../../../../bindings/github.com/local/dsh-work/internal/automation";
import type {InstallProgress} from "../../../../bindings/github.com/local/dsh-work/internal/embeddedbrowser/distribution/models";
import type {BrowserPolicy} from "../../../../bindings/github.com/local/dsh-work/internal/settings";
import {formatRuntimeBytes} from "../../../acquisition-view";
import {browserSetupStage} from "../../../browser-setup";
import {useCapabilities, useLocale} from "../../../core/reactive/solid";
import {Button, Icon, SettingRow, SettingsGroup, SettingsSection, SwitchControl} from "../../../design-system/primitives/index";
import {CapabilityNotice} from "../CapabilityNotice";
import {componentIdentity} from "./managerShared";

const riskCategories = ["payment", "send", "publish", "delete", "install", "settings", "submit", "upload", "unknown"] as const;

export interface BrowserPageProps {
  onRegisterRefresh?: (refresh: () => Promise<void>) => void;
  onSnapshotChange?: (snapshot: Snapshot) => void;
}

function browserName(browser: string): string {
  return browser === "edge" ? "Edge" : "Chrome";
}

export function BrowserPage(props: BrowserPageProps) {
  const {t} = useLocale();
  const capabilities = useCapabilities();

  const [snapshot, setSnapshot] = createSignal<Snapshot | undefined>(undefined);
  const [embeddedInstall, setEmbeddedInstall] = createSignal<InstallProgress>({
    phase: "idle",
    downloaded: 0,
    total: 0,
    percent: 0,
  });
  const [embeddedInstallBusy, setEmbeddedInstallBusy] = createSignal(false);
  const [linkOpenTarget, setLinkOpenTarget] = createSignal<"external" | "embedded">("external");
  const [linkTargetBusy, setLinkTargetBusy] = createSignal(false);
  const [linkTargetError, setLinkTargetError] = createSignal("");
  const [busy, setBusy] = createSignal(false);
  const [checking, setChecking] = createSignal(false);
  const [busyComponents, setBusyComponents] = createSignal<Record<string, boolean>>({});
  const [componentErrors, setComponentErrors] = createSignal<Record<string, string>>({});
  const [checkError, setCheckError] = createSignal("");
  const [setupError, setSetupError] = createSignal("");
  const [statusError, setStatusError] = createSignal("");
  const [editingName, setEditingName] = createSignal<{id: string; value: string} | undefined>(undefined);

  // Browser access policy & dialogs state
  const [policyBusy, setPolicyBusy] = createSignal(false);
  const [policyStatus, setPolicyStatus] = createSignal("");
  const [siteInput, setSiteInput] = createSignal("");
  const [siteMode, setSiteMode] = createSignal("allow");
  const [siteError, setSiteError] = createSignal("");
  const [consentError, setConsentError] = createSignal("");
  const [nowTick, setNowTick] = createSignal(Date.now());
  const [statusSlot, setStatusSlot] = createSignal<Element | null>(null);

  let nameInputRef: HTMLInputElement | undefined;
  let consentDialogRef: HTMLDialogElement | undefined;
  let consentAllowRef: HTMLButtonElement | undefined;
  let siteDialogRef: HTMLDialogElement | undefined;
  let siteInputRef: HTMLInputElement | undefined;
  let historyDialogRef: HTMLDialogElement | undefined;
  let disableDialogRef: HTMLDialogElement | undefined;
  let disableCancelRef: HTMLButtonElement | undefined;
  let usesDialogRef: HTMLDialogElement | undefined;

  let shownConsentId = "";
  let disableResolver: ((allowed: boolean) => void) | undefined;
  let pendingTimer: ReturnType<typeof setTimeout> | undefined;
  let consentTimer: ReturnType<typeof setTimeout> | undefined;

  function syncStatusSlot() {
    const slot = document.querySelector("[data-shell-status-slot]");
    if (slot !== statusSlot()) setStatusSlot(slot);
  }

  function accept(next: Snapshot) {
    const current = snapshot();
    if (!current || next.revision >= current.revision) {
      setSnapshot(next);
      props.onSnapshotChange?.(next);
      syncStatusSlot();
    }
  }

  async function checkComponents(force: boolean) {
    if (checking()) return;
    setCheckError("");
    setChecking(true);
    try {
      accept(await AutomationService.CheckAutomationComponents(force));
    } catch {
      setCheckError(t("components.checkFailed"));
    } finally {
      setChecking(false);
    }
  }

  async function refresh() {
    try {
      setStatusError("");
      accept(await AutomationService.GetAutomation());
    } catch {
      setStatusError(t("error.loadSettings"));
    }
    try {
      const settings = await SettingsService.GetSettings();
      setLinkOpenTarget(settings?.linkOpenTarget === "embedded" ? "embedded" : "external");
    } catch {
      // Keep current link target when settings load fails.
    }
    void checkComponents(false);
  }

  async function saveLinkOpenTarget(next: "external" | "embedded") {
    if (linkTargetBusy() || !embeddedAvailable()) return;
    setLinkTargetBusy(true);
    setLinkTargetError("");
    try {
      const saved = await SettingsService.SetLinkOpenTarget(next);
      setLinkOpenTarget(saved?.linkOpenTarget === "embedded" ? "embedded" : "external");
    } catch {
      setLinkTargetError(t("error.saveSettings"));
    } finally {
      setLinkTargetBusy(false);
    }
  }

  async function runUpdate(operation: () => Promise<Snapshot>) {
    setBusy(true);
    setSetupError("");
    setStatusError("");
    try {
      accept(await operation());
    } catch {
      setStatusError(t("error.saveSettings"));
    } finally {
      setBusy(false);
    }
  }

  async function runSetup(operation: () => Promise<Snapshot | void>) {
    setBusy(true);
    setSetupError("");
    try {
      const result = await operation();
      if (result) accept(result);
    } catch (error) {
      const message = String(error);
      const key = message.includes("UPDATE_BUSY")
        ? "setup.update-busy"
        : message.includes("DIRECTORY_")
          ? "directoryError"
          : message.includes("NOT_CONNECTED")
            ? "connectTimeout"
            : message.includes("LAUNCH_")
              ? "launchUnavailable"
              : message.includes("PROTOCOL") || message.includes("VERSION")
                ? "protocolError"
                : message.includes("CONFLICT")
                  ? "recoverConflict"
                  : message.includes("NAME")
                    ? "nameError"
                    : message.includes("OFFLINE")
                      ? "recoverOffline"
                      : "setupFailed";
      setSetupError(t(`automation.browser.${key}`));
    } finally {
      setBusy(false);
    }
  }

  async function installComponent(component: Component, repair: boolean) {
    const id = component.id;
    setBusyComponents((prev) => ({...prev, [id]: true}));
    setComponentErrors((prev) => {
      const next = {...prev};
      delete next[id];
      return next;
    });
    try {
      accept(await AutomationService.InstallAutomationComponent(id, repair));
    } catch (error) {
      const msg = t(String(error).includes("UPDATE_BUSY") ? "components.busy" : "components.failed");
      setComponentErrors((prev) => ({...prev, [id]: msg}));
    } finally {
      setBusyComponents((prev) => {
        const next = {...prev};
        delete next[id];
        return next;
      });
    }
  }

  function clonePolicy(): BrowserPolicy | undefined {
    const access = snapshot()?.browserAccess;
    return access ? structuredClone(access.policy) : undefined;
  }

  async function savePolicy(policy: BrowserPolicy, onErrorTarget: "status" | "site" = "status"): Promise<boolean> {
    setPolicyBusy(true);
    if (onErrorTarget === "site") setSiteError("");
    else setPolicyStatus("");
    try {
      accept(await AutomationService.SetBrowserPolicy(snapshot()?.browserAccess?.policyRevision ?? 0, policy));
      if (onErrorTarget === "status") setPolicyStatus(t("automation.access.saved"));
      return true;
    } catch (error) {
      const changed = String(error).includes("BROWSER_POLICY_CHANGED");
      const msg = t(
        changed
          ? "automation.access.policyChanged"
          : onErrorTarget === "site"
            ? String(error).includes("BROWSER_SITE_DUPLICATE")
              ? "automation.access.duplicateSite"
              : "automation.access.invalidSite"
            : "error.saveSettings",
      );
      if (onErrorTarget === "site") setSiteError(msg);
      else setPolicyStatus(msg);
      if (changed) {
        try {
          accept(await AutomationService.GetAutomation());
        } catch {
          // Keep current snapshot.
        }
      }
      return false;
    } finally {
      setPolicyBusy(false);
    }
  }

  function confirmDisable(): Promise<boolean> {
    if (!disableDialogRef) return Promise.resolve(true);
    if (!disableDialogRef.open) disableDialogRef.showModal();
    disableCancelRef?.focus();
    return new Promise<boolean>((resolve) => {
      disableResolver = resolve;
    });
  }

  function settleDisable(allowed: boolean) {
    if (disableDialogRef?.open) disableDialogRef.close();
    disableResolver?.(allowed);
    disableResolver = undefined;
  }

  const activeConsent = () => {
    const now = nowTick();
    const access = snapshot()?.browserAccess;
    if (!access || access.nativePrompts) return undefined;
    const req = access.requests?.[0];
    if (!req || Date.parse(req.expires) <= now) return undefined;
    return req;
  };

  async function answerConsent(choice: string) {
    const req = activeConsent();
    if (!req || policyBusy()) return;
    setPolicyBusy(true);
    setConsentError("");
    try {
      accept(await AutomationService.AnswerBrowserConsent(req.id, choice));
    } catch (failure) {
      setConsentError(
        t(
          String(failure).includes("REVOKED") || String(failure).includes("CONSENT_INVALID")
            ? "automation.access.expired"
            : "error.saveSettings",
        ),
      );
      try {
        accept(await AutomationService.GetAutomation());
      } catch {
        // Keep current snapshot.
      }
    } finally {
      setPolicyBusy(false);
    }
  }

  function syncConsentDialog() {
    const req = activeConsent();
    if (consentTimer) clearTimeout(consentTimer);
    if (!req) {
      if (consentDialogRef?.open) consentDialogRef.close();
      shownConsentId = "";
      return;
    }
    if (shownConsentId !== req.id) {
      shownConsentId = req.id;
      setConsentError("");
    }
    if (consentDialogRef && !consentDialogRef.open && document.visibilityState === "visible" && document.hasFocus()) {
      consentDialogRef.showModal();
      consentAllowRef?.focus();
    }
    consentTimer = setTimeout(() => setNowTick(Date.now()), Math.max(50, Date.parse(req.expires) - Date.now() + 5));
  }

  async function stopBrowserUse(session: string, lifetime: string) {
    try {
      accept(await AutomationService.StopBrowserUse(session, lifetime));
      setPolicyStatus(t("automation.access.stopped"));
    } catch {
      setPolicyStatus(t("error.saveSettings"));
    }
  }

  // Register refresh + subscribe to Wails automation events & window focus/visibility
  createEffect(
    () => undefined,
    () => {
      props.onRegisterRefresh?.(refresh);
      syncStatusSlot();
      const off = Events.On("automation", (event) => {
        if (event?.data && typeof event.data === "object") {
          accept(event.data as Snapshot);
        }
      });
      const offEmbeddedInstall = Events.On("embedded-browser-install", (event) => {
        if (event?.data && typeof event.data === "object" && typeof (event.data as InstallProgress).phase === "string") {
          setEmbeddedInstall(event.data as InstallProgress);
        }
      });
      void EmbeddedBrowserService.GetComponentInstallState()
        .then((state) => {
          if (state && typeof state.phase === "string") {
            setEmbeddedInstall(state);
          }
        })
        .catch(() => {
          // Ignore when embedded browser install state is unavailable.
        });
      const offSettings = Events.On("settings", (event) => {
        const raw = (event?.data as {linkOpenTarget?: unknown} | undefined)?.linkOpenTarget;
        if (raw === "embedded" || raw === "external") {
          setLinkOpenTarget(raw);
        }
      });
      const onFocusOrVis = () => {
        syncStatusSlot();
        syncConsentDialog();
      };
      window.addEventListener("focus", onFocusOrVis);
      document.addEventListener("visibilitychange", onFocusOrVis);
      return () => {
        off();
        offEmbeddedInstall();
        offSettings();
        window.removeEventListener("focus", onFocusOrVis);
        document.removeEventListener("visibilitychange", onFocusOrVis);
        if (pendingTimer) clearTimeout(pendingTimer);
        if (consentTimer) clearTimeout(consentTimer);
      };
    },
  );

  // Manage pending binding expiry timer
  createEffect(
    () => snapshot()?.profiles?.pending,
    (pendingList) => {
      if (pendingTimer) clearTimeout(pendingTimer);
      const active = (pendingList ?? []).filter((p) => Date.parse(p.expires) > Date.now());
      if (active.length > 0) {
        const nextDelay = Math.max(50, Math.min(...active.map((p) => Date.parse(p.expires))) - Date.now() + 25);
        pendingTimer = setTimeout(() => void refresh(), nextDelay);
      }
    },
  );

  // Sync consent dialog whenever snapshot or tick updates
  createEffect(
    () => [snapshot(), nowTick()] as const,
    () => {
      syncConsentDialog();
      const selected = selectedBinding();
      if (editingName() && editingName()?.id !== selected?.id) {
        setEditingName(undefined);
      }
      if (usesDialogRef?.open && !(snapshot()?.browserAccess?.sessions?.length)) {
        usesDialogRef.close();
      }
    },
  );

  const browserComponents = () => (snapshot()?.components ?? []).filter((c) => c.capability === "browser");
  const profilesVisible = () =>
    Boolean(snapshot()?.availableProfile && snapshot()?.browser.enabled && snapshot()?.defaultBrowserEnabled);
  const bindings = () => snapshot()?.profiles?.bindings ?? [];
  const selectedBinding = () => bindings().find((row) => row.id === snapshot()?.profiles?.selected);
  const stage = () => browserSetupStage(snapshot()?.profiles);
  const activePending = () => (snapshot()?.profiles?.pending ?? []).filter((p) => Date.parse(p.expires) > nowTick());
  const extensionInstalled = () =>
    Boolean(snapshot()?.components?.find((c) => c.id === "browser-extension")?.installedVersion);

  const discoveryKey = () => {
    const discovery = snapshot()?.profiles?.discovery;
    const known = bindings().some((row) => row.status === "connected");
    if (discovery && !discovery.chrome && !discovery.edge && !known) return "notFound";
    if (discovery?.default === "other") return "unsupportedDefault";
    return "";
  };

  const statusText = () => {
    if (statusError()) return statusError();
    const current = snapshot();
    if (!current) return t("view.loading");
    if (!current.availableProfile) return "";
    if (!current.canChange) return t("automation.afterStart");
    if (!profilesVisible()) return "";
    const failures = (current.profiles?.registration ?? []).filter((r) => r.failure);
    if (failures.length > 0) {
      return failures.map((r) => `${browserName(r.browser)}: ${t(`automation.browser.setup.${r.failure}`)}`).join(" · ");
    }
    if (setupError()) return setupError();
    if (stage() === "update") return t("automation.browser.reloadRequired");
    if (current.profiles?.opening) return t("automation.browser.opening");
    if (current.canChange && current.browser.enabled) {
      const sel = selectedBinding();
      if (current.browserAccess) {
        return sel?.status === "connected" && current.browser.dependency === "prepared"
          ? t(current.gatewayConnected ? "automation.access.ready" : "automation.access.reconnecting")
          : "";
      }
      return t(sel?.status === "connected" ? "automation.browser.connectedNoExecution" : "automation.browser.noExecution");
    }
    return "";
  };

  const componentsStatusText = () => {
    if (checkError()) return checkError();
    const rows = browserComponents();
    if (rows.some((c) => c.checkFailure)) return t("components.checkFailed");
    if (rows.some((c) => c.checkedAt)) return t("components.checked");
    return "";
  };

  function componentVersionText(component: Component): string {
    return component.installedVersion
      ? t(component.id === "browser-extension" ? "components.extensionVersions" : "components.versions", {
          installed: componentIdentity(component.installedVersion, component.source),
          supported: componentIdentity(component.supportedVersion, component.expectedSource),
        })
      : t("components.compatible", {
          version: componentIdentity(component.supportedVersion, component.expectedSource),
        });
  }

  function componentStateText(component: Component): string {
    const isBusy = Boolean(busyComponents()[component.id]);
    let text =
      componentErrors()[component.id] ||
      (component.failure
        ? component.id === "browser-extension"
          ? t(`automation.browser.setup.${component.failure}`)
          : t("automation.failed", {reason: t(`automation.failure.${component.failure}`)})
        : t(`components.state.${isBusy ? "preparing" : component.state}`));
    if (component.step) text += ` · ${t(`automation.step.${component.step}`)}`;
    if (component.totalBytes > 0) {
      const pct = Math.min(100, Math.round((component.receivedBytes / component.totalBytes) * 100));
      text += ` · ${pct}% (${component.receivedBytes.toLocaleString()} / ${component.totalBytes.toLocaleString()} B)`;
    }
    if (component.loadedVersion) {
      text += ` · ${t("components.loaded", {version: componentIdentity(component.loadedVersion, component.loadedSource)})}`;
    }
    if (component.unsupportedRelease) {
      text += ` · ${t("components.appUpdate", {version: component.latestVersion || ""})}`;
    }
    return text;
  }

  const accessPolicy = () => snapshot()?.browserAccess?.policy;
  const policyVisible = () =>
    Boolean(
      snapshot()?.browserAccess &&
        snapshot()?.browser.enabled &&
        snapshot()?.defaultBrowserEnabled &&
        snapshot()?.availableProfile,
    );
  const activeSessions = () => snapshot()?.browserAccess?.sessions ?? [];
  const activityItems = () => [...(snapshot()?.browserAccess?.activity ?? [])].reverse();

  const embeddedCapability = () => capabilities()?.embeddedBrowser;
  const embeddedAvailable = () => embeddedCapability()?.available === true;
  const embeddedInstallable = () =>
    embeddedCapability()?.available === false && embeddedCapability()?.reason === "CEF_INSTALL_MISSING";
  const effectiveLinkOpenTarget = () => (embeddedAvailable() ? linkOpenTarget() : "external");
  const linkOpenDetail = () => {
    if (linkTargetError()) return linkTargetError();
    if (embeddedAvailable()) return t("browser.linkOpen.detail");
    if (embeddedInstallable()) return t("browser.linkOpen.hintInstall");
    return t("browser.linkOpen.hintUnavailable");
  };
  const isEmbeddedInstalling = () => {
    const phase = embeddedInstall().phase;
    return phase === "downloading" || phase === "verifying" || phase === "extracting";
  };
  const embeddedProgressValue = () => {
    const state = embeddedInstall();
    if (state.phase !== "downloading") return undefined;
    if (state.percent > 0) return Math.min(100, Math.round(state.percent));
    if (state.total > 0) return Math.min(100, Math.round((state.downloaded / state.total) * 100));
    return undefined;
  };
  const embeddedStatusText = () => {
    const state = embeddedInstall();
    switch (state.phase) {
      case "downloading": {
        const pct = embeddedProgressValue();
        let text = t("browser.install.phase.downloading");
        if (pct !== undefined) text += ` ${pct}%`;
        if (state.total > 0) {
          text += ` (${formatRuntimeBytes(Math.max(0, state.downloaded))} / ${formatRuntimeBytes(state.total)})`;
        }
        return text;
      }
      case "extracting":
        return t("browser.install.phase.extracting");
      case "verifying":
        return t("browser.install.phase.verifying");
      case "ready":
        return t("browser.install.phase.ready");
      case "error":
        return t("browser.install.error");
      default:
        return "";
    }
  };

  async function installEmbeddedBrowser() {
    if (embeddedInstallBusy() || isEmbeddedInstalling()) return;
    setEmbeddedInstallBusy(true);
    setEmbeddedInstall({phase: "downloading", downloaded: 0, total: 0, percent: 0});
    try {
      const result = await EmbeddedBrowserService.InstallComponent();
      if (result && typeof result.phase === "string") {
        setEmbeddedInstall(result);
      }
    } catch {
      setEmbeddedInstall({phase: "error", downloaded: 0, total: 0, percent: 0});
    } finally {
      setEmbeddedInstallBusy(false);
    }
  }

  return (
    <>
      <Show when={embeddedInstallable()} fallback={<CapabilityNotice capability="embeddedBrowser" />}>
        <SettingsGroup>
          <div id="embedded-browser-install-row" class="row" data-embedded-browser-install="">
            <div class="row-main">
              <strong id="embedded-browser-install-title">{t("browser.install.title")}</strong>
              <span id="embedded-browser-install-detail" class="setting-detail">
                {t("browser.install.description")}
              </span>
              <Show when={embeddedStatusText()}>
                <span id="embedded-browser-install-status" class="setting-detail" role="status" aria-live="polite">
                  {embeddedStatusText()}
                </span>
              </Show>
              <Show when={isEmbeddedInstalling()}>
                <progress
                  id="embedded-browser-install-progress"
                  max="100"
                  value={embeddedProgressValue()}
                  aria-label={t("browser.install.progressLabel")}
                />
              </Show>
            </div>
            <div class="row-trail">
              <Button
                id="embedded-browser-install-action"
                variant="primary"
                disabled={embeddedInstallBusy() || isEmbeddedInstalling()}
                onClick={() => void installEmbeddedBrowser()}
              >
                {embeddedInstall().phase === "error"
                  ? t("browser.install.retry")
                  : t("browser.install.settingsAction")}
              </Button>
            </div>
          </div>
        </SettingsGroup>
      </Show>
      <CapabilityNotice capability="externalBrowser" />

      <SettingsGroup>
        <div id="browser-link-open-target-row">
          <SettingRow
            title={t("browser.linkOpen.title")}
            detail={
              <span id="browser-link-open-target-detail" class="setting-detail">
                {linkOpenDetail()}
              </span>
            }
            trail={
              <select
                id="browser-link-open-target"
                aria-label={t("browser.linkOpen.title")}
                value={effectiveLinkOpenTarget()}
                disabled={!embeddedAvailable() || linkTargetBusy()}
                onChange={(e) => {
                  const next = e.currentTarget.value === "embedded" ? "embedded" : "external";
                  void saveLinkOpenTarget(next);
                }}
              >
                <option value="external">{t("browser.linkOpen.external")}</option>
                <option value="embedded">{t("browser.linkOpen.embedded")}</option>
              </select>
            }
          />
        </div>
      </SettingsGroup>

      <SettingsGroup>
        <Show when={snapshot() && !snapshot()!.availableProfile}>
          <div data-automation-profile="browser" class="row">
            <span>{t("automation.profileOnly")}</span>
          </div>
        </Show>

        <Show when={!snapshot() || snapshot()!.availableProfile}>
          <SettingRow
            title={t("automation.browser.title")}
            detail={
              <span id="automation-browser-enabled-detail" class="setting-detail">
                {t("automation.browser.detail")}
              </span>
            }
            trail={
              <SwitchControl
                id="automation-browser-enabled"
                checked={snapshot()?.browser.enabled ?? false}
                disabled={!snapshot()?.canChange || busy()}
                ariaLabel={t("automation.browser.title")}
                onChange={async (enabled) => {
                  if (!enabled && (snapshot()?.browserAccess?.sessions?.length ?? 0) > 0) {
                    const allowed = await confirmDisable();
                    if (!allowed) return;
                  }
                  void runUpdate(() => AutomationService.SetAutomationEnabled("browser", enabled));
                }}
              />
            }
          />
        </Show>

        <Show when={snapshot()?.availableProfile && snapshot()?.browser.enabled}>
          <div id="automation-default-browser-row">
            <SettingRow
              title={t("automation.browser.useDefault")}
              trail={
                <SwitchControl
                  id="automation-default-browser-enabled"
                  checked={snapshot()?.defaultBrowserEnabled ?? true}
                  disabled={!snapshot()?.canChange || !snapshot()?.browser.enabled || busy()}
                  ariaLabel={t("automation.browser.useDefault")}
                  onChange={(enabled) =>
                    void runUpdate(() => AutomationService.SetDefaultBrowserEnabled(enabled))
                  }
                />
              }
            />
          </div>
        </Show>

        <Show when={profilesVisible() && stage() !== "connected"}>
          <div id="automation-browser-setup-row" class="row" role="status" aria-live="polite">
            <div class="row-main">
              <strong id="automation-browser-setup-title">
                {t(`automation.browser.guide.${stage()}.title`)}
              </strong>
              <span id="automation-browser-setup-detail" class="setting-detail">
                {t(`automation.browser.guide.${stage()}.detail`)}
              </span>
              <Show when={stage() === "install"}>
                <ol id="automation-browser-setup-steps" class="setting-detail">
                  <li>{t("automation.browser.guide.step1")}</li>
                  <li>
                    <span>{t("automation.browser.guide.step2")}</span>{" "}
                    <code>chrome://extensions</code> / <code>edge://extensions</code>
                  </li>
                  <li>{t("automation.browser.guide.step3")}</li>
                </ol>
              </Show>
            </div>
          </div>
        </Show>

        <Show when={profilesVisible()}>
          <div id="automation-browser-extension-row" class="row">
            <div class="row-main">
              <strong>{t("automation.browser.extension")}</strong>
              <span id="automation-browser-extension-detail" class="setting-detail">
                {t(stage() === "install" ? "automation.browser.guide.extensionInstall" : "automation.browser.guide.extensionOther")}
              </span>
            </div>
            <div class="row-trail">
              <Button
                id="automation-browser-extension-folder"
                disabled={!snapshot()?.canChange || busy() || !extensionInstalled()}
                onClick={() => void runSetup(() => AutomationService.OpenBrowserExtensionFolder())}
              >
                {t("automation.browser.extensionFolder")}
              </Button>
              <Button
                id="automation-browser-check"
                disabled={!snapshot()?.canChange || busy()}
                onClick={() => void runSetup(() => AutomationService.PrepareBrowserConnection())}
              >
                {t("automation.browser.check")}
              </Button>
            </div>
          </div>

          <div id="automation-browser-candidates">
            <For each={activePending()}>
              {(p) => (
                <div class="row">
                  <div class="row-main">
                    <strong>
                      {browserName(p.browser)} · {p.name}
                    </strong>
                    <span class="setting-detail">
                      {t("automation.browser.confirmBinding")} · {p.id.slice(0, 8).toUpperCase()}
                    </span>
                  </div>
                  <div class="row-trail">
                    <Button
                      disabled={!snapshot()?.canChange || busy()}
                      onClick={() => void runSetup(() => AutomationService.ConfirmBrowserBinding(p.id))}
                    >
                      {t("automation.browser.bind")}
                    </Button>
                    <Button
                      disabled={!snapshot()?.canChange || busy()}
                      onClick={() => void runSetup(() => AutomationService.CancelBrowserBinding(p.id))}
                    >
                      {t("automation.browser.cancel")}
                    </Button>
                  </div>
                </div>
              )}
            </For>
          </div>

          <Show when={bindings().length > 0}>
            <div id="automation-browser-profile-row" class="row">
              <div class="row-main">
                <strong>{t("automation.browser.profile")}</strong>
              </div>
              <div class="row-trail">
                <select
                  id="automation-browser-profile"
                  aria-label={t("automation.browser.profile")}
                  value={snapshot()?.profiles?.selected ?? ""}
                  disabled={!snapshot()?.canChange || busy() || bindings().length === 0}
                  onChange={(e) => {
                    const id = e.currentTarget.value;
                    void runSetup(() => AutomationService.SelectBrowserBinding(id));
                  }}
                >
                  <option value="">{t("automation.browser.chooseProfile")}</option>
                  <For each={bindings()}>
                    {(row) => {
                      const repeated = () =>
                        bindings().filter((other) => other.browser === row.browser && other.name === row.name).length > 1;
                      return (
                        <option value={row.id}>
                          {`${browserName(row.browser)} · ${row.name}${repeated() ? ` (${row.id.slice(0, 8).toUpperCase()})` : ""} — ${t(`automation.browser.connection.${row.status}`)}`}
                        </option>
                      );
                    }}
                  </For>
                </select>
                <Button
                  id="automation-browser-rename"
                  disabled={!snapshot()?.canChange || busy() || !selectedBinding()}
                  onClick={() => {
                    const sel = selectedBinding();
                    if (sel) {
                      setEditingName({id: sel.id, value: sel.name});
                      queueMicrotask(() => nameInputRef?.focus());
                    }
                  }}
                >
                  {t("automation.browser.rename")}
                </Button>
                <Button
                  id="automation-browser-forget"
                  disabled={!snapshot()?.canChange || busy() || !selectedBinding()}
                  onClick={() => {
                    const id = snapshot()?.profiles?.selected;
                    if (id && window.confirm(t("automation.browser.forgetConfirm"))) {
                      void runSetup(() => AutomationService.ForgetBrowserBinding(id));
                    }
                  }}
                >
                  {t("automation.browser.forget")}
                </Button>
              </div>
            </div>
          </Show>

          <Show when={editingName()}>
            {(edit) => (
              <div id="automation-browser-name-row" class="row">
                <div class="row-main">
                  <label for="automation-browser-name">{t("automation.browser.rename")}</label>
                  <input
                    ref={nameInputRef}
                    id="automation-browser-name"
                    maxlength={120}
                    value={edit().value}
                    disabled={busy() || !snapshot()?.canChange}
                    onInput={(e) => setEditingName({id: edit().id, value: e.currentTarget.value})}
                  />
                </div>
                <div class="row-trail">
                  <Button
                    id="automation-browser-name-save"
                    disabled={busy() || !snapshot()?.canChange}
                    onClick={() => {
                      const currentEdit = editingName();
                      if (!currentEdit) return;
                      void runSetup(async () => {
                        const state = await AutomationService.RenameBrowserBinding(
                          currentEdit.id,
                          currentEdit.value.trim(),
                        );
                        setEditingName(undefined);
                        return state;
                      });
                    }}
                  >
                    {t("automation.browser.save")}
                  </Button>
                  <Button
                    id="automation-browser-name-cancel"
                    disabled={busy() || !snapshot()?.canChange}
                    onClick={() => setEditingName(undefined)}
                  >
                    {t("automation.browser.cancel")}
                  </Button>
                </div>
              </div>
            )}
          </Show>

          <Show when={selectedBinding()}>
            {(sel) => (
              <div id="automation-browser-launch-row" class="row">
                <div class="row-main">
                  <strong>{t("automation.browser.launchDirectory")}</strong>
                  <span id="automation-browser-launch-path" class="setting-detail component-location">
                    {sel().launchDirectory || t("automation.browser.launchUnset")}
                  </span>
                </div>
                <div class="row-trail">
                  <Button
                    id="automation-browser-launch-set"
                    disabled={
                      !snapshot()?.canChange ||
                      busy() ||
                      Boolean(snapshot()?.profiles?.opening) ||
                      sel().status !== "connected"
                    }
                    onClick={() => void runSetup(() => AutomationService.ConfigureBrowserLaunch(sel().id))}
                  >
                    {t("automation.browser.launchSet")}
                  </Button>
                  <Button
                    id="automation-browser-launch-clear"
                    disabled={
                      !snapshot()?.canChange ||
                      busy() ||
                      Boolean(snapshot()?.profiles?.opening) ||
                      !sel().launchDirectory
                    }
                    onClick={() => void runSetup(() => AutomationService.ClearBrowserLaunch(sel().id))}
                  >
                    {t("automation.browser.launchClear")}
                  </Button>
                  <Button
                    id="automation-browser-launch-open"
                    disabled={
                      !snapshot()?.canChange ||
                      busy() ||
                      Boolean(snapshot()?.profiles?.opening) ||
                      !sel().launchDirectory ||
                      sel().status !== "offline"
                    }
                    onClick={() => void runSetup(() => AutomationService.OpenBrowserProfile(sel().id))}
                  >
                    {t("automation.browser.launchOpen")}
                  </Button>
                </div>
              </div>
            )}
          </Show>

          <Show when={discoveryKey()}>
            <p id="automation-browser-discovery" class="note">
              {t(`automation.browser.${discoveryKey()}`)}
            </p>
          </Show>
        </Show>
      </SettingsGroup>

      <SettingsGroup class="component-list">
        <div class="row">
          <div class="row-main">
            <strong>{t("automation.components")}</strong>
          </div>
          <div class="row-trail">
            <Button
              id="automation-browser-check-components"
              disabled={checking() || !snapshot()}
              onClick={() => void checkComponents(true)}
            >
              {t(checking() ? "components.checking" : "components.check")}
            </Button>
          </div>
        </div>

        <div id="automation-browser-components">
          <For each={browserComponents()}>
            {(component) => {
              const action = () =>
                component.state === "missing" ? "install" : component.state === "update" ? "update" : "repair";
              const isBusy = () => Boolean(busyComponents()[component.id]);
              return (
                <div class="row component-row" data-component={component.id}>
                  <div class="row-main">
                    <strong>
                      {component.id === "browser-extension" ? t("automation.browser.extension") : component.name}
                    </strong>
                    <span class="setting-detail">{componentVersionText(component)}</span>
                    <span class="setting-detail" role="status">
                      {componentStateText(component)}
                    </span>
                    <details>
                      <summary class="setting-detail">{t("components.details")}</summary>
                      <p class="setting-detail component-location">{component.location}</p>
                      <Show when={component.source}>
                        <p class="setting-detail component-location">{component.source}</p>
                      </Show>
                      <Show when={component.loadedSource}>
                        <p class="setting-detail component-location">{component.loadedSource}</p>
                      </Show>
                      <Show when={component.adapter}>
                        <p class="setting-detail">
                          {t("components.compatibleAdapter", {adapter: component.adapter!})}
                        </p>
                      </Show>
                      <Show when={component.managedWithApp}>
                        <p class="setting-detail">{t("components.withApp")}</p>
                      </Show>
                    </details>
                  </div>
                  <div class="row-trail">
                    <Button
                      disabled={!snapshot()?.canChange || isBusy() || component.state === "preparing"}
                      onClick={() => void installComponent(component, action() === "repair")}
                    >
                      {t(`components.${action()}`)}
                    </Button>
                    <Show when={component.failure === "toolchain"}>
                      <Button onClick={() => void ShellService.OpenSettings("runtimes")}>
                        {t("automation.browser.openRuntimes")}
                      </Button>
                    </Show>
                  </div>
                </div>
              );
            }}
          </For>
        </div>
      </SettingsGroup>

      <p id="automation-browser-components-status" class="note" role="status">
        {componentsStatusText()}
      </p>
      <p id="automation-browser-status" class="note" role="status" aria-live="polite">
        {statusText()}
      </p>

      <Show when={policyVisible() && accessPolicy()}>
        {(policy) => {
          const disabled = () => policyBusy() || !snapshot()?.canChange;
          const sites = () => policy().sites ?? [];
          return (
            <div id="automation-browser-policy">
              <SettingsSection title={t("automation.access.browser")}>
                <SettingsGroup>
                  <SettingRow
                    title={
                      <label for="automation-browser-ask-access">{t("automation.access.ask")}</label>
                    }
                    trail={
                      <SwitchControl
                        id="automation-browser-ask-access"
                        checked={policy().askEachConversation}
                        disabled={disabled()}
                        ariaLabel={t("automation.access.ask")}
                        onChange={(checked) => {
                          const next = clonePolicy();
                          if (!next) return;
                          next.askEachConversation = checked;
                          void savePolicy(next);
                        }}
                      />
                    }
                  />
                </SettingsGroup>
              </SettingsSection>

              <SettingsSection title={t("automation.access.sites")}>
                <SettingsGroup>
                  <div class="row">
                    <div class="row-main">
                      <label for="automation-browser-new-sites">{t("automation.access.newSitesLabel")}</label>
                    </div>
                    <div class="row-trail">
                      <select
                        id="automation-browser-new-sites"
                        value={policy().newSites}
                        disabled={disabled()}
                        onChange={(e) => {
                          const next = clonePolicy();
                          if (!next) return;
                          next.newSites = e.currentTarget.value;
                          void savePolicy(next);
                        }}
                      >
                        <option value="allow">{t("automation.access.newSites.allow")}</option>
                        <option value="ask">{t("automation.access.newSites.ask")}</option>
                      </select>
                    </div>
                  </div>

                  <Show
                    when={sites().length > 0}
                    fallback={<p class="note">{t("automation.access.noRules")}</p>}
                  >
                    <For each={sites()}>
                      {(site) => (
                        <div class="row">
                          <span class="row-main mono">{site.host}</span>
                          <div class="row-trail">
                            <select
                              value={site.rule}
                              disabled={disabled()}
                              aria-label={site.host}
                              onChange={(e) => {
                                const next = clonePolicy();
                                if (!next) return;
                                next.sites = (next.sites ?? []).map((v) =>
                                  v.host === site.host ? {...v, rule: e.currentTarget.value} : v,
                                );
                                void savePolicy(next);
                              }}
                            >
                              <option value="allow">{t("automation.access.rule.allow")}</option>
                              <option value="block">{t("automation.access.rule.block")}</option>
                            </select>
                            <Button
                              disabled={disabled()}
                              onClick={() => {
                                const next = clonePolicy();
                                if (!next) return;
                                next.sites = (next.sites ?? []).filter((v) => v.host !== site.host);
                                void savePolicy(next);
                              }}
                            >
                              {t("automation.access.remove")}
                            </Button>
                          </div>
                        </div>
                      )}
                    </For>
                  </Show>

                  <div class="row">
                    <Button
                      variant="quiet"
                      disabled={disabled()}
                      onClick={() => {
                        setSiteError("");
                        setSiteInput("");
                        setSiteMode(policy().newSites === "allow" ? "block" : "allow");
                        siteDialogRef?.showModal();
                        siteInputRef?.focus();
                      }}
                    >
                      {t("automation.access.addSite")}
                    </Button>
                  </div>
                </SettingsGroup>
              </SettingsSection>

              <SettingsSection title={t("automation.access.actions")}>
                <SettingsGroup>
                  <For each={riskCategories}>
                    {(category) => {
                      const options = category === "payment" ? ["ask", "block"] : ["ask", "allow", "block"];
                      const controlId = `automation-browser-risk-${category}`;
                      return (
                        <div class="row">
                          <div class="row-main">
                            <label for={controlId}>{t(`automation.access.category.${category}`)}</label>
                          </div>
                          <div class="row-trail">
                            <select
                              id={controlId}
                              value={policy().confirm?.[category] ?? "ask"}
                              disabled={disabled()}
                              onChange={(e) => {
                                const next = clonePolicy();
                                if (!next) return;
                                next.confirm = {...(next.confirm ?? {}), [category]: e.currentTarget.value};
                                void savePolicy(next);
                              }}
                            >
                              <For each={options}>
                                {(opt) => <option value={opt}>{t(`automation.access.action.${opt}`)}</option>}
                              </For>
                            </select>
                          </div>
                        </div>
                      );
                    }}
                  </For>

                  <div class="row">
                    <div class="row-main">
                      <strong>{t("automation.access.secret")}</strong>
                      <span class="setting-detail">{t("automation.access.secretDetail")}</span>
                    </div>
                  </div>
                </SettingsGroup>
              </SettingsSection>

              <SettingsSection title={t("automation.access.access")}>
                <SettingsGroup>
                  <div class="row">
                    <div class="row-main">
                      <label for="automation-browser-grant-lasts">{t("automation.access.lastsLabel")}</label>
                      <span class="setting-detail">
                        {t(
                          policy().grantLasts === "turn"
                            ? "automation.access.turnDetail"
                            : "automation.access.idleDetail",
                        )}
                      </span>
                    </div>
                    <div class="row-trail">
                      <select
                        id="automation-browser-grant-lasts"
                        value={policy().grantLasts}
                        disabled={disabled()}
                        onChange={(e) => {
                          const next = clonePolicy();
                          if (!next) return;
                          next.grantLasts = e.currentTarget.value;
                          void savePolicy(next);
                        }}
                      >
                        <option value="conversation">{t("automation.access.lasts.conversation")}</option>
                        <option value="turn">{t("automation.access.lasts.turn")}</option>
                      </select>
                    </div>
                  </div>

                  <div class="row">
                    <div class="row-main">
                      <label>{t("automation.access.activity")}</label>
                    </div>
                    <div class="row-trail">
                      <Button onClick={() => historyDialogRef?.showModal()}>
                        {t("automation.access.view")}
                      </Button>
                    </div>
                  </div>
                </SettingsGroup>
              </SettingsSection>

              <p class="note" role="status">
                {policyStatus()}
              </p>
            </div>
          );
        }}
      </Show>

      {/* Active browser-use badge portaled into [data-shell-status-slot] when present */}
      <Show when={statusSlot() && activeSessions().length > 0}>
        <Portal mount={statusSlot()!}>
          <button
            id="automation-browser-active"
            type="button"
            class="shell-menu-button"
            onClick={() => usesDialogRef?.showModal()}
          >
            {t("automation.access.using")}
          </button>
        </Portal>
      </Show>

      {/* Modals portaled to document.body so they work even when Browser settings panel is hidden */}
      <Portal>
        <dialog
          ref={consentDialogRef}
          id="automation-browser-consent"
          aria-labelledby="automation-browser-consent-title"
          onCancel={(e) => {
            e.preventDefault();
            void answerConsent("deny");
          }}
        >
          <Show when={activeConsent()}>
            {(req) => {
              const connecting = () => req().phase === "connecting";
              return (
                <>
                  <h2 id="automation-browser-consent-title">
                    {t(
                      connecting()
                        ? "automation.access.connecting"
                        : req().kind === "site"
                          ? "automation.access.siteTitle"
                          : "automation.access.browserTitle",
                    )}
                  </h2>
                  <p>
                    {t(req().kind === "site" ? "automation.access.siteBody" : "automation.access.browserBody", {
                      title: req().title || t("automation.access.conversation"),
                    })}
                  </p>
                  <p class="mono">
                    {req().kind === "site" ? req().site : `${browserName(req().browser)} · ${req().profile}`}
                  </p>
                  <p class="note browser-access-warning">
                    <Icon name="triangle-alert" />
                    <span>
                      {t(req().kind === "site" ? "automation.access.siteWarning" : "automation.access.warning")}
                    </span>
                  </p>
                  <p class="result" role="status">
                    {consentError()}
                  </p>
                  <div class="actions">
                    <Show when={!connecting()}>
                      <Button
                        variant="quiet"
                        disabled={policyBusy()}
                        onClick={async () => {
                          await answerConsent("deny");
                          await ShellService.OpenSettings("browser");
                        }}
                      >
                        {t("automation.access.settings")}
                      </Button>
                    </Show>
                    <Button disabled={policyBusy()} onClick={() => void answerConsent("deny")}>
                      {t(connecting() ? "automation.browser.cancel" : "automation.access.deny")}
                    </Button>
                    <Show when={!connecting() && req().allowAlways}>
                      <Button disabled={policyBusy()} onClick={() => void answerConsent("always")}>
                        {t("automation.access.always")}
                      </Button>
                    </Show>
                    <Show when={!connecting()}>
                      <Button
                        ref={consentAllowRef}
                        variant="primary"
                        disabled={policyBusy()}
                        onClick={() => void answerConsent("allow")}
                      >
                        {t("automation.access.allow")}
                      </Button>
                    </Show>
                  </div>
                </>
              );
            }}
          </Show>
        </dialog>

        <dialog ref={siteDialogRef} id="automation-browser-site-rule">
          <h2>{t("automation.access.addSite")}</h2>
          <div class="row">
            <div class="row-main">
              <label for="automation-browser-site-rule-host">{t("automation.access.site")}</label>
            </div>
            <div class="row-trail">
              <input
                ref={siteInputRef}
                id="automation-browser-site-rule-host"
                type="text"
                autocomplete="off"
                placeholder="example.com"
                value={siteInput()}
                onInput={(e) => setSiteInput(e.currentTarget.value)}
              />
            </div>
          </div>
          <div class="row">
            <div class="row-main">
              <label for="automation-browser-site-rule-mode">{t("automation.access.ruleLabel")}</label>
            </div>
            <div class="row-trail">
              <select
                id="automation-browser-site-rule-mode"
                value={siteMode()}
                onChange={(e) => setSiteMode(e.currentTarget.value)}
              >
                <option value="allow">{t("automation.access.rule.allow")}</option>
                <option value="block">{t("automation.access.rule.block")}</option>
              </select>
            </div>
          </div>
          <p class="result" role="status">
            {siteError()}
          </p>
          <div class="actions">
            <Button onClick={() => siteDialogRef?.close()}>{t("automation.browser.cancel")}</Button>
            <Button
              disabled={policyBusy() || !snapshot()?.canChange}
              onClick={async () => {
                if (policyBusy()) return;
                const host = siteInput().trim();
                if (!host) {
                  setSiteError(t("automation.access.invalidSite"));
                  return;
                }
                const next = clonePolicy();
                if (!next) return;
                next.sites = [...(next.sites ?? []), {host, rule: siteMode()}];
                if (await savePolicy(next, "site")) siteDialogRef?.close();
              }}
            >
              {t("automation.access.add")}
            </Button>
          </div>
        </dialog>

        <dialog ref={historyDialogRef} id="automation-browser-history">
          <h2>{t("automation.access.activity")}</h2>
          <div>
            <Show
              when={activityItems().length > 0}
              fallback={<p class="note">{t("automation.access.noActivity")}</p>}
            >
              <For each={activityItems()}>
                {(item) => (
                  <div class="row">
                    <div class="row-main">
                      {`${new Date(item.at).toLocaleString()} · ${item.title || t("automation.access.conversation")} · ${item.site} · ${t(`automation.access.event.${item.event}`)}`}
                    </div>
                  </div>
                )}
              </For>
            </Show>
          </div>
          <Button onClick={() => historyDialogRef?.close()}>{t("automation.access.close")}</Button>
        </dialog>

        <dialog
          ref={disableDialogRef}
          id="automation-browser-disable"
          onCancel={(e) => {
            e.preventDefault();
            settleDisable(false);
          }}
        >
          <h2>{t("automation.access.turnOffTitle")}</h2>
          <p>{t("automation.access.turnOffBody")}</p>
          <div class="actions">
            <Button ref={disableCancelRef} onClick={() => settleDisable(false)}>
              {t("automation.browser.cancel")}
            </Button>
            <Button variant="danger" onClick={() => settleDisable(true)}>
              {t("automation.access.turnOff")}
            </Button>
          </div>
        </dialog>

        <dialog ref={usesDialogRef} id="automation-browser-uses">
          <h2>{t("automation.access.using")}</h2>
          <div>
            <For each={activeSessions()}>
              {(use) => (
                <div class="row">
                  <div class="row-main">
                    <strong>{use.title || t("automation.access.conversation")}</strong>
                    <span class="setting-detail">{use.site}</span>
                  </div>
                  <Button onClick={() => void AutomationService.OpenBrowserConversation(use.session)}>
                    {t("automation.access.openConversation")}
                  </Button>
                  <Button onClick={() => void stopBrowserUse(use.session, use.lifetime)}>
                    {t("automation.access.stop")}
                  </Button>
                </div>
              )}
            </For>
          </div>
          <Button onClick={() => usesDialogRef?.close()}>{t("automation.access.close")}</Button>
        </dialog>
      </Portal>
    </>
  );
}
