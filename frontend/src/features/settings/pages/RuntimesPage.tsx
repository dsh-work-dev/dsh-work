import {Events} from "@wailsio/runtime";
import {createEffect, createSignal, For, Show} from "solid-js";
import type {OperationStatus} from "../../../../bindings/github.com/local/dsh-work/internal/acquisition/models";
import {ManagerService, SettingsService} from "../../../../bindings/github.com/local/dsh-work/internal/desktopclient";
import {
  NodeSelectionKind,
  type RunContext,
  type Snapshot as ManagerSnapshot,
} from "../../../../bindings/github.com/local/dsh-work/internal/dshmanager";
import type {Status as HostLifecycleStatus} from "../../../../bindings/github.com/local/dsh-work/internal/lifecycle/models";
import {acquisitionPreparation, formatRuntimeBytes, runtimePreparationText} from "../../../acquisition-view";
import {useLocale} from "../../../core/reactive/solid";
import {Button, SettingRow, SettingsGroup, SettingsSection, Tag} from "../../../design-system/primitives/index";
import type {RuntimePreparation} from "../../../lifecycle";
import {CapabilityNotice} from "../CapabilityNotice";
import {
  managerErrorMessage,
  runtimeArtifactSourceLabel,
  runtimePreparationArtifactKind,
  runtimePreparationProgressPercent,
  runtimeSourceLabel,
} from "./managerShared";
import {createOperationLogState, OperationLogView} from "./OperationLogView";

export interface RuntimesPageProps {
  snapshot: () => ManagerSnapshot | undefined;
  hostStatus: () => HostLifecycleStatus | undefined;
  mutationBlocked: () => boolean;
  initialRuntimeVersion?: string;
  onAdoptSnapshot: (next: ManagerSnapshot) => void;
  onEditEnvironment: (target: RunContext) => void;
  onRuntimeBusyChange: (kind: "install" | "removal", busy: boolean) => void;
}

