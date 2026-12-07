import {createEffect, createSignal, For, Show} from "solid-js";
import {SettingsService} from "../../../../bindings/github.com/local/dsh-work/internal/desktopclient";
import type {Values} from "../../../../bindings/github.com/local/dsh-work/internal/settings";
import {applyLocale, normalizeLocale} from "../../../core/i18n/index";
import {useLocale} from "../../../core/reactive/solid";
import {applyAppearance} from "../../../core/theme/appearance";
import {supportedMode, themeInfo, themes} from "../../../core/theme/registry";
import {Button, SettingRow, SettingsGroup, SettingsSection} from "../../../design-system/primitives/index";

function settingsErrorMessage(error: unknown, fallback: string): string {
  let message = "";
  if (error instanceof Error) {
    message = error.message;
  } else if (typeof error === "string") {
    message = error;
  } else if (typeof error === "object" && error !== null && "message" in error && typeof error.message === "string") {
    message = error.message;
  }
  message = message.replace(/[\r\n]+/g, " ").trim();
  return message.length > 0 && message.length <= 240 ? message : fallback;
}

export interface GeneralPageProps {
  onRegisterRefresh?: (refresh: () => Promise<boolean>) => void;
}

export function GeneralPage(props: GeneralPageProps) {
  const {locale, t} = useLocale();
  const [loaded, setLoaded] = createSignal(false);
  const [loading, setLoading] = createSignal(true);
  const [loadFailed, setLoadFailed] = createSignal(false);
  const [busy, setBusy] = createSignal(false);
  const [feedback, setFeedback] = createSignal("");
  const [rollback, setRollback] = createSignal<"automatic" | "choose">("automatic");
  const [theme, setTheme] = createSignal("dsh");
  const [mode, setMode] = createSignal("system");

  function applyValues(values: Values) {
    setRollback(values.automaticRuntimeRollback ? "automatic" : "choose");
    setTheme(values.appearance.theme);
    setMode(values.appearance.mode);
    setLoaded(true);
    setLoadFailed(false);
    setLoading(false);
  }

  async function refresh(): Promise<boolean> {
    setLoading(true);
    try {
      const values = await SettingsService.GetSettings();
      applyLocale(values.locale);
      applyValues(values);
      setFeedback("");
      return true;
    } catch (error) {
      setLoading(false);
      setLoadFailed(true);
      setFeedback(settingsErrorMessage(error, t("error.loadSettings")));
      console.error("Could not read dsh-work settings", error);
      return false;
    }
  }

  createEffect(
    () => undefined,
    () => {
      props.onRegisterRefresh?.(refresh);
    },
  );

  async function onRollbackChange(next: "automatic" | "choose") {
    if (busy()) return;
    const previous = rollback();
    setRollback(next);
    setBusy(true);
    try {
      applyValues(await SettingsService.SetAutomaticRuntimeRollback(next === "automatic"));
      setFeedback("");
    } catch (error) {
      setRollback(previous);
      setFeedback(settingsErrorMessage(error, t("error.saveSettings")));
    } finally {
      setBusy(false);
    }
  }

  async function onLocaleChange(nextRaw: string) {
    if (busy()) return;
    const next = normalizeLocale(nextRaw);
    setBusy(true);
    try {
      const values = await SettingsService.SetLocale(next);
      applyLocale(values.locale);
      applyValues(values);
      setFeedback("");
    } catch (error) {
      setFeedback(settingsErrorMessage(error, t("error.saveSettings")));
      console.error("Could not update dsh-work language", error);
    } finally {
      setBusy(false);
    }
  }

  async function onAppearanceChange(nextTheme: string, nextMode: string) {
    if (busy()) return;
    const prevTheme = theme();
    const prevMode = mode();
    setBusy(true);
    try {
      const values = await SettingsService.SetAppearance(nextTheme, supportedMode(nextTheme, nextMode));
      applyAppearance(values.appearance);
      applyValues(values);
      setFeedback("");
    } catch (error) {
      setTheme(prevTheme);
      setMode(prevMode);
      setFeedback(settingsErrorMessage(error, t("error.saveSettings")));
      console.error("Could not update dsh-work appearance", error);
    } finally {
      setBusy(false);
    }
  }

  const supportedModes = () => themeInfo(theme()).modes;

  return (
    <>
      <Show when={loaded()}>
        <div class="settings-list">
          <SettingsSection title={t("general.startupSection")}>
            <SettingsGroup>
              <SettingRow
                title={<label for="settings-automatic-runtime-rollback">{t("points.failurePolicy")}</label>}
                detail={t("points.policyHelp")}
                trail={
                  <select
                    id="settings-automatic-runtime-rollback"
                    value={rollback()}
                    disabled={busy()}
                    onChange={(e) => void onRollbackChange(e.currentTarget.value as "automatic" | "choose")}
                  >
                    <option value="automatic">{t("points.policyAuto")}</option>
                    <option value="choose">{t("points.policyChoose")}</option>
                  </select>
                }
              />
              <SettingRow
                title={t("general.quickStart")}
                detail={t("general.quickStartDetail")}
                trail={
                  <Button
                    id="settings-open-quickstart"
                    disabled={busy()}
                    onClick={() => window.dispatchEvent(new CustomEvent("dsh-work:open-quickstart"))}
                  >
                    {t("general.quickStartAction")}
                  </Button>
                }
              />
            </SettingsGroup>
          </SettingsSection>

          <SettingsSection title={t("general.interfaceSection")}>
            <SettingsGroup>
              <SettingRow
                title={<label for="settings-locale">{t("general.language")}</label>}
                trail={
                  <select
                    id="settings-locale"
                    value={locale()}
                    disabled={busy()}
                    onChange={(e) => void onLocaleChange(e.currentTarget.value)}
                  >
                    <option value="en">{t("locale.english")}</option>
                    <option value="zh-CN">{t("locale.chinese")}</option>
                    <option value="ja-JP">{t("locale.japanese")}</option>
                  </select>
                }
              />
              <SettingRow
                title={<label for="settings-appearance-theme">{t("general.theme")}</label>}
                trail={
                  <select
                    id="settings-appearance-theme"
                    value={theme()}
                    disabled={busy()}
                    onChange={(e) => void onAppearanceChange(e.currentTarget.value, mode())}
                  >
                    <For each={themes}>
                      {(item) => <option value={item.id}>{t(item.label)}</option>}
                    </For>
                  </select>
                }
              />
              <SettingRow
                title={<label for="settings-appearance-mode">{t("general.appearance")}</label>}
                trail={
                  <select
                    id="settings-appearance-mode"
                    value={mode()}
                    disabled={busy()}
                    onChange={(e) => void onAppearanceChange(theme(), e.currentTarget.value)}
                  >
                    <option value="system" disabled={!supportedModes().includes("system")}>
                      {t("appearance.system")}
                    </option>
                    <option value="light" disabled={!supportedModes().includes("light")}>
                      {t("appearance.light")}
                    </option>
                    <option value="dark" disabled={!supportedModes().includes("dark")}>
                      {t("appearance.dark")}
                    </option>
                  </select>
                }
              />
            </SettingsGroup>
          </SettingsSection>
        </div>
      </Show>

      <Show when={loadFailed()}>
        <Button disabled={loading()} onClick={() => void refresh()}>
          {t("common.retry")}
        </Button>
      </Show>

      <p
        id="settings-general-status"
        class={feedback() ? "result" : loading() && !loaded() ? "note" : "sr-only"}
        role="status"
        aria-live="polite"
      >
        {feedback() || (loading() && !loaded() ? t("view.loading") : "")}
      </p>
    </>
  );
}
