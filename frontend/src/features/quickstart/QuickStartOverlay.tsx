import {Events} from "@wailsio/runtime";
import {render} from "@solidjs/web";
import {createSignal, onCleanup, Show} from "solid-js";
import {
  AutomationService,
  EmbeddedBrowserService,
  HostService,
  PetSettingsService,
  SettingsService,
} from "../../../bindings/github.com/local/dsh-work/internal/desktopclient";
import type {InstallProgress} from "../../../bindings/github.com/local/dsh-work/internal/embeddedbrowser/distribution/models";
import {formatRuntimeBytes} from "../../acquisition-view";
import {useCapabilities, useLocale} from "../../core/reactive/solid";
import {Button, SettingRow, SettingsGroup, SwitchControl} from "../../design-system/primitives/index";
import {
  defaultSetupAddonSelections,
  resolveSetupAddonVisibility,
  type SetupAddonSelections,
  type SetupComputerMode,
} from "../../first-run-setup";
import "./quickstart.css";

export interface QuickStartOverlayProps {
  onDismiss: () => void;
}

export function QuickStartOverlay(props: QuickStartOverlayProps) {
  const {t} = useLocale();
  const capabilities = useCapabilities();

  const [selections, setSelections] = createSignal<SetupAddonSelections>(defaultSetupAddonSelections());
  const [busy, setBusy] = createSignal(false);
  const [progressText, setProgressText] = createSignal("");

  let disposed = false;
  onCleanup(() => {
    disposed = true;
  });

  const visibility = () => resolveSetupAddonVisibility(capabilities(), selections());

  function updateSelections(patch: Partial<SetupAddonSelections>) {
    setSelections((prev) => ({...prev, ...patch}));
  }

  function formatEmbeddedBrowserProgress(state: InstallProgress): string {
    switch (state.phase) {
      case "downloading": {
        const pct =
          state.percent > 0
            ? Math.min(100, Math.round(state.percent))
            : state.total > 0
              ? Math.min(100, Math.round((state.downloaded / state.total) * 100))
              : undefined;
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
      default:
        return "";
    }
  }

  async function handleSkip() {
    if (busy()) return;
    setBusy(true);
    try {
      await SettingsService.SetQuickStartCompleted(true);
    } catch (error) {
      console.warn("Failed to persist quick start completion:", error);
    } finally {
      if (!disposed) {
        setBusy(false);
        props.onDismiss();
      }
    }
  }

  async function handleApply() {
    if (busy()) return;
    setBusy(true);
    setProgressText(t("setup.applying"));

    const current = selections();
    const visible = visibility();
    let needsRestart = false;

    if (current.computerControl) {
      try {
        await AutomationService.SetComputerEngine(current.computerMode);
        await AutomationService.SetAutomationEnabled("computer", true);
        if (current.computerMode === "official") {
          needsRestart = true;
        } else if (current.computerMode === "auv") {
          await AutomationService.InstallAutomationComponent("auv", false);
        }
      } catch (error) {
        console.warn("Optional computer control setup skipped:", error);
      }
    }

    if (current.desktopPet) {
      try {
        await PetSettingsService.SetPetVisibility(true);
      } catch (error) {
        console.warn("Optional desktop pet setup skipped:", error);
      }
    }

    if (current.embeddedBrowser && visible.showEmbeddedBrowser) {
      setProgressText(t("browser.install.phase.downloading"));
      const offInstall = Events.On("embedded-browser-install", (event) => {
        if (disposed || !event?.data || typeof event.data !== "object") return;
        const text = formatEmbeddedBrowserProgress(event.data as InstallProgress);
        if (text) setProgressText(text);
      });
      try {
        await EmbeddedBrowserService.InstallComponent();
      } catch (error) {
        console.warn("Optional embedded browser install skipped:", error);
      } finally {
        offInstall();
      }
    }

    try {
      await SettingsService.SetQuickStartCompleted(true);
    } catch (error) {
      console.warn("Failed to persist quick start completion:", error);
    }

    if (needsRestart) {
      try {
        await HostService.Restart();
      } catch (error) {
        console.warn("Host restart after official computer control setup failed:", error);
      }
    }

    if (!disposed) {
      setBusy(false);
      props.onDismiss();
    }
  }

  function setComputerMode(mode: SetupComputerMode) {
    updateSelections({computerMode: mode});
  }

  return (
    <section
      id="quickstart-overlay"
      class="quickstart-overlay"
      role="dialog"
      aria-modal="true"
      aria-labelledby="quickstart-title"
    >
      <div class="quickstart-card">
        <header class="quickstart-head">
          <h1 id="quickstart-title">{t("setup.title")}</h1>
          <p class="quickstart-subtitle">{t("setup.subtitle")}</p>
        </header>

        <SettingsGroup class="quickstart-addons">
          <Show when={visibility().showEmbeddedBrowser}>
            <SettingRow
              title={t("setup.addon.browser.title")}
              detail={t("setup.addon.browser.detail")}
              trail={
                <SwitchControl
                  id="quickstart-addon-browser"
                  checked={selections().embeddedBrowser}
                  disabled={busy()}
                  ariaLabel={t("setup.addon.browser.title")}
                  onChange={(checked) => updateSelections({embeddedBrowser: checked})}
                />
              }
            />
          </Show>

          <SettingRow
            title={t("setup.addon.computer.title")}
            detail={t("setup.addon.computer.detail")}
            trail={
              <SwitchControl
                id="quickstart-addon-computer"
                checked={selections().computerControl}
                disabled={busy()}
                ariaLabel={t("setup.addon.computer.title")}
                onChange={(checked) => updateSelections({computerControl: checked})}
              />
            }
          />

          <Show when={visibility().showComputerModes}>
            <div
              class="quickstart-modes"
              role="radiogroup"
              aria-label={t("setup.addon.computer.modeGroup")}
            >
              <label class="quickstart-radio">
                <input
                  id="quickstart-computer-mode-official"
                  type="radio"
                  name="quickstart-computer-mode"
                  value="official"
                  checked={selections().computerMode === "official"}
                  disabled={busy()}
                  onChange={() => setComputerMode("official")}
                />
                <span class="row-main">
                  <strong>{t("setup.addon.computer.official.title")}</strong>
                  <p>{t("setup.addon.computer.official.detail")}</p>
                </span>
              </label>

              <label class="quickstart-radio">
                <input
                  id="quickstart-computer-mode-auv"
                  type="radio"
                  name="quickstart-computer-mode"
                  value="auv"
                  checked={selections().computerMode === "auv"}
                  disabled={busy()}
                  onChange={() => setComputerMode("auv")}
                />
                <span class="row-main">
                  <strong>{t("setup.addon.computer.auv.title")}</strong>
                  <p>{t("setup.addon.computer.auv.detail")}</p>
                </span>
              </label>
            </div>
          </Show>

          <SettingRow
            title={t("setup.addon.pet.title")}
            detail={t("setup.addon.pet.detail")}
            trail={
              <SwitchControl
                id="quickstart-addon-pet"
                checked={selections().desktopPet}
                disabled={busy()}
                ariaLabel={t("setup.addon.pet.title")}
                onChange={(checked) => updateSelections({desktopPet: checked})}
              />
            }
          />
        </SettingsGroup>

        <Show when={progressText()}>
          <p class="quickstart-progress" role="status" aria-live="polite">
            {progressText()}
          </p>
        </Show>

        <footer class="quickstart-actions">
          <Button
            id="quickstart-apply"
            variant="primary"
            disabled={busy()}
            onClick={() => void handleApply()}
          >
            {t("setup.autoStart")}
          </Button>
          <Button
            id="quickstart-skip"
            variant="quiet"
            disabled={busy()}
            onClick={() => void handleSkip()}
          >
            {t("setup.skip")}
          </Button>
        </footer>
      </div>
    </section>
  );
}

export function mountQuickStart(container: HTMLElement, onDismiss: () => void): () => void {
  return render(() => <QuickStartOverlay onDismiss={onDismiss} />, container);
}