export function RuntimesPage(props: RuntimesPageProps) {
  const {t} = useLocale();

  const [selectedVersion, setSelectedVersion] = createSignal(props.initialRuntimeVersion ?? "");
  const [releasesLoading, setReleasesLoading] = createSignal(false);
  const [installInFlight, setInstallInFlight] = createSignal(false);
  const [removalInFlight, setRemovalInFlight] = createSignal(false);
  const [cancelPending, setCancelPending] = createSignal(false);
  const [activeKind, setActiveKind] = createSignal<"node" | "dsh">("dsh");
  const [dshPrep, setDshPrep] = createSignal<RuntimePreparation | undefined>(undefined);
  const [nodePrep, setNodePrep] = createSignal<RuntimePreparation | undefined>(undefined);
  const [dshFeedback, setDshFeedback] = createSignal("");
  const [nodeFeedback, setNodeFeedback] = createSignal("");
  const [rollback, setRollback] = createSignal<"automatic" | "choose">("automatic");
  const [rollbackBusy, setRollbackBusy] = createSignal(false);
  const [rollbackFeedback, setRollbackFeedback] = createSignal("");

  createEffect(
    () => undefined,
    () => {
      void SettingsService.GetSettings()
        .then((values) => setRollback(values.automaticRuntimeRollback ? "automatic" : "choose"))
        .catch(() => {});
    },
  );

  async function onRollbackChange(next: "automatic" | "choose") {
    if (rollbackBusy()) return;
    const previous = rollback();
    setRollback(next);
    setRollbackBusy(true);
    setRollbackFeedback("");
    try {
      const values = await SettingsService.SetAutomaticRuntimeRollback(next === "automatic");
      setRollback(values.automaticRuntimeRollback ? "automatic" : "choose");
    } catch {
      setRollback(previous);
      setRollbackFeedback(t("error.saveSettings"));
    } finally {
      setRollbackBusy(false);
    }
  }

  const dshLog = createOperationLogState();
  const nodeLog = createOperationLogState();
  let transientTimer: ReturnType<typeof setTimeout> | undefined;

  function setDshTransient(message: string) {
    if (transientTimer) clearTimeout(transientTimer);
    setDshFeedback(message);
    if (message) {
      transientTimer = setTimeout(() => {
        if (dshFeedback() === message) setDshFeedback("");
      }, 5000);
    }
  }

  // Keep selectedVersion valid when dshReleases change
  createEffect(
    () => props.snapshot()?.dshReleases,
    (releases) => {
      const list = releases ?? [];
      const current = selectedVersion();
      if (current && list.some((r) => r.version === current && !r.unsupported)) return;
      const firstValid = list.find((r) => !r.unsupported);
      setSelectedVersion(firstValid?.version ?? "");
    },
  );

  // Subscribe to Wails acquisition events for DSH and Node
  createEffect(
    () => undefined,
    () => {
      const off = Events.On("acquisition", (event) => {
        const status = event.data as OperationStatus;
        const preparation = acquisitionPreparation(status);
        if (!preparation) return;
        if (status.artifact.kind === "plugin") return;
        const kind: "node" | "dsh" = status.artifact.kind === "node" ? "node" : "dsh";
        const log = kind === "node" ? nodeLog : dshLog;
        if (status.log) {
          log.append(status.operationId, status.log);
          if (status.step === "output") return;
        }
        let message = runtimePreparationText(preparation);
        if (status.state === "active" && status.step.startsWith("detect-")) message = t("runtimes.checkingTools");
        if (status.state === "succeeded") message = t("runtimes.resultSucceeded");
        if (status.route) message += ` · ${runtimeArtifactSourceLabel(status.route)}`;
        if (status.artifact.version) message += ` · ${status.artifact.version}`;
        if (status.receivedBytes) {
          message += ` · ${formatRuntimeBytes(status.receivedBytes)}${status.hasTotal ? ` / ${formatRuntimeBytes(status.totalBytes ?? 0)}` : ""}`;
        }
        const bucket =
          status.hasTotal && status.totalBytes
            ? Math.floor(((status.receivedBytes ?? 0) / status.totalBytes) * 10)
            : Math.floor((status.receivedBytes ?? 0) / (5 * 1024 * 1024));
        log.append(
          status.operationId,
          message,
          status.state === "failed",
          `${status.state}/${status.step}/${status.route}/${bucket}`,
        );
        if (kind === "node") {
          setNodePrep(preparation);
          if (status.state !== "active") setNodeFeedback("");
        } else {
          setDshPrep(preparation);
          if (status.state !== "active") setDshFeedback("");
        }
      });
      return () => {
        off();
        if (transientTimer) clearTimeout(transientTimer);
      };
    },
  );

  const effectivePrep = (kind: "node" | "dsh"): RuntimePreparation | undefined => {
    const local = kind === "node" ? nodePrep() : dshPrep();
    if (local) return local;
    const hostPrep = (props.hostStatus() as (HostLifecycleStatus & {runtimePreparation?: RuntimePreparation}) | undefined)
      ?.runtimePreparation;
    if (hostPrep && runtimePreparationArtifactKind(hostPrep) === kind) return hostPrep;
    return undefined;
  };

  const blocked = () => props.mutationBlocked() || !props.snapshot() || installInFlight() || removalInFlight();

  function beginInstall(kind: "node" | "dsh", version?: string) {
    setActiveKind(kind);
    setInstallInFlight(true);
    props.onRuntimeBusyChange("install", true);
    setCancelPending(false);
    const initial: RuntimePreparation = {
      artifactKind: kind,
      state: "resolving-toolchain",
      operation: "none",
      targetVersion: version,
      source: "none",
      hasTotal: false,
      canCancel: false,
    };
    if (kind === "node") {
      setNodeFeedback("");
      nodeLog.clear();
      setNodePrep(initial);
    } else {
      setDshFeedback("");
      dshLog.clear();
      setDshPrep(initial);
    }
  }

  async function onInstallDsh() {
    if (blocked()) return;
    const version = selectedVersion().trim();
    if (!version) {
      setDshFeedback(t("error.noDshRelease"));
      return;
    }
    beginInstall("dsh", version);
    try {
      const next = await ManagerService.InstallRuntime(version);
      props.onAdoptSnapshot(next);
      setDshFeedback("");
      setSelectedVersion("");
    } catch (error) {
      if (!dshPrep()?.result && dshPrep()?.state !== "cancelled") {
        setDshPrep(undefined);
        setDshFeedback(managerErrorMessage(error, "error.installRuntime"));
      }
      console.error("Could not install DSH runtime", error);
    } finally {
      setInstallInFlight(false);
      setCancelPending(false);
      props.onRuntimeBusyChange("install", false);
    }
  }

  async function onRefreshReleases() {
    if (blocked() || releasesLoading()) return;
    setReleasesLoading(true);
    setDshFeedback("");
    try {
      const next = await ManagerService.RefreshDSHReleases();
      props.onAdoptSnapshot(next);
    } catch (error) {
      setDshFeedback(managerErrorMessage(error, "error.refreshDshReleases"));
    } finally {
      setReleasesLoading(false);
    }
  }

  async function onRemoveDsh(id: string, version: string) {
    if (blocked()) return;
    setRemovalInFlight(true);
    props.onRuntimeBusyChange("removal", true);
    setDshFeedback("");
    try {
      const next = await ManagerService.RemoveRuntime(id);
      setDshPrep(undefined);
      dshLog.clear();
      props.onAdoptSnapshot(next);
      setDshTransient(t("feedback.removedRuntime", {version}));
    } catch (error) {
      setDshFeedback(managerErrorMessage(error, "error.removeRuntime"));
      console.error("Could not remove DSH runtime", error);
    } finally {
      setRemovalInFlight(false);
      props.onRuntimeBusyChange("removal", false);
    }
  }

  async function onInstallNode() {
    if (blocked()) return;
    beginInstall("node");
    try {
      const next = await ManagerService.InstallLatestNode();
      props.onAdoptSnapshot(next);
      setNodeFeedback("");
    } catch (error) {
      if (!nodePrep()?.result && nodePrep()?.state !== "cancelled") {
        setNodePrep(undefined);
        setNodeFeedback(managerErrorMessage(error, "error.installNode"));
      }
    } finally {
      setInstallInFlight(false);
      setCancelPending(false);
      props.onRuntimeBusyChange("install", false);
    }
  }

  async function onRemoveNode(id: string) {
    if (blocked()) return;
    setRemovalInFlight(true);
    props.onRuntimeBusyChange("removal", true);
    setNodeFeedback("");
    try {
      const next = await ManagerService.RemoveNode(id);
      setNodePrep(undefined);
      nodeLog.clear();
      props.onAdoptSnapshot(next);
    } catch (error) {
      setNodeFeedback(managerErrorMessage(error, "error.removeNode"));
    } finally {
      setRemovalInFlight(false);
      props.onRuntimeBusyChange("removal", false);
    }
  }

  async function onCancelPreparation() {
    if (!installInFlight() || cancelPending()) return;
    setCancelPending(true);
    try {
      await ManagerService.CancelRuntime();
    } catch (error) {
      setCancelPending(false);
      const msg = managerErrorMessage(error, "error.cancelRuntime");
      if (activeKind() === "node") setNodeFeedback(msg);
      else setDshFeedback(msg);
      console.error("Could not cancel runtime preparation", error);
    }
  }

  function renderPreparationCard(kind: "node" | "dsh") {
    const prep = () => effectivePrep(kind);
    const log = kind === "node" ? nodeLog : dshLog;
    const prefix = kind === "node" ? "manager-node" : "manager-dsh";
    return (
      <Show when={prep()}>
        {(p) => {
          const cancelling = () => cancelPending() && installInFlight() && activeKind() === kind;
          const detail = () => (cancelling() ? t("runtimes.cancelling") : runtimePreparationText(p()));
          const hasProgress = () => p().hasTotal && (p().totalBytes ?? 0) > 0;
          const active = () => p().state !== "installed" && p().state !== "failed" && p().state !== "cancelled";
          const pct = () => runtimePreparationProgressPercent(p());
          const progressClass = () =>
            `progress-track${
              p().state === "installed"
                ? " complete"
                : p().state === "failed"
                  ? " failed"
                  : active() && !hasProgress()
                    ? " indeterminate"
                    : ""
            }`;
          const fillStyle = () => {
            if (hasProgress() && pct() !== undefined) return {"--progress": `${pct()}%`};
            if (p().state === "installed") return {"--progress": "100%"};
            return undefined;
          };
          const metaText = () => {
            const parts = [
              kind === "node" ? "Node" : "DSH",
              p().targetVersion ? `${t("field.version")}: ${p().targetVersion}` : "",
              p().source !== "none" ? runtimeArtifactSourceLabel(p().source) : "",
            ].filter(Boolean);
            const percentage = pct();
            if (percentage !== undefined) parts.push(`${percentage}%`);
            if (hasProgress()) {
              parts.push(`${formatRuntimeBytes(p().receivedBytes ?? 0)} / ${formatRuntimeBytes(p().totalBytes ?? 0)}`);
            }
            if (p().result) {
              if (p().result!.succeeded) parts.push(t("runtimes.resultSucceeded"));
              else if (p().state === "cancelled") parts.push(t("runtimes.resultCancelled"));
              else if (p().result!.failure?.retryable) parts.push(t("runtimes.resultFailedRetryable"));
              else parts.push(t("runtimes.resultFailed"));
            }
            return parts.join(" · ");
          };
          return (
            <div id={`${prefix}-preparation`} class="row runtime-preparation">
              <div class="row-main">
                <strong>{t(kind === "node" ? "runtimes.nodePreparation" : "runtimes.dshPreparation")}</strong>
                <p id={`${prefix}-preparation-detail`} aria-live="polite">
                  {detail()}
                </p>
              </div>
              <div class="row-trail">
                <Show when={p().canCancel && installInFlight()}>
                  <Button
                    id={`${prefix}-cancel`}
                    size="compact"
                    disabled={cancelling()}
                    onClick={() => void onCancelPreparation()}
                  >
                    {t(cancelling() ? "runtimes.cancelling" : "common.cancel")}
                  </Button>
                </Show>
              </div>
              <div
                id={`${prefix}-preparation-progress`}
                class={progressClass()}
                role="progressbar"
                aria-label={t("runtimes.preparationProgress")}
                aria-valuemin={0}
                aria-valuemax={100}
                aria-valuenow={
                  hasProgress() && pct() !== undefined
                    ? pct()
                    : p().state === "installed"
                      ? 100
                      : undefined
                }
                aria-valuetext={hasProgress() && pct() !== undefined ? `${detail()} ${pct()}%` : detail()}
              >
                <span id={`${prefix}-preparation-progress-fill`} style={fillStyle()} />
              </div>
              <p id={`${prefix}-preparation-meta`} class="note">
                {metaText()}
              </p>
              <OperationLogView state={log.state} />
            </div>
          );
        }}
      </Show>
    );
  }

  const runtimes = () => props.snapshot()?.runtimes ?? [];
  const releases = () => props.snapshot()?.dshReleases ?? [];
  const nodes = () => props.snapshot()?.nodes ?? [];
  const systemNode = () => props.snapshot()?.systemNode;
  const alreadyInstalledRelease = () =>
    Boolean(selectedVersion() && runtimes().some((r) => r.version === selectedVersion() && r.installed));

  return (
    <>
      <CapabilityNotice capability="runtimeInstall" />

      <div id="manager-dsh-group" class="runtime-group">
        <SettingsSection title={t("runtimes.dsh")}>
          <SettingsGroup>
            <div id="manager-runtimes" class="rows">
              <Show when={runtimes().length === 0}>
                <p class="empty">{t("runtimes.noRuntimes")}</p>
              </Show>
              <For each={runtimes()}>
                {(item) => {
                  const selected = () => item.id === props.snapshot()?.configured?.runtimeId;
                  const protectedRuntime = () =>
                    [props.snapshot()?.configured, props.snapshot()?.current, props.snapshot()?.knownGood].some(
                      (target) => target?.runtimeId === item.id,
                    );
                  const detail = () => {
                    const artifactSource =
                      item.installSource && item.installSource !== "none"
                        ? runtimeArtifactSourceLabel(item.installSource)
                        : "";
                    return [
                      item.unsupported ? t("value.unsupportedRuntime") : "",
                      runtimeSourceLabel(item.source),
                      t(item.installed ? "value.verified" : "value.unverified"),
                      artifactSource,
                    ]
                      .filter(Boolean)
                      .join(" · ");
                  };
                  return (
                    <div class={`row${selected() ? " is-selected" : ""}`}>
                      <div class="row-main">
                        <strong>
                          {item.version}
                          <Show when={selected()}>
                            <Tag>{t("action.selected")}</Tag>
                          </Show>
                        </strong>
                        <span>{detail()}</span>
                      </div>
                      <Show when={!selected() && item.installed && !item.unsupported && props.snapshot()?.configured}>
                        <Button
                          disabled={blocked()}
                          onClick={() => props.onEditEnvironment({...props.snapshot()!.configured!, runtimeId: item.id})}
                        >
                          {t("action.switch")}
                        </Button>
                      </Show>
                      <Show when={item.removable}>
                        <Button
                          class="button-secondary"
                          disabled={blocked() || protectedRuntime()}
                          onClick={() => void onRemoveDsh(item.id, item.version)}
                        >
                          {t("action.remove")}
                        </Button>
                      </Show>
                    </div>
                  );
                }}
              </For>
            </div>

            {renderPreparationCard("dsh")}

            <div class="row row-foot runtime-install-card">
              <select
                id="manager-runtime-version"
                class="row-main"
                aria-label={t("field.version")}
                value={selectedVersion()}
                disabled={blocked() || releasesLoading() || releases().length === 0}
                onChange={(e) => setSelectedVersion(e.currentTarget.value)}
              >
                <Show when={releases().length === 0}>
                  <option value="">
                    {t(releasesLoading() ? "startup.fetchingReleases" : "runtimes.fetchFirst")}
                  </option>
                </Show>
                <For each={releases()}>
                  {(release) => {
                    const installed = () => runtimes().some((r) => r.version === release.version && r.installed);
                    return (
                      <option value={release.version} disabled={Boolean(release.unsupported)}>
                        {`${release.version} · ${t(installed() ? "startup.localInstalled" : "startup.remoteDownload")}${release.tags?.length ? ` · ${release.tags.join(", ")}` : ""}${release.unsupported ? ` · ${t("value.unsupportedRuntime")}` : ""}`}
                      </option>
                    );
                  }}
                </For>
              </select>
              <div class="row-trail">
                <Button
                  id="manager-dsh-refresh"
                  disabled={blocked() || releasesLoading()}
                  onClick={() => void onRefreshReleases()}
                >
                  {t(releasesLoading() ? "startup.fetchingReleases" : "action.refresh")}
                </Button>
                <Button
                  id="manager-runtime-install"
                  variant="primary"
                  disabled={blocked() || releasesLoading() || !selectedVersion() || alreadyInstalledRelease()}
                  onClick={() => void onInstallDsh()}
                >
                  {t("action.download")}
                </Button>
              </div>
            </div>
          </SettingsGroup>
          <Show when={dshFeedback()}>
            <p class="result" role="status">
              {dshFeedback()}
            </p>
          </Show>
        </SettingsSection>
      </div>

      <div id="manager-node-group" class="runtime-group">
        <SettingsSection title={t("runtimes.node")}>
          <SettingsGroup>
            <div id="manager-nodes" class="rows">
              <Show when={systemNode()}>
                {(sys) => {
                  const selectedSystemNode = () =>
                    props.snapshot()?.configured?.node.kind === NodeSelectionKind.NodeSelectionSystem;
                  return (
                    <div class={`row${selectedSystemNode() ? " is-selected" : ""}`}>
                      <div class="row-main">
                        <strong>
                          {`${t("runtimes.systemNode")} ${sys().version}`}
                          <Show when={selectedSystemNode()}>
                            <Tag>{t("action.selected")}</Tag>
                          </Show>
                        </strong>
                        <span>{`${t("value.system")} · ${t("value.verified")}`}</span>
                      </div>
                      <Show when={!selectedSystemNode() && props.snapshot()?.configured}>
                        <Button
                          disabled={blocked()}
                          onClick={() =>
                            props.onEditEnvironment({
                              ...props.snapshot()!.configured!,
                              node: {kind: NodeSelectionKind.NodeSelectionSystem},
                            })
                          }
                        >
                          {t("action.switch")}
                        </Button>
                      </Show>
                    </div>
                  );
                }}
              </Show>

              <Show when={nodes().length === 0}>
                <p class="empty">{t("runtimes.noNodes")}</p>
              </Show>

              <For each={nodes()}>
                {(item) => {
                  const selectedNode = () =>
                    props.snapshot()?.configured?.node.kind === NodeSelectionKind.NodeSelectionManaged &&
                    props.snapshot()?.configured?.node.installationId === item.id;
                  const protectedNode = () =>
                    [props.snapshot()?.configured, props.snapshot()?.current, props.snapshot()?.knownGood].some(
                      (target) =>
                        target?.node.kind === NodeSelectionKind.NodeSelectionManaged &&
                        target.node.installationId === item.id,
                    );
                  return (
                    <div class={`row${selectedNode() ? " is-selected" : ""}`}>
                      <div class="row-main">
                        <strong>
                          {item.version}
                          <Show when={selectedNode()}>
                            <Tag>{t("action.selected")}</Tag>
                          </Show>
                        </strong>
                        <span>
                          {[
                            t("value.installed"),
                            runtimeArtifactSourceLabel(item.installSource),
                            t(item.verified ? "value.verified" : "value.unverified"),
                          ].join(" · ")}
                        </span>
                      </div>
                      <Show when={!selectedNode() && item.installed && props.snapshot()?.configured}>
                        <Button
                          disabled={blocked()}
                          onClick={() =>
                            props.onEditEnvironment({
                              ...props.snapshot()!.configured!,
                              node: {kind: NodeSelectionKind.NodeSelectionManaged, installationId: item.id},
                            })
                          }
                        >
                          {t("action.switch")}
                        </Button>
                      </Show>
                      <Show when={item.removable}>
                        <Button
                          class="button-secondary"
                          disabled={blocked() || protectedNode()}
                          onClick={() => void onRemoveNode(item.id)}
                        >
                          {t("action.remove")}
                        </Button>
                      </Show>
                    </div>
                  );
                }}
              </For>
            </div>

            {renderPreparationCard("node")}

            <div class="row row-foot runtime-install-card node-install-card">
              <div class="row-trail">
                <Button
                  id="manager-node-install"
                  variant="primary"
                  disabled={blocked()}
                  onClick={() => void onInstallNode()}
                >
                  {t("runtimes.downloadLatestNode")}
                </Button>
              </div>
            </div>
          </SettingsGroup>
          <Show when={nodeFeedback()}>
            <p class="result" role="status">
              {nodeFeedback()}
            </p>
          </Show>
        </SettingsSection>
      </div>

      <SettingsSection title={t("general.startupSection")}>
        <SettingsGroup>
          <SettingRow
            title={<label for="settings-automatic-runtime-rollback">{t("points.failurePolicy")}</label>}
            detail={t("points.policyHelp")}
            trail={
              <select
                id="settings-automatic-runtime-rollback"
                value={rollback()}
                disabled={rollbackBusy()}
                onChange={(e) => void onRollbackChange(e.currentTarget.value as "automatic" | "choose")}
              >
                <option value="automatic">{t("points.policyAuto")}</option>
                <option value="choose">{t("points.policyChoose")}</option>
              </select>
            }
          />
        </SettingsGroup>
        <Show when={rollbackFeedback()}>
          <p class="result" role="status">
            {rollbackFeedback()}
          </p>
        </Show>
      </SettingsSection>
    </>
  );
}
