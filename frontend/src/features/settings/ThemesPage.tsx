import {createSignal, For, Show} from "solid-js";
import {SettingsService} from "../../../bindings/github.com/local/dsh-work/internal/desktopclient";
import {useAppearance, useLocale} from "../../core/reactive/solid";
import {applyAppearance, registerCustomTheme} from "../../core/theme/appearance";
import {validateThemeManifest, type ThemeMode} from "../../core/theme/manifest";
import {supportedMode, themeCategories, themeInfo, themes, type ThemeCategory} from "../../core/theme/registry";
import {Button, SettingRow, SettingsGroup, SettingsSection} from "../../design-system/primitives/index";

type ThemeFilter = "all" | ThemeCategory;

export function ThemesPage() {
  const {t} = useLocale();
  const appearance = useAppearance();
  const [saving, setSaving] = createSignal(false);
  const [status, setStatus] = createSignal("");
  const [filter, setFilter] = createSignal<ThemeFilter>("all");
  let fileRef: HTMLInputElement | undefined;

  async function selectAppearance(nextTheme: string, nextMode?: ThemeMode) {
    if (saving()) return;
    const mode = supportedMode(nextTheme, nextMode ?? appearance().mode);
    setSaving(true);
    setStatus("");
    try {
      await SettingsService.SetAppearance(nextTheme, mode);
      applyAppearance({theme: nextTheme, mode});
    } catch {
      setStatus(t("error.saveSettings"));
    } finally {
      setSaving(false);
    }
  }

  async function onImportFile(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const file = input.files?.[0];
    input.value = "";
    if (!file) return;
    try {
      const parsed = JSON.parse(await file.text());
      if (!validateThemeManifest(parsed)) {
        setStatus(t("themes.importInvalid"));
        return;
      }
      registerCustomTheme(parsed);
      applyAppearance({theme: parsed.id, mode: parsed.modes[0]});
      setStatus(t("themes.importApplied"));
    } catch {
      setStatus(t("themes.importInvalid"));
    }
  }

  const activeModes = () => themeInfo(appearance().theme).modes;
  const visibleThemes = () => {
    const current = filter();
    return current === "all" ? themes : themes.filter((item) => item.category === current);
  };

  return (
    <>
      <SettingsSection title={t("general.appearance")}>
        <SettingsGroup>
          <SettingRow
            title={t("general.appearance")}
            trail={
              <select
                aria-label={t("general.appearance")}
                value={appearance().mode}
                disabled={saving()}
                onChange={(e) => void selectAppearance(appearance().theme, e.currentTarget.value as ThemeMode)}
              >
                <option value="system" disabled={!activeModes().includes("system")}>
                  {t("appearance.system")}
                </option>
                <option value="light" disabled={!activeModes().includes("light")}>
                  {t("appearance.light")}
                </option>
                <option value="dark" disabled={!activeModes().includes("dark")}>
                  {t("appearance.dark")}
                </option>
              </select>
            }
          />
        </SettingsGroup>
      </SettingsSection>

      <SettingsSection
        title={t("manager.themes")}
        trailing={
          <>
            <input
              ref={fileRef}
              type="file"
              accept="application/json,.json"
              hidden
              onChange={(e) => void onImportFile(e)}
            />
            <Button onClick={() => fileRef?.click()}>{t("themes.importJson")}</Button>
          </>
        }
      >
        <SettingsGroup>
          <div class="theme-filter-bar" role="tablist" aria-label={t("manager.themes")}>
            <button
              type="button"
              role="tab"
              class="theme-filter-tab"
              aria-selected={filter() === "all" ? "true" : "false"}
              onClick={() => setFilter("all")}
            >
              {t("themes.filterAll")}
            </button>
            <For each={themeCategories}>
              {(category) => (
                <button
                  type="button"
                  role="tab"
                  class="theme-filter-tab"
                  aria-selected={filter() === category.id ? "true" : "false"}
                  onClick={() => setFilter(category.id)}
                >
                  {t(category.labelKey)}
                </button>
              )}
            </For>
          </div>
          <div class="theme-gallery-grid">
            <For each={visibleThemes()}>
              {(item) => {
                const swatch = () =>
                  appearance().resolved === "dark"
                    ? (item.swatch.dark ?? item.swatch.light!)
                    : (item.swatch.light ?? item.swatch.dark!);
                const modeTag =
                  item.modes.length === 1
                    ? item.modes[0] === "dark"
                      ? t("appearance.dark")
                      : t("appearance.light")
                    : "";
                return (
                  <button
                    type="button"
                    class="theme-card"
                    aria-pressed={appearance().theme === item.id ? "true" : "false"}
                    disabled={saving()}
                    onClick={() => void selectAppearance(item.id)}
                  >
                    <div
                      class="theme-card-preview"
                      style={{background: swatch().canvas}}
                    >
                      <div
                        class="theme-card-sidebar"
                        style={{background: swatch().surface}}
                      />
                      <div
                        class="theme-card-body"
                        style={{background: swatch().surface}}
                      >
                        <div
                          class="theme-card-line"
                          style={{background: swatch().text}}
                        />
                        <div
                          class="theme-card-pill"
                          style={{background: swatch().accent}}
                        />
                      </div>
                    </div>
                    <div class="theme-card-meta">
                      <span>{t(item.label)}</span>
                      <Show when={modeTag}>
                        <span class="theme-card-modes">{modeTag}</span>
                      </Show>
                    </div>
                  </button>
                );
              }}
            </For>
          </div>
        </SettingsGroup>
        <Show when={status()}>
          <p class="result" role="status">
            {status()}
          </p>
        </Show>
      </SettingsSection>
    </>
  );
}
