import {Events} from "@wailsio/runtime";
import {createEffect, createSignal, For, Show} from "solid-js";
import type {OperationStatus} from "../../../../bindings/github.com/local/dsh-work/internal/acquisition/models";
import type {Snapshot as AutomationSnapshot} from "../../../../bindings/github.com/local/dsh-work/internal/automation";
import {ManagerService} from "../../../../bindings/github.com/local/dsh-work/internal/desktopclient";
import type {
  LoaderLayer,
  PluginInfo,
  ProfileInfo,
  ProfileRef,
  RunContext,
  Snapshot as ManagerSnapshot,
} from "../../../../bindings/github.com/local/dsh-work/internal/dshmanager";
import type {Status as HostLifecycleStatus} from "../../../../bindings/github.com/local/dsh-work/internal/lifecycle/models";
import {acquisitionPreparation, formatRuntimeBytes, runtimePreparationText} from "../../../acquisition-view";
import {buildBuiltinComponentViews} from "../../../builtin-components";
import {useLocale} from "../../../core/reactive/solid";
import {Button, SettingsGroup, SettingsSection, SwitchControl, Tag} from "../../../design-system/primitives/index";
import {
  filterLoaderLayers,
  isPluginIncompatible,
  managerErrorMessage,
  mergePluginObservation,
  pluginSourceLabel,
  profileLabel,
  runtimeArtifactSourceLabel,
  sameProfileRef,
} from "./managerShared";
import {createOperationLogState, OperationLogView} from "./OperationLogView";

export interface PluginsPageProps {
  snapshot: () => ManagerSnapshot | undefined;
  hostStatus: () => HostLifecycleStatus | undefined;
  mutationBlocked: () => boolean;
  automationSnapshot: () => AutomationSnapshot | undefined;
  builtinComponents: () => unknown;
  onRefresh: (preferredProfile?: ProfileRef) => Promise<void>;
  onOpenProfile: (ref?: ProfileRef) => void;
  onEditEnvironment: (target: RunContext) => void;
}

interface PluginObservation {
  profile: string;
  plugins?: PluginInfo[];
  layers?: LoaderLayer[];
}

