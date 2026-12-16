import {Events} from "@wailsio/runtime";
import {createEffect, createSignal, Show} from "solid-js";
import {HostService, SettingsService} from "../../../../bindings/github.com/local/dsh-work/internal/desktopclient";
import {
  UpdateAction,
  UpdateInstallMode,
  UpdatePhase,
  type UpdateSnapshot,
} from "../../../../bindings/github.com/local/dsh-work/internal/daemon/models";
import {UpdateChannel} from "../../../../bindings/github.com/local/dsh-work/internal/settings";
import {formatRuntimeBytes} from "../../../acquisition-view";
import {useLocale} from "../../../core/reactive/solid";
import {copyReport, latestProblem} from "../../../diagnostics";
import {Button, SettingRow, SettingsGroup} from "../../../design-system/primitives/index";

export interface AboutPageHandle {
  refresh: () => Promise<void>;
  triggerUpdateAction: () => Promise<void>;
}

export interface AboutPageProps {
  onUpdateBadgeChange: (visible: boolean) => void;
  onRegisterHandle?: (handle: AboutPageHandle) => void;
}

function actionForPhase(phase: UpdatePhase): UpdateAction | undefined {
  switch (phase) {
    case UpdatePhase.UpdateAvailable:
      return UpdateAction.UpdateActionDownload;
    case UpdatePhase.UpdateReady:
      return UpdateAction.UpdateActionInstall;
    case UpdatePhase.UpdateIdle:
    case UpdatePhase.UpdateUpToDate:
    case UpdatePhase.UpdateError:
      return UpdateAction.UpdateActionCheck;
    default:
      return undefined;
  }
}

