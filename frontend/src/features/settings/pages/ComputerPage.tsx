import {Events} from "@wailsio/runtime";
import {createEffect, createSignal, For, Show} from "solid-js";
import {AutomationService, HostService, MacPermissionService, SettingsService, ShellService} from "../../../../bindings/github.com/local/dsh-work/internal/desktopclient";
import type {Component, Snapshot} from "../../../../bindings/github.com/local/dsh-work/internal/automation";
import type {Status as MacPermissionStatus} from "../../../../bindings/github.com/local/dsh-work/internal/macpermissions/models";
import type {ComputerPolicy} from "../../../../bindings/github.com/local/dsh-work/internal/settings";
import {componentIdentity} from "./managerShared";
import {useCapabilities, useLocale} from "../../../core/reactive/solid";
import {Button, SettingRow, SettingsGroup, SwitchControl} from "../../../design-system/primitives/index";
import {CapabilityNotice} from "../CapabilityNotice";
import {openMacPermissionDialog, openMacPermissionDialogIfNeeded} from "../../permissions/MacPermissionDialog";
import {isDarwinHost} from "../../permissions/mac-permission-model";

export interface ComputerPageProps {
  onRegisterRefresh?: (refresh: () => Promise<void>) => void;
  onSnapshotChange?: (snapshot: Snapshot) => void;
}

