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
import {Button, Icon, SwitchControl} from "../../design-system/primitives/index";
import {
  defaultSetupAddonSelections,
  resolveSetupAddonVisibility,
  type SetupAddonSelections,
  type SetupComputerMode,
} from "../../first-run-setup";
import {openMacPermissionDialogIfNeeded} from "../permissions/MacPermissionDialog";
import "./quickstart.css";

export interface QuickStartOverlayProps {
  onDismiss: () => void;
  reopened?: boolean;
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

  const onKeyDown = (event: KeyboardEvent) => {
    if (event.key === "Escape" && !busy()) {
      event.preventDefault();
      void handleSkip();
    }
  };
  window.addEventListener("keydown", onKeyDown);
  onCleanup(() => window.removeEventListener("keydown", onKeyDown));

  const visibility = () => resolveSetupAddonVisibility(capabilities(), selections());

  function updateSelections(patch: Partial<SetupAddonSelections>) {
    setSelections((prev) => ({...prev, ...patch}));
  }

  function handleCardClick(event: MouseEvent, toggle: () => void) {
    if (busy()) return;
    if (event.target instanceof Element && event.target.closest(".switch, input, button, a")) return;
    toggle();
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
    if (props.reopened) {
      props.onDismiss();
      return;
    }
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

    let computerControlEnabled = false;
    if (current.computerControl) {
      try {
        await AutomationService.SetComputerEngine(current.computerMode);
        await AutomationService.SetAutomationEnabled("computer", true);
        computerControlEnabled = true;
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

    // On macOS, wait for the optional permission guide before restarting or
    // dismissing Quick Start so the dialog is never interrupted mid-grant.
    if (computerControlEnabled && !disposed) {
      try {
        await openMacPermissionDialogIfNeeded();
      } catch (error) {
        console.warn("macOS permission guide could not be opened:", error);
      }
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

  const computerBadgeKey = () =>
    selections().computerControl && selections().computerMode === "auv"
      ? "setup.badge.onDemand"
      : "setup.badge.builtIn";

  return (
    <section
      id="quickstart-overlay"
      class="quickstart-overlay"
      role="dialog"
      aria-modal="true"
      aria-labelledby="quickstart-title"
    >
      <div class="quickstart-panel">
        <header class="qs-hero">
          <div class="qs-hero-mark" aria-hidden="true">
            <img src="/branding/dsh-work-appicon.png" alt="DSH Work" />
          </div>
          <h1 id="quickstart-title">{t("setup.title")}</h1>
          <p class="qs-subtitle">{t("setup.subtitle")}</p>
        </header>

        <div class="qs-cards" aria-label={t("setup.addonsLabel")}>
          <Show when={visibility().showEmbeddedBrowser}>
            <div class={selections().embeddedBrowser ? "qs-card is-selected" : "qs-card"}>
              <div
                class="qs-card-head"
                onClick={(e) => handleCardClick(e, () => updateSelections({embeddedBrowser: !selections().embeddedBrowser}))}
              >
                <div class="qs-card-icon" aria-hidden="true">
                  <Icon name="globe" />
                </div>
                <div class="qs-card-body">
                  <div class="qs-card-title-row">
                    <strong>{t("setup.addon.browser.title")}</strong>
                    <span class="qs-pill">{t("setup.badge.downloadSize")}</span>
                  </div>
                  <p class="qs-card-desc">{t("setup.addon.browser.detail")}</p>
                </div>
                <div class="qs-card-toggle">
                  <SwitchControl
                    id="quickstart-addon-browser"
                    checked={selections().embeddedBrowser}
                    disabled={busy()}
                    ariaLabel={t("setup.addon.browser.title")}
                    onChange={(checked) => updateSelections({embeddedBrowser: checked})}
                  />
                </div>
              </div>
            </div>
          </Show>

          <div class={selections().computerControl ? "qs-card is-selected" : "qs-card"}>
            <div
              class="qs-card-head"
              onClick={(e) => handleCardClick(e, () => updateSelections({computerControl: !selections().computerControl}))}
            >
              <div class="qs-card-icon" aria-hidden="true">
                <Icon name="monitor" />
              </div>
              <div class="qs-card-body">
                <div class="qs-card-title-row">
                  <strong>{t("setup.addon.computer.title")}</strong>
                  <span class="qs-pill">{t(computerBadgeKey())}</span>
                </div>
                <p class="qs-card-desc">{t("setup.addon.computer.detail")}</p>
              </div>
              <div class="qs-card-toggle">
                <SwitchControl
                  id="quickstart-addon-computer"
                  checked={selections().computerControl}
                  disabled={busy()}
                  ariaLabel={t("setup.addon.computer.title")}
                  onChange={(checked) => updateSelections({computerControl: checked})}
                />
              </div>
            </div>

            <Show when={visibility().showComputerModes}>
              <div
                class="qs-mode-grid"
                role="radiogroup"
                aria-label={t("setup.addon.computer.modeGroup")}
              >
                <label class={selections().computerMode === "official" ? "qs-mode-option is-active" : "qs-mode-option"}>
                  <input
                    id="quickstart-computer-mode-official"
                    type="radio"
                    name="quickstart-computer-mode"
                    value="official"
                    checked={selections().computerMode === "official"}
                    disabled={busy()}
                    onChange={() => setComputerMode("official")}
                  />
                  <span class="qs-mode-content">
                    <strong>{t("setup.addon.computer.official.title")}</strong>
                    <span>{t("setup.addon.computer.official.detail")}</span>
                  </span>
                </label>

                <label class={selections().computerMode === "auv" ? "qs-mode-option is-active" : "qs-mode-option"}>
                  <input
                    id="quickstart-computer-mode-auv"
                    type="radio"
                    name="quickstart-computer-mode"
                    value="auv"
                    checked={selections().computerMode === "auv"}
                    disabled={busy()}
                    onChange={() => setComputerMode("auv")}
                  />
                  <span class="qs-mode-content">
                    <strong>{t("setup.addon.computer.auv.title")}</strong>
                    <span>{t("setup.addon.computer.auv.detail")}</span>
                  </span>
                </label>
              </div>
            </Show>
          </div>

          <div class={selections().desktopPet ? "qs-card is-selected" : "qs-card"}>
            <div
              class="qs-card-head"
              onClick={(e) => handleCardClick(e, () => updateSelections({desktopPet: !selections().desktopPet}))}
            >
              <div class="qs-card-icon" aria-hidden="true">
                <Icon name="sparkles" />
              </div>
              <div class="qs-card-body">
                <div class="qs-card-title-row">
                  <strong>{t("setup.addon.pet.title")}</strong>
                  <span class="qs-pill">{t("setup.badge.noDownload")}</span>
                </div>
                <p class="qs-card-desc">{t("setup.addon.pet.detail")}</p>
              </div>
              <div class="qs-card-toggle">
                <SwitchControl
                  id="quickstart-addon-pet"
                  checked={selections().desktopPet}
                  disabled={busy()}
                  ariaLabel={t("setup.addon.pet.title")}
                  onChange={(checked) => updateSelections({desktopPet: checked})}
                />
              </div>
            </div>
          </div>
        </div>

        <footer class="qs-footer">
          <Show when={progressText()}>
            <p class="qs-progress" role="status" aria-live="polite">
              <Icon name="loader" class="qs-spinner" />
              <span>{progressText()}</span>
            </p>
          </Show>

          <div class="qs-actions">
            <Button
              id="quickstart-apply"
              variant="primary"
              class="qs-cta"
              disabled={busy()}
              onClick={() => void handleApply()}
            >
              {t("setup.autoStart")}
            </Button>
            <Button
              id="quickstart-skip"
              variant="quiet"
              class="qs-skip"
              disabled={busy()}
              onClick={() => void handleSkip()}
            >
              {props.reopened ? t("setup.close") : t("setup.skip")}
            </Button>
          </div>
        </footer>
      </div>
    </section>
  );
}

export function mountQuickStart(
  container: HTMLElement,
  onDismiss: () => void,
  options?: {reopened?: boolean},
): () => void {
  return render(() => <QuickStartOverlay onDismiss={onDismiss} reopened={options?.reopened} />, container);
}