export function PluginsPage(props: PluginsPageProps) {
  const {t} = useLocale();

  const [packageSpec, setPackageSpec] = createSignal("");
  const [pluginBusy, setPluginBusy] = createSignal(false);
  const [checkingUpdates, setCheckingUpdates] = createSignal(false);
  const [restartRequired, setRestartRequired] = createSignal(false);
  const [pluginsFeedback, setPluginsFeedback] = createSignal("");
  const [operationStatus, setOperationStatus] = createSignal("");
  const [observation, setObservation] = createSignal<PluginObservation | undefined>(undefined);

  // Official loader tree UI state (reset per profile)
  const [loaderOpen, setLoaderOpen] = createSignal(true);
  const [loaderShowAll, setLoaderShowAll] = createSignal(false);
  const [loaderQuery, setLoaderQuery] = createSignal("");
  const [openLayers, setOpenLayers] = createSignal<Record<string, boolean>>({});

  const pluginLog = createOperationLogState();
  let packageInputRef: HTMLInputElement | undefined;
  let observationGeneration = 0;
  let observationInFlight: string | undefined;
  let observationRetryDelay = 0;
  let observationRetryTimer: ReturnType<typeof setTimeout> | undefined;
  let opStatusTimer: ReturnType<typeof setTimeout> | undefined;
  let loaderProfileKey = "";

  const currentRunContext = () => props.snapshot()?.current;

  const currentProfileKey = () => {
    const current = currentRunContext();
    return current ? `${current.profile.dataDirectoryId}/${current.profile.name}` : undefined;
  };

  const currentProfileItem = (): ProfileInfo | undefined => {
    const current = currentRunContext();
    if (!current) return undefined;
    return (props.snapshot()?.profiles ?? []).find((item) => sameProfileRef(item.ref, current.profile));
  };

  const mutable = () => {
    const current = currentRunContext();
    return !props.mutationBlocked() && Boolean(current) && props.hostStatus()?.state === "Ready";
  };

  const mergedPlugins = (): PluginInfo[] => {
    const item = currentProfileItem();
    if (!item) return [];
    const base = item.plugins ?? [];
    const obs = observation();
    const key = currentProfileKey();
    if (!obs?.plugins || !key || obs.profile !== key) return base;
    return mergePluginObservation(base, obs.plugins);
  };

  const upgradablePackages = () =>
    mutable()
      ? mergedPlugins()
          .filter((plugin) => plugin.updateCheck === "available")
          .map((plugin) => plugin.package || plugin.name)
      : [];

  const observedLayers = (): LoaderLayer[] => {
    const key = currentProfileKey();
    const obs = observation();
    if (!key || !obs?.layers || obs.profile !== key) return [];
    return obs.layers;
  };

  function invalidateObservation() {
    setObservation(undefined);
    observationGeneration++;
    observationRetryDelay = 0;
    if (observationRetryTimer) clearTimeout(observationRetryTimer);
  }

  async function refreshCurrentPluginObservation() {
    const current = currentRunContext();
    const key = currentProfileKey();
    if (!current || !key || props.hostStatus()?.state !== "Ready") return;
    const generation = ++observationGeneration;
    const nextObs: PluginObservation = {profile: key};
    const stale = () => generation !== observationGeneration || currentProfileKey() !== key;

    const layersPromise = ManagerService.ListLoaderEntries({target: {profile: current.profile}}).then(
      (result) => {
        if (stale()) return;
        nextObs.layers = result ?? [];
        setObservation({...nextObs});
      },
      (error) => console.error("Could not list official loader entries", error),
    );

    const pluginsPromise = ManagerService.ListPlugins({target: {profile: current.profile}}).then(
      (result) => {
        if (stale()) return;
        nextObs.plugins = result ?? [];
        observationRetryDelay = 0;
        setObservation({...nextObs});
      },
      (error) => {
        console.error("Could not refresh current plugin observation", error);
        if (stale()) return;
        setObservation(undefined);
        observationRetryDelay = Math.min(Math.max(observationRetryDelay * 2, 2000), 60000);
        if (observationRetryTimer) clearTimeout(observationRetryTimer);
        observationRetryTimer = setTimeout(observePluginsIfNeeded, observationRetryDelay);
      },
    );

    await Promise.all([layersPromise, pluginsPromise]);
  }

  function observePluginsIfNeeded() {
    const key = currentProfileKey();
    if (
      !key ||
      props.hostStatus()?.state !== "Ready" ||
      observation()?.profile === key ||
      observationInFlight === key
    ) {
      return;
    }
    observationInFlight = key;
    void refreshCurrentPluginObservation().finally(() => {
      if (observationInFlight === key) observationInFlight = undefined;
    });
  }

  // Trigger plugin observation whenever host readiness or active profile changes
  createEffect(
    () => [currentProfileKey(), props.hostStatus()?.state] as const,
    ([key]) => {
      if (key && key !== loaderProfileKey) {
        loaderProfileKey = key;
        setLoaderOpen(true);
        setLoaderShowAll(false);
        setLoaderQuery("");
        setOpenLayers({});
      }
      observePluginsIfNeeded();
    },
  );

  // Subscribe to Wails acquisition events for plugin operations
  createEffect(
    () => undefined,
    () => {
      const off = Events.On("acquisition", (event) => {
        const status = event.data as OperationStatus;
        if (status.artifact.kind !== "plugin") return;
        const preparation = acquisitionPreparation(status);
        if (!preparation) return;
        if (status.log) {
          pluginLog.append(status.operationId, status.log);
          if (status.step === "output") return;
        }
        let message = status.state === "active" ? t("logs.pluginApplying") : runtimePreparationText(preparation);
        if (status.state === "active" && status.step.startsWith("detect-")) message = t("runtimes.checkingTools");
        if (status.state === "succeeded") message = t("runtimes.resultSucceeded");

        if (opStatusTimer) clearTimeout(opStatusTimer);
        setOperationStatus(message);
        if (status.state === "succeeded") {
          const captured = message;
          opStatusTimer = setTimeout(() => {
            if (operationStatus() === captured) setOperationStatus("");
          }, 5000);
        }

        if (status.route) message += ` · ${runtimeArtifactSourceLabel(status.route)}`;
        if (status.artifact.version) message += ` · ${status.artifact.version}`;
        if (status.receivedBytes) {
          message += ` · ${formatRuntimeBytes(status.receivedBytes)}${status.hasTotal ? ` / ${formatRuntimeBytes(status.totalBytes ?? 0)}` : ""}`;
        }
        const bucket =
          status.hasTotal && status.totalBytes
            ? Math.floor(((status.receivedBytes ?? 0) / status.totalBytes) * 10)
            : Math.floor((status.receivedBytes ?? 0) / (5 * 1024 * 1024));
        pluginLog.append(
          status.operationId,
          message,
          status.state === "failed",
          `${status.state}/${status.step}/${status.route}/${bucket}`,
        );
      });
      return () => {
        off();
        if (observationRetryTimer) clearTimeout(observationRetryTimer);
        if (opStatusTimer) clearTimeout(opStatusTimer);
      };
    },
  );

  function explicitPluginTarget(): {profile: ProfileRef} {
    const current = currentRunContext();
    if (!current) throw new Error(t("error.selectPluginTarget"));
    if (!mutable()) throw new Error(t("error.profileReadOnly"));
    return {profile: {...current.profile}};
  }

  async function mutatePlugin(
    operation: "install" | "upgrade" | "remove" | "disable" | "enable" | "disable-entry" | "enable-entry",
    packageOverride?: string,
  ) {
    const spec = (packageOverride ?? packageSpec()).trim();
    if (!spec) {
      setPluginsFeedback(t("error.enterPackage"));
      if (operation === "install") packageInputRef?.focus();
      return;
    }
    let target: {profile: ProfileRef} | undefined;
    try {
      target = explicitPluginTarget();
      setPluginBusy(true);
      setPluginsFeedback("");
      const result =
        operation === "disable-entry" || operation === "enable-entry"
          ? await ManagerService.SetLoaderEntryDisabled({
              target,
              id: spec,
              disabled: operation === "disable-entry",
            })
          : operation === "install"
            ? await ManagerService.InstallPlugin({target, package: spec})
            : operation === "upgrade"
              ? await ManagerService.UpgradePlugin({target, package: spec})
              : operation === "remove"
                ? await ManagerService.RemovePlugin({target, package: spec})
                : await ManagerService.SetPluginDisabled({
                    target,
                    package: spec,
                    disabled: operation === "disable",
                  });
      invalidateObservation();
      await props.onRefresh(target.profile);
      setRestartRequired(Boolean(result.restartRequired));
      if (result.restartRequired) {
        setPluginsFeedback(t("feedback.pluginChangedRestart"));
      } else {
        setPluginsFeedback("");
      }
      if (operation === "install") setPackageSpec("");
    } catch (error) {
      await Promise.allSettled([props.onRefresh()]);
      if (target && (operation === "install" || operation === "upgrade") && isPluginIncompatible(error)) {
        if (!window.confirm(t("confirm.installIncompatible", {plugin: spec}))) {
          setPluginsFeedback(t("error.pluginIncompatible"));
          return;
        }
        try {
          const result =
            operation === "install"
              ? await ManagerService.InstallPlugin({target, package: spec, acceptIncompatible: true})
              : await ManagerService.UpgradePlugin({target, package: spec, acceptIncompatible: true});
          invalidateObservation();
          await props.onRefresh(target.profile);
          setRestartRequired(Boolean(result.restartRequired));
          if (result.restartRequired) setPluginsFeedback(t("feedback.pluginChangedRestart"));
          if (operation === "install") setPackageSpec("");
        } catch (retryError) {
          await Promise.allSettled([props.onRefresh()]);
          setPluginsFeedback(managerErrorMessage(retryError, "error.changePlugins"));
          console.error("Could not change profile plugin", retryError);
        }
        return;
      }
      setPluginsFeedback(managerErrorMessage(error, "error.changePlugins"));
      console.error("Could not change profile plugin", error);
    } finally {
      setPluginBusy(false);
    }
  }

  async function onUpgradeAll() {
    const packages = [...upgradablePackages()];
    if (packages.length === 0) return;
    let target: {profile: ProfileRef} | undefined;
    try {
      target = explicitPluginTarget();
      setPluginBusy(true);
      setPluginsFeedback("");
      const result = await ManagerService.UpgradePlugins({target, packages});
      invalidateObservation();
      await props.onRefresh(target.profile);
      setRestartRequired(Boolean(result.restartRequired));
    } catch (error) {
      await Promise.allSettled([props.onRefresh()]);
      if (target && isPluginIncompatible(error)) {
        if (!window.confirm(t("confirm.upgradeAllIncompatible"))) {
          setPluginsFeedback(t("error.pluginIncompatible"));
          return;
        }
        try {
          const result = await ManagerService.UpgradePlugins({target, packages, acceptIncompatible: true});
          invalidateObservation();
          await props.onRefresh(target.profile);
          setRestartRequired(Boolean(result.restartRequired));
        } catch (retryError) {
          await Promise.allSettled([props.onRefresh()]);
          setPluginsFeedback(managerErrorMessage(retryError, "error.changePlugins"));
          console.error("Could not upgrade profile plugins", retryError);
        }
        return;
      }
      setPluginsFeedback(managerErrorMessage(error, "error.changePlugins"));
      console.error("Could not upgrade profile plugins", error);
    } finally {
      setPluginBusy(false);
    }
  }

  async function onAllowIncompatible(plugin: PluginInfo) {
    const incompatible = plugin.incompatible;
    if (
      !incompatible ||
      !window.confirm(t("confirm.allowIncompatible", {plugin: plugin.name, dsh: incompatible.dshVersion}))
    ) {
      return;
    }
    try {
      const target = explicitPluginTarget();
      setPluginBusy(true);
      setPluginsFeedback("");
      const result = await ManagerService.AllowIncompatiblePlugin({
        target,
        package: plugin.package || plugin.name,
        version: incompatible.version,
        dshVersion: incompatible.dshVersion,
      });
      invalidateObservation();
      await props.onRefresh(target.profile);
      setRestartRequired(Boolean(result.restartRequired));
      setPluginsFeedback(t("feedback.pluginEnabled", {profile: result.profile.name}));
    } catch (error) {
      await Promise.allSettled([props.onRefresh()]);
      setPluginsFeedback(managerErrorMessage(error, "error.changePlugins"));
      console.error("Could not allow incompatible plugin", error);
    } finally {
      setPluginBusy(false);
    }
  }

  async function onCheckUpdates() {
    if (pluginBusy() || checkingUpdates() || props.hostStatus()?.state !== "Ready") return;
    setCheckingUpdates(true);
    setPluginsFeedback("");
    try {
      invalidateObservation();
      await refreshCurrentPluginObservation();
      const checked = observation()?.plugins;
      if (
        !checked ||
        checked.some((plugin) => plugin.sourceKind === "public-registry" && plugin.updateCheck === "unknown")
      ) {
        setPluginsFeedback(t("error.checkPluginUpdates"));
      }
    } finally {
      setCheckingUpdates(false);
    }
  }

  const builtinViews = () => buildBuiltinComponentViews(props.builtinComponents());
  const activeAutomationCapabilities = () =>
    (["browser", "computer"] as const).filter((cap) => Boolean(props.automationSnapshot()?.[cap]?.enabled));

  const scopedLayers = () => filterLoaderLayers(observedLayers(), "", !loaderShowAll());
  const visibleLayers = () => filterLoaderLayers(observedLayers(), loaderQuery(), !loaderShowAll());
  const scopedEntryCount = () => scopedLayers().reduce((total, layer) => total + layer.entries.length, 0);
  const searchingLoader = () => Boolean(loaderQuery().trim());

  return (
    <>
      <SettingsSection
        title={t("field.profile")}
        trailing={
          <Button id="plugins-profile-link" onClick={() => props.onOpenProfile(currentRunContext()?.profile)}>
            {t("plugins.manageProfile")}
          </Button>
        }
      >
        <SettingsGroup>
          <div class="row plugin-target-row">
            <div class="row-main">
              <strong id="manager-plugin-profile">
                {currentProfileItem() ? profileLabel(currentProfileItem()!.ref) : "—"}
              </strong>
              <Show when={!currentProfileItem()}>
                <p id="manager-plugin-empty">{t("profiles.noCurrent")}</p>
              </Show>
            </div>
            <div class="row-trail">
              <Show when={restartRequired()}>
                <Button
                  id="plugins-restart"
                  variant="primary"
                  onClick={() => {
                    const current = currentRunContext();
                    if (current) props.onEditEnvironment(current);
                  }}
                >
                  {t("native.restartDsh")}
                </Button>
              </Show>
            </div>
          </div>
        </SettingsGroup>
      </SettingsSection>

      <Show when={currentProfileItem()}>
        {(item) => (
          <div id="manager-plugin-detail" class="plugin-editor">
            <Show when={!mutable() && !props.mutationBlocked()}>
              <p id="manager-plugin-scope-note" class="result">
                {t("plugins.startToEdit")}
              </p>
            </Show>

            <SettingsSection title={t("profiles.addPlugin")}>
              <SettingsGroup>
                <div class="row plugin-install-row">
                  <input
                    ref={packageInputRef}
                    id="manager-plugin-package"
                    class="row-main"
                    type="text"
                    placeholder={t("placeholder.package")}
                    aria-label={t("profiles.addPlugin")}
                    autocomplete="off"
                    value={packageSpec()}
                    disabled={!mutable() || pluginBusy()}
                    onInput={(e) => setPackageSpec(e.currentTarget.value)}
                  />
                  <div class="row-trail">
                    <Button
                      id="manager-plugin-install"
                      variant="primary"
                      disabled={!mutable() || pluginBusy()}
                      onClick={() => void mutatePlugin("install")}
                    >
                      {t("action.install")}
                    </Button>
                  </div>
                </div>
              </SettingsGroup>
              <Show when={operationStatus()}>
                <p id="plugin-operation-status" class="result" role="status">
                  {operationStatus()}
                </p>
              </Show>
              <OperationLogView state={pluginLog.state} />
            </SettingsSection>

            <SettingsSection
              title={t("plugins.installed")}
              trailing={
                <div class="row-trail">
                  <Button
                    id="manager-plugin-check-updates"
                    class="button-secondary"
                    disabled={pluginBusy() || checkingUpdates() || props.hostStatus()?.state !== "Ready"}
                    onClick={() => void onCheckUpdates()}
                  >
                    {t(checkingUpdates() ? "feedback.checkingPluginUpdates" : "action.checkPluginUpdates")}
                  </Button>
                  <Show when={upgradablePackages().length >= 2}>
                    <Button
                      id="manager-plugin-upgrade-all"
                      disabled={pluginBusy()}
                      onClick={() => void onUpgradeAll()}
                    >
                      {t("action.upgradeAll", {count: String(upgradablePackages().length)})}
                    </Button>
                  </Show>
                </div>
              }
            >
              <SettingsGroup>
                <div id="manager-profile-plugins" class="rows plugin-list">
                  <Show
                    when={mergedPlugins().length > 0}
                    fallback={
                      <p class="empty">{t(item().exists ? "profiles.noPlugins" : "value.notInitialized")}</p>
                    }
                  >
                    <For each={mergedPlugins()}>
                      {(plugin) => {
                        const packageName = plugin.package || plugin.name;
                        const currentVersion = plugin.currentVersion || plugin.version;
                        const detailText = () => {
                          const details = [
                            plugin.disabled ? t("value.pluginDisabled") : "",
                            pluginSourceLabel(plugin),
                            currentVersion ? t("value.currentVersion", {version: currentVersion}) : t("value.installed"),
                            plugin.availableVersion
                              ? t("value.availableVersion", {version: plugin.availableVersion})
                              : "",
                          ].filter(Boolean);
                          return [
                            plugin.incompatible ? t("plugins.incompatible", {dsh: plugin.incompatible.dshVersion}) : "",
                            item().launchable ? details.join(" · ") : t("profiles.noDesktop"),
                          ]
                            .filter(Boolean)
                            .join(" · ");
                        };
                        return (
                          <div class="row">
                            <div class="row-main">
                              <strong>{plugin.name}</strong>
                              <span>{detailText()}</span>
                            </div>
                            <Show when={mutable()}>
                              <Show when={plugin.updateCheck === "available"}>
                                <Button
                                  class="button-secondary"
                                  disabled={pluginBusy()}
                                  onClick={() => void mutatePlugin("upgrade", packageName)}
                                >
                                  {t("action.upgrade")}
                                </Button>
                              </Show>
                              <Button
                                class="button-secondary"
                                disabled={pluginBusy()}
                                onClick={() => void mutatePlugin("remove", packageName)}
                              >
                                {t("action.remove")}
                              </Button>
                              <Show when={plugin.canToggle}>
                                <SwitchControl
                                  checked={!plugin.disabled}
                                  disabled={pluginBusy()}
                                  ariaLabel={plugin.name}
                                  onChange={(enabled) =>
                                    void mutatePlugin(enabled ? "enable" : "disable", packageName)
                                  }
                                />
                              </Show>
                              <Show when={plugin.incompatible}>
                                <Button
                                  class="button-secondary"
                                  disabled={pluginBusy()}
                                  onClick={() => void onAllowIncompatible(plugin)}
                                >
                                  {t("action.allowIncompatible")}
                                </Button>
                              </Show>
                            </Show>
                          </div>
                        );
                      }}
                    </For>
                  </Show>

                  <Show when={observedLayers().length > 0}>
                    <details
                      class="plugin-official"
                      open={loaderOpen()}
                      onToggle={(e) => setLoaderOpen(e.currentTarget.open)}
                    >
                      <summary>{t("plugins.official", {count: scopedEntryCount()})}</summary>
                      <div class="loader-toolbar">
                        <span>{t(loaderShowAll() ? "plugins.allEntries" : "plugins.modifiedEntries")}</span>
                        <Button
                          class="button-secondary"
                          aria-pressed={loaderShowAll() ? "true" : "false"}
                          onClick={() => setLoaderShowAll((v) => !v)}
                        >
                          {t(loaderShowAll() ? "plugins.showModified" : "action.showAll")}
                        </Button>
                      </div>
                      <input
                        type="search"
                        class="loader-search"
                        placeholder={t("plugins.searchEntries")}
                        aria-label={t("plugins.searchEntries")}
                        value={loaderQuery()}
                        onInput={(e) => setLoaderQuery(e.currentTarget.value)}
                      />
                      <div class="loader-tree">
                        <Show
                          when={visibleLayers().length > 0}
                          fallback={
                            <p class="empty">
                              {t(
                                !loaderShowAll() && scopedLayers().length === 0
                                  ? "plugins.unmodified"
                                  : "plugins.noMatches",
                              )}
                            </p>
                          }
                        >
                          <For each={visibleLayers()}>
                            {(layer) => {
                              const isOpen = () =>
                                !loaderShowAll() || searchingLoader() || Boolean(openLayers()[layer.package]);
                              return (
                                <details
                                  class="loader-layer"
                                  open={isOpen()}
                                  onToggle={(e) => {
                                    if (searchingLoader() || !loaderShowAll()) return;
                                    const opened = e.currentTarget.open;
                                    setOpenLayers((prev) => ({...prev, [layer.package]: opened}));
                                  }}
                                >
                                  <summary>{`${layer.package} (${layer.entries.length})`}</summary>
                                  <For each={layer.entries}>
                                    {(entry) => (
                                      <div class="row">
                                        <div class="row-main">
                                          <strong>{entry.id}</strong>
                                          <span>
                                            {[
                                              entry.disabled
                                                ? t("value.pluginDisabled")
                                                : entry.defaultDisabled
                                                  ? t("value.defaultOff")
                                                  : entry.conditional
                                                    ? t("value.conditional")
                                                    : "",
                                              entry.package,
                                            ]
                                              .filter(Boolean)
                                              .join(" · ")}
                                          </span>
                                        </div>
                                        <Show when={mutable() && entry.canToggle && entry.entryId}>
                                          <SwitchControl
                                            checked={!entry.disabled}
                                            disabled={pluginBusy()}
                                            ariaLabel={entry.id}
                                            onChange={(enabled) =>
                                              void mutatePlugin(
                                                enabled ? "enable-entry" : "disable-entry",
                                                entry.entryId,
                                              )
                                            }
                                          />
                                        </Show>
                                      </div>
                                    )}
                                  </For>
                                </details>
                              );
                            }}
                          </For>
                        </Show>
                      </div>
                    </details>
                  </Show>
                </div>
              </SettingsGroup>

              <Show when={pluginsFeedback()}>
                <p class="result" role="status">
                  {pluginsFeedback()}
                </p>
              </Show>
            </SettingsSection>
          </div>
        )}
      </Show>

      <SettingsSection title={t("components.title")}>
        <SettingsGroup>
          <div id="manager-builtin-components" class="rows">
            <For each={builtinViews()}>
              {(component) => (
                <div class="row">
                  <div class="row-main">
                    <strong>{t(component.titleKey)}</strong>
                    <p>{t(component.descriptionKey)}</p>
                  </div>
                  <div class="row-trail">
                    <Tag>{t(component.stateKey)}</Tag>
                  </div>
                </div>
              )}
            </For>
            <For each={activeAutomationCapabilities()}>
              {(capability) => {
                const dep = () => props.automationSnapshot()?.[capability]?.dependency;
                const stateKey = () =>
                  dep() === "prepared"
                    ? "automation.prepared"
                    : dep() === "failed"
                      ? "automation.componentFailed"
                      : "automation.unprepared";
                return (
                  <div class="row">
                    <div class="row-main">
                      <strong>{t(`automation.${capability}.components`)}</strong>
                    </div>
                    <div class="row-trail">
                      <Tag>{t(stateKey())}</Tag>
                    </div>
                  </div>
                );
              }}
            </For>
          </div>
        </SettingsGroup>
      </SettingsSection>
    </>
  );
}