export function ComputerPage(props: ComputerPageProps) {
  const {t} = useLocale();
  const capabilities = useCapabilities();

  const [snapshot, setSnapshot] = createSignal<Snapshot | undefined>(undefined);
  const [busy, setBusy] = createSignal(false);
  const [checking, setChecking] = createSignal(false);
  const [engineBusy, setEngineBusy] = createSignal(false);
  const [view, setView] = createSignal("preview");
  const [savingView, setSavingView] = createSignal(false);
  const [policyBusy, setPolicyBusy] = createSignal(false);
  const [busyComponents, setBusyComponents] = createSignal<Record<string, boolean>>({});
  const [componentErrors, setComponentErrors] = createSignal<Record<string, string>>({});
  const [checkError, setCheckError] = createSignal("");
  const [engineError, setEngineError] = createSignal("");
  const [statusError, setStatusError] = createSignal("");
  const [policyError, setPolicyError] = createSignal("");
  const [macStatus, setMacStatus] = createSignal<MacPermissionStatus | undefined>(undefined);

  const hostUnavailable = () => capabilities()?.computerControl.available === false;

  async function refreshMacStatus() {
    if (!isDarwinHost()) return;
    try {
      setMacStatus(await MacPermissionService.GetMacPermissions());
    } catch {
      // Keep the last known state; the guide dialog reads it again when it opens.
    }
  }

  const macGuideUnavailable = () => {
    if (!isDarwinHost()) return true;
    const current = macStatus();
    if (!current) return false;
    return current.unavailable === "unsupported-platform";
  };

  const macPermissionsSummary = () => {
    const current = macStatus();
    if (!current) return t("view.loading");
    const granted = Number(current.accessibility) + Number(current.screenRecording);
    return t("macPermission.summary", {granted, total: 2});
  };

  function openMacPermissionGuide() {
    if (!isDarwinHost()) return;
    try {
      openMacPermissionDialog({onClose: () => void refreshMacStatus()});
    } catch (error) {
      console.warn("macOS permission guide could not be opened:", error);
    }
  }

  function promptMacPermissionGuideIfNeeded(): Promise<void> {
    if (!isDarwinHost()) return Promise.resolve();
    return openMacPermissionDialogIfNeeded({onClose: () => void refreshMacStatus()}).catch((error) => {
      console.warn("macOS permission guide could not be opened:", error);
    });
  }

  async function restartHostForOfficialOverlay() {
    try {
      await HostService.Restart();
    } catch (error) {
      console.warn("Host restart after official computer control change failed:", error);
    }
  }

  function accept(next: Snapshot) {
    const current = snapshot();
    if (!current || next.revision >= current.revision) {
      setSnapshot(next);
      props.onSnapshotChange?.(next);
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

  async function saveView(next: string) {
    setSavingView(true);
    try {
      setStatusError("");
      await SettingsService.SetComputerView(next);
      setView(next);
    } catch {
      setStatusError(t("error.saveSettings"));
    } finally {
      setSavingView(false);
    }
  }

  async function refresh() {
    try {
      setStatusError("");
      accept(await AutomationService.GetAutomation());
      const preferences = await SettingsService.GetSettings();
      setView(preferences.automation.computer.defaultView === "observe" ? "observe" : "preview");
    } catch {
      setStatusError(t("error.loadSettings"));
    }
    void refreshMacStatus();
    void checkComponents(false);
  }

  async function runUpdate(operation: () => Promise<Snapshot>) {
    setBusy(true);
    setStatusError("");
    try {
      accept(await operation());
    } catch {
      setStatusError(t("error.saveSettings"));
    } finally {
      setBusy(false);
    }
  }

  async function onEngineChange(nextEngine: string) {
    if (engineBusy()) return;
    const previousEngine = snapshot()?.computerEngine || "official";
    const wasEnabled = snapshot()?.computer.enabled === true;
    setEngineBusy(true);
    let switched = false;
    try {
      accept(await AutomationService.SetComputerEngine(nextEngine));
      setEngineError("");
      switched = true;
    } catch (error) {
      setEngineError(t(String(error).includes("UPDATE_BUSY") ? "components.busy" : "error.saveSettings"));
    } finally {
      setEngineBusy(false);
    }
    if (switched) {
      void refreshMacStatus();
      if (snapshot()?.computer.enabled) {
        await promptMacPermissionGuideIfNeeded();
      }
      if (wasEnabled && (previousEngine === "official" || nextEngine === "official")) {
        await restartHostForOfficialOverlay();
      }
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

  async function savePolicy(policy: ComputerPolicy) {
    const current = snapshot();
    if (!current?.computerAccess) return;
    setPolicyBusy(true);
    setPolicyError("");
    try {
      accept(await AutomationService.SetComputerPolicy(current.computerAccess.policyRevision, policy));
    } catch {
      setPolicyError(t("error.saveSettings"));
      try {
        accept(await AutomationService.GetAutomation());
      } catch {
        // Keep current snapshot if recovery read fails.
      }
    } finally {
      setPolicyBusy(false);
    }
  }

  function clonePolicy():
    | (ComputerPolicy & {
        apps: NonNullable<ComputerPolicy["apps"]>;
        confirm: NonNullable<ComputerPolicy["confirm"]>;
      })
    | undefined {
    const access = snapshot()?.computerAccess;
    if (!access) return undefined;
    return {
      ...structuredClone(access.policy),
      apps: structuredClone(access.policy.apps ?? []),
      confirm: {...(access.policy.confirm ?? {})},
    };
  }

  createEffect(
    () => undefined,
    () => {
      props.onRegisterRefresh?.(refresh);
      const off = Events.On("automation", (event) => {
        if (event?.data && typeof event.data === "object") {
          accept(event.data as Snapshot);
        }
      });
      return () => off();
    },
  );

  const computerComponents = () =>
    (snapshot()?.components ?? []).filter((c) => c.id === "auv");
  const isOfficialEngine = () => snapshot()?.computerEngine === "official";

  const engineDisabled = () => {
    const current = snapshot();
    if (!current?.canChange || engineBusy() || Boolean(current.computerAccess?.use)) return true;
    const busyMap = busyComponents();
    return computerComponents().some((c) => c.state === "preparing" || Boolean(busyMap[c.id]));
  };

  const engineStatusText = () => {
    if (engineError()) return engineError();
    const current = snapshot();
    if (current?.computerAccess?.failure) return t("automation.computerAccess.cleanupFailed");
    if (current?.computer.availability === "available") return t("automation.computerAccess.ready");
    if (isOfficialEngine()) return t("automation.computerAccess.ready");
    if (current?.computer.dependency === "preparing") return t("components.state.preparing");
    if (current?.computer.dependency !== "prepared") return t("components.engineNeedsInstall");
    return t("components.backendPending");
  };

  const componentsStatusText = () => {
    if (isOfficialEngine()) return "";
    if (checkError()) return checkError();
    const rows = computerComponents();
    if (rows.some((c) => c.checkFailure)) return t("components.checkFailed");
    if (rows.some((c) => c.checkedAt)) return t("components.checked");
    return "";
  };

  const computerStatusText = () => {
    if (statusError()) return statusError();
    const current = snapshot();
    if (!current) return t("view.loading");
    if (!current.availableProfile) return "";
    if (!current.canChange) return t("automation.afterStart");
    return "";
  };

  const dependencyText = () => {
    const value = snapshot()?.computer;
    if (!value) return "";
    let text = "";
    if (value.dependency === "preparing") {
      text = t("automation.preparing", {step: t(`automation.step.${value.step || "download"}`)});
      if (value.totalBytes > 0) {
        text += ` · ${Math.min(100, Math.round((100 * value.receivedBytes) / value.totalBytes))}%`;
      }
    } else if (value.dependency === "failed") {
      text = t("automation.failed", {reason: t(`automation.failure.${value.failure || "other"}`)});
    } else {
      text = t(value.dependency === "prepared" ? "automation.prepared" : "automation.unprepared");
    }
    if (value.repairFailure) {
      text += ` · ${t("automation.browser.repairRetained", {reason: t(`automation.failure.${value.repairFailure}`)})}`;
    }
    return text;
  };

  function componentVersionText(component: Component): string {
    return component.installedVersion
      ? t("components.versions", {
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
        ? t("automation.failed", {reason: t(`automation.failure.${component.failure}`)})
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

  const accessPolicy = () => snapshot()?.computerAccess?.policy;
  const accessVisible = () => Boolean(snapshot()?.computerAccess && snapshot()?.computer.enabled);

  return (
    <>
      <CapabilityNotice capability="computerControl" />

      <SettingsGroup>
        <Show when={snapshot() && !snapshot()!.availableProfile}>
          <div data-automation-profile="computer" class="row">
            <span>{t("automation.profileOnly")}</span>
          </div>
        </Show>

        <Show when={!snapshot() || snapshot()!.availableProfile}>
          <SettingRow
            title={t("automation.computer.title")}
            detail={
              <span id="automation-computer-enabled-detail" class="setting-detail">
                {t(
                  snapshot()?.computer.dependency === "prepared"
                    ? "automation.computer.detailPrepared"
                    : "automation.computer.detail",
                )}
              </span>
            }
            trail={
              <SwitchControl
                id="automation-computer-enabled"
                checked={snapshot()?.computer.enabled ?? false}
                disabled={!snapshot()?.canChange || busy() || hostUnavailable()}
                ariaLabel={t("automation.computer.title")}
                onChange={(checked) => {
                  const engine = snapshot()?.computerEngine || "official";
                  void runUpdate(() => AutomationService.SetAutomationEnabled("computer", checked)).then(async () => {
                    if (checked && snapshot()?.computer.enabled) {
                      await promptMacPermissionGuideIfNeeded();
                    }
                    if (engine === "official") {
                      await restartHostForOfficialOverlay();
                    }
                  });
                }}
              />
            }
          />
        </Show>

        <Show when={snapshot()?.computer.dependency === "failed"}>
          <div id="automation-computer-dependency" class="row">
            <div class="row-main">
              <strong>{t("automation.components")}</strong>
              <span id="automation-computer-dependency-text" class="setting-detail">
                {dependencyText()}
              </span>
            </div>
            <div class="row-trail">
              <Button
                id="automation-computer-retry"
                disabled={!snapshot()?.canChange || busy()}
                onClick={() => void runUpdate(() => AutomationService.RetryAutomation("computer"))}
              >
                {t("common.retry")}
              </Button>
            </div>
          </div>
        </Show>
      </SettingsGroup>

      <SettingsGroup class="component-list">
        <div class="row">
          <div class="row-main">
            <label for="automation-computer-engine">{t("components.engine")}</label>
            <span id="automation-computer-engine-status" class="setting-detail" role="status">
              {engineStatusText()}
            </span>
            <span id="automation-computer-engine-capabilities" class="setting-detail">
              {t(isOfficialEngine() ? "components.officialCapabilities" : "components.auvCapabilities")}
            </span>
          </div>
          <div class="row-trail">
            <select
              id="automation-computer-engine"
              value={snapshot()?.computerEngine || "official"}
              disabled={engineDisabled()}
              onChange={(e) => void onEngineChange(e.currentTarget.value)}
            >
              <option value="official">{t("components.engine.official")}</option>
              <option value="auv">{t("components.engine.auv")}</option>
            </select>
          </div>
        </div>

        <div class="row">
          <div class="row-main">
            <label for="computer-default-view">{t("computer.view.default")}</label>
            <span class="setting-detail">{t("computer.view.detail")}</span>
          </div>
          <div class="row-trail">
            <select id="computer-default-view" value={view()} disabled={savingView() || hostUnavailable()}
              onChange={e => void saveView(e.currentTarget.value)}>
              <option value="preview">{t("computer.view.preview")}</option>
              <option value="observe">{t("computer.view.desktop")}</option>
            </select>
          </div>
        </div>
        <Show when={!isOfficialEngine()}>
          <div class="row">
            <div class="row-main">
              <strong>{t("automation.components")}</strong>
            </div>
            <div class="row-trail">
              <Button
                id="automation-computer-check-components"
                disabled={checking() || !snapshot()}
                onClick={() => void checkComponents(true)}
              >
                {t(checking() ? "components.checking" : "components.check")}
              </Button>
            </div>
          </div>

          <div id="automation-computer-components">
            <For each={computerComponents()}>
              {(component) => {
                const action = () =>
                  component.state === "missing" ? "install" : component.state === "update" ? "update" : "repair";
                const isBusy = () => Boolean(busyComponents()[component.id]);
                const serviceText = () =>
                  snapshot()?.computerAccess?.use?.engine === "auv"
                    ? t("automation.computerAccess.using")
                    : t("components.serviceNotStarted");
                return (
                  <div class="row component-row" data-component={component.id}>
                    <div class="row-main">
                      <strong>{component.name}</strong>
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
                        <Show when={component.id === "auv"}>
                          <p class="setting-detail">{t("components.auvService")}</p>
                        </Show>
                        <p class="setting-detail">{serviceText()}</p>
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
        </Show>
      </SettingsGroup>

      <Show when={!macGuideUnavailable()}>
        <SettingsGroup class="settings-list">
          <div class="row">
            <div class="row-main">
              <strong>{t("macPermission.title")}</strong>
              <span id="automation-computer-mac-permissions-detail" class="setting-detail" role="status">
                {macPermissionsSummary()}
              </span>
            </div>
            <div class="row-trail">
              <Button id="automation-computer-mac-permissions" onClick={openMacPermissionGuide}>
                {t("macPermission.open")}
              </Button>
            </div>
          </div>
        </SettingsGroup>
      </Show>

      <p id="automation-computer-components-status" class="note" role="status">
        {componentsStatusText()}
      </p>
      <p id="automation-computer-status" class="note" role="status" aria-live="polite">
        {computerStatusText()}
      </p>

      <Show when={accessVisible() && accessPolicy()}>
        {(policy) => {
          const apps = () => policy().apps ?? [];
          const confirmEntries = () => Object.entries(policy().confirm ?? {});
          const policyDisabled = () => policyBusy() || !snapshot()?.canChange;
          return (
            <div class="computer-access">
              <SettingsGroup class="settings-list">
                <div class="row">
                  <div class="row-main">
                    <label for="computer-policy-new-apps">{t("automation.computerAccess.newApps")}</label>
                  </div>
                  <div class="row-trail">
                    <select
                      id="computer-policy-new-apps"
                      value={policy().newApps}
                      disabled={policyDisabled()}
                      onChange={(e) => {
                        const next = clonePolicy();
                        if (!next) return;
                        next.newApps = e.currentTarget.value;
                        void savePolicy(next);
                      }}
                    >
                      <option value="ask">{t("automation.computerAccess.new.ask")}</option>
                      <option value="allow">{t("automation.computerAccess.new.allow")}</option>
                    </select>
                  </div>
                </div>

                <div class="row">
                  <div class="row-main">
                    <label for="computer-policy-grant-lasts">{t("automation.access.lastsLabel")}</label>
                  </div>
                  <div class="row-trail">
                    <select
                      id="computer-policy-grant-lasts"
                      value={policy().grantLasts}
                      disabled={policyDisabled()}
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
              </SettingsGroup>

              <h2>{t("automation.computerAccess.apps")}</h2>
              <Show
                when={apps().length > 0}
                fallback={<p class="note">{t("automation.computerAccess.noApps")}</p>}
              >
                <SettingsGroup class="settings-list">
                  <For each={apps()}>
                    {(app) => (
                      <div class="row">
                        <div class="row-main">
                          <strong>{app.name}</strong>
                        </div>
                        <div class="row-trail">
                          <select
                            value={app.level}
                            disabled={policyDisabled()}
                            aria-label={app.name}
                            onChange={(e) => {
                              const next = clonePolicy();
                              if (!next) return;
                              const target = next.apps.find((a) => a.id === app.id);
                              if (target) target.level = e.currentTarget.value;
                              void savePolicy(next);
                            }}
                          >
                            <option value="view">{t("automation.computerAccess.level.view")}</option>
                            <option value="click">{t("automation.computerAccess.level.click")}</option>
                            <option value="full">{t("automation.computerAccess.level.full")}</option>
                            <option value="blocked">{t("automation.computerAccess.level.blocked")}</option>
                          </select>
                          <Button
                            variant="quiet"
                            disabled={policyBusy()}
                            onClick={() => {
                              const next = clonePolicy();
                              if (!next) return;
                              next.apps = next.apps.filter((a) => a.id !== app.id);
                              void savePolicy(next);
                            }}
                          >
                            {t("automation.access.remove")}
                          </Button>
                        </div>
                      </div>
                    )}
                  </For>
                </SettingsGroup>
              </Show>

              <details>
                <summary>{t("automation.access.actions")}</summary>
                <SettingsGroup class="settings-list">
                  <For each={confirmEntries()}>
                    {([category, value]) => {
                      const labelKey =
                        category === "command" || category === "close" || category === "save"
                          ? `automation.computerAccess.category.${category}`
                          : `automation.access.category.${category}`;
                      const options = category === "payment" ? ["ask", "block"] : ["ask", "allow", "block"];
                      const controlId = `computer-policy-confirm-${category}`;
                      return (
                        <div class="row">
                          <div class="row-main">
                            <label for={controlId}>{t(labelKey)}</label>
                          </div>
                          <div class="row-trail">
                            <select
                              id={controlId}
                              value={value ?? "ask"}
                              disabled={policyDisabled()}
                              onChange={(e) => {
                                const next = clonePolicy();
                                if (!next) return;
                                next.confirm[category] = e.currentTarget.value;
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
                </SettingsGroup>
              </details>

              <p class="note" role="status">
                {policyError()}
              </p>
            </div>
          );
        }}
      </Show>
    </>
  );
}