export function AboutPage(props: AboutPageProps) {
  const {t} = useLocale();
  const [updateState, setUpdateState] = createSignal<UpdateSnapshot>({
    phase: UpdatePhase.UpdateUnconfigured,
    currentVersion: __APP_VERSION__,
    installMode: UpdateInstallMode.UpdateInstallNone,
  });
  const [selectedChannel, setSelectedChannel] = createSignal<string>(UpdateChannel.UpdateChannelStable);
  const [channelBusy, setChannelBusy] = createSignal(false);
  const [channelFailed, setChannelFailed] = createSignal(false);
  const [actionBusy, setActionBusy] = createSignal(false);
  const [copyStatus, setCopyStatus] = createSignal("");
  const installedVersion = () => updateState().currentVersion || __APP_VERSION__;

  function applyUpdateState(next: UpdateSnapshot) {
    setUpdateState(next);
    if (next.selectedChannel) setSelectedChannel(next.selectedChannel);
    props.onUpdateBadgeChange(next.phase === UpdatePhase.UpdateReady);
  }

  async function refresh() {
    try {
      const next = (await HostService.GetUpdateState()) as unknown as UpdateSnapshot;
      applyUpdateState(next);
    } catch {
      // Unconfigured or offline update service leaves the initial state.
    }
  }

  async function performUpdateAction() {
    const state = updateState();
    const action = actionForPhase(state.phase);
    if (!action || actionBusy() || actionDisabled()) return;
    setActionBusy(true);
    try {
      const next = (await HostService.UpdateAction(action)) as unknown as UpdateSnapshot;
      applyUpdateState(next);
    } catch (error) {
      console.error("Could not start application update", error);
      setUpdateState({...state, phase: UpdatePhase.UpdateError, errorCode: ""});
    } finally {
      setActionBusy(false);
    }
  }

  async function switchChannel(next: string) {
    if (channelBusy() || next === selectedChannel()) return;
    const previous = selectedChannel();
    setChannelBusy(true);
    setChannelFailed(false);
    try {
      const values = await SettingsService.SetUpdateChannel(next as UpdateChannel);
      setSelectedChannel(values.updateChannel);
      const snapshot = (await HostService.GetUpdateState()) as unknown as UpdateSnapshot;
      applyUpdateState(snapshot);
    } catch (error) {
      console.error("Could not switch update channel", error);
      setSelectedChannel(previous);
      setChannelFailed(true);
      try {
        const snapshot = (await HostService.GetUpdateState()) as unknown as UpdateSnapshot;
        applyUpdateState(snapshot);
      } catch {
        // Keep current update state if refresh also fails.
      }
    } finally {
      setChannelBusy(false);
    }
  }

  async function onCopyDiagnostics() {
    try {
      await copyReport(await latestProblem());
      setCopyStatus(t("logs.copied"));
      window.setTimeout(() => {
        if (copyStatus() === t("logs.copied")) setCopyStatus("");
      }, 3000);
    } catch {
      setCopyStatus(t("logs.copyFailed"));
    }
  }

  createEffect(
    () => undefined,
    () => {
      props.onRegisterHandle?.({refresh, triggerUpdateAction: performUpdateAction});
      const off = Events.On("update-state", (event) => {
        if (event?.data && typeof event.data === "object") applyUpdateState(event.data as UpdateSnapshot);
      });
      return () => off();
    },
  );

  const channelLabel = (channel: string) => {
    switch (channel) {
      case UpdateChannel.UpdateChannelBeta:
        return t("about.update.channelBeta");
      case UpdateChannel.UpdateChannelNightly:
        return t("about.update.channelNightly");
      case UpdateChannel.UpdateChannelStable:
        return t("about.update.channelStable");
      default:
        return channel;
    }
  };

  const updateStatusText = () => {
    const state = updateState();
    const target = state.targetVersion || "";
    switch (state.phase) {
      case UpdatePhase.UpdateChecking:
        return t("about.update.checking");
      case UpdatePhase.UpdateUpToDate:
        return t("about.update.upToDate");
      case UpdatePhase.UpdateAvailable:
        return t("about.update.available", {version: target});
      case UpdatePhase.UpdateDownloading:
        return t("about.update.downloading", {version: target});
      case UpdatePhase.UpdateVerifying:
        return t("about.update.verifying", {version: target});
      case UpdatePhase.UpdateReady:
        return state.errorCode === "shutdown"
          ? t("about.update.shutdownDeferred")
          : t("about.update.ready", {version: target});
      case UpdatePhase.UpdateInstalling:
        return t("about.update.installing");
      case UpdatePhase.UpdateError:
        if (state.errorCode === "check") return t("about.update.errorCheck");
        if (state.errorCode === "download") return t("about.update.errorDownload");
        if (state.errorCode === "verify") return t("about.update.errorVerify");
        if (state.errorCode === "install") return t("about.update.errorInstall");
        return t("about.update.error");
      case UpdatePhase.UpdateUnconfigured:
        return t("about.update.unconfigured");
      default:
        return t("about.update.check");
    }
  };

  const channelDetailText = () => {
    const state = updateState();
    if (channelFailed()) return t("about.update.channelError");
    if (state.buildChannel) {
      return t("about.update.channelDetail", {
        version: installedVersion(),
        channel: channelLabel(state.buildChannel),
      });
    }
    return t("about.update.channelInstalled", {version: installedVersion()});
  };

  const showProgress = () => {
    const phase = updateState().phase;
    return phase === UpdatePhase.UpdateDownloading || phase === UpdatePhase.UpdateVerifying;
  };

  const progressValue = () => {
    const received = Math.max(0, updateState().receivedBytes ?? 0);
    const total = Math.max(0, updateState().totalBytes ?? 0);
    return total > 0 ? Math.min(100, Math.round((received / total) * 100)) : undefined;
  };

  const progressMeta = () => {
    const received = Math.max(0, updateState().receivedBytes ?? 0);
    const total = Math.max(0, updateState().totalBytes ?? 0);
    return total > 0
      ? `${formatRuntimeBytes(received)} / ${formatRuntimeBytes(total)}`
      : formatRuntimeBytes(received);
  };

  const lastCheckedText = () => {
    const raw = updateState().lastCheckedAt;
    if (!raw) return "";
    const checked = new Date(raw);
    return Number.isNaN(checked.valueOf()) ? "" : t("about.update.lastChecked", {time: checked.toLocaleString()});
  };

  const actionLabel = () => {
    const state = updateState();
    const action = actionForPhase(state.phase);
    if (state.phase === UpdatePhase.UpdateReady && state.installMode === UpdateInstallMode.UpdateInstallInstaller) {
      return t("about.update.openInstaller");
    }
    if (action === UpdateAction.UpdateActionDownload) return t("about.update.download");
    if (action === UpdateAction.UpdateActionInstall) return t("about.update.install");
    if (state.phase === UpdatePhase.UpdateError) return t("about.update.retry");
    return t("about.update.check");
  };

  const actionDisabled = () => {
    const phase = updateState().phase;
    return (
      actionBusy() ||
      actionForPhase(phase) === undefined ||
      phase === UpdatePhase.UpdateUnconfigured ||
      phase === UpdatePhase.UpdateChecking ||
      phase === UpdatePhase.UpdateDownloading ||
      phase === UpdatePhase.UpdateVerifying ||
      phase === UpdatePhase.UpdateInstalling
    );
  };

  const channelDisabled = () => {
    const phase = updateState().phase;
    return channelBusy() || phase === UpdatePhase.UpdateUnconfigured || phase === UpdatePhase.UpdateInstalling;
  };

  return (
    <>
      <section class="section" aria-labelledby="about-product-title">
        <div class="section-head">
          <h2 id="about-product-title" class="about-brand">
            <img class="brand-mark" src="/branding/dsh-work-mark-black.png" alt="" />
            DSH Work
          </h2>
          <Button id="about-copy" onClick={() => void onCopyDiagnostics()}>
            {t("startup.copyDiagnostics")}
          </Button>
        </div>
        <SettingsGroup>
          <SettingRow
            title={<span id="about-version">{`DSH Work ${installedVersion()}`}</span>}
            detail={<span id="about-description">{t("about.description")}</span>}
            trail={
              <a
                class="button button-quiet"
                href="https://github.com/deepseek-ai/deepseek-harness"
                target="_blank"
                rel="noreferrer"
              >
                {t("about.help")}
              </a>
            }
          />
          <SettingRow
            title={t("general.quickStart")}
            detail={t("general.quickStartDetail")}
            trail={
              <Button
                id="settings-open-quickstart"
                onClick={() => window.dispatchEvent(new CustomEvent("dsh-work:open-quickstart"))}
              >
                {t("general.quickStartAction")}
              </Button>
            }
          />
        </SettingsGroup>
        <p id="about-result" class="result" role="status">
          {copyStatus()}
        </p>
      </section>

      <section class="section about-update-card" aria-labelledby="about-update-title">
        <div class="section-head">
          <h2 id="about-update-title">{t("about.updateTitle")}</h2>
          <span id="about-update-target" class="note mono">
            {updateState().targetVersion ? `v${updateState().targetVersion}` : ""}
          </span>
        </div>
        <SettingsGroup>
          <SettingRow
            title={<label for="about-update-channel">{t("about.update.channel")}</label>}
            detail={
              <span id="about-update-channel-detail" role="status" aria-live="polite">
                {channelDetailText()}
              </span>
            }
            trail={
              <select
                id="about-update-channel"
                value={selectedChannel()}
                disabled={channelDisabled()}
                onChange={(e) => void switchChannel(e.currentTarget.value)}
              >
                <option value={UpdateChannel.UpdateChannelStable}>{t("about.update.channelStable")}</option>
                <option value={UpdateChannel.UpdateChannelBeta}>{t("about.update.channelBeta")}</option>
                <option value={UpdateChannel.UpdateChannelNightly}>{t("about.update.channelNightly")}</option>
              </select>
            }
          />
          <div class="row">
            <div class="row-main">
              <p id="about-update-status" role="status" aria-live="polite">
                {updateStatusText()}
              </p>
              <Show when={showProgress()}>
                <progress
                  id="about-update-progress"
                  max="100"
                  value={progressValue()}
                  aria-label={t("about.updateProgress")}
                />
                <p id="about-update-progress-meta">{progressMeta()}</p>
              </Show>
              <span id="about-update-last-checked">{lastCheckedText()}</span>
            </div>
            <div class="row-trail">
              <Button
                id="about-update-action"
                variant="primary"
                disabled={actionDisabled()}
                onClick={() => void performUpdateAction()}
              >
                {actionLabel()}
              </Button>
            </div>
          </div>
        </SettingsGroup>
      </section>
    </>
  );
}
