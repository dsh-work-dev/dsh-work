import {Events} from "@wailsio/runtime";
import {SettingsService} from "../../../bindings/github.com/local/dsh-work/internal/desktopclient";
import type {Values} from "../../../bindings/github.com/local/dsh-work/internal/settings";
import en from "./locales/en.json";
import zhCN from "./locales/zh-CN.json";
import jaJP from "./locales/ja-JP.json";

export type Locale = "en" | "zh-CN" | "ja-JP";
export type MessageKey = keyof typeof en;
export const defaultLocale: Locale = "zh-CN";

const catalogs: Record<Locale, Record<string, string>> = {
  en,
  "zh-CN": zhCN,
  "ja-JP": jaJP,
};

let activeLocale: Locale = defaultLocale;
let mounted = false;
const listeners = new Set<(locale: Locale) => void>();

export function normalizeLocale(value: string | undefined | null): Locale {
  if (!value) return defaultLocale;
  const trimmed = value.trim();
  if (trimmed === "en" || trimmed.startsWith("en-")) return "en";
  if (trimmed === "ja-JP" || trimmed === "ja" || trimmed.startsWith("ja-")) return "ja-JP";
  if (trimmed === "zh-CN" || trimmed === "zh" || trimmed.startsWith("zh-")) return "zh-CN";
  return defaultLocale;
}

export function currentLocale(): Locale {
  return activeLocale;
}

export function localeCatalog(locale: Locale): Record<string, string> {
  return catalogs[locale];
}

export function hasTranslationInEveryLocale(key: string): boolean {
  return (["en", "zh-CN", "ja-JP"] as const).every(
    (loc) => typeof catalogs[loc][key] === "string" && catalogs[loc][key].length > 0,
  );
}

export function isStaticCopy(text: string, key?: string, fallback?: string): boolean {
  if (!text) return false;
  if (fallback && text === fallback) return true;
  if (key) {
    return (["en", "zh-CN", "ja-JP"] as const).some((loc) => catalogs[loc][key] === text);
  }
  return (["en", "zh-CN", "ja-JP"] as const).some((loc) => Object.values(catalogs[loc]).includes(text));
}

export function t(key: string, params?: Record<string, string | number>): string {
  const template = catalogs[activeLocale][key] ?? catalogs.en[key] ?? key;
  if (!params) return template;
  return template.replace(/\{([a-zA-Z0-9_]+)\}/g, (match, name) =>
    Object.prototype.hasOwnProperty.call(params, name) ? String(params[name]) : match,
  );
}

export function applyLocale(value?: string | null): Locale {
  const next = normalizeLocale(value);
  const changed = next !== activeLocale;
  activeLocale = next;
  if (typeof document !== "undefined") {
    document.documentElement.lang = next;
    for (const el of document.querySelectorAll<HTMLElement>("[data-i18n]")) {
      const key = el.dataset.i18n;
      if (key) el.textContent = t(key);
    }
    for (const el of document.querySelectorAll<HTMLElement>("[data-i18n-placeholder]")) {
      const key = el.dataset.i18nPlaceholder;
      if (key && "placeholder" in el) (el as HTMLInputElement).placeholder = t(key);
    }
    for (const el of document.querySelectorAll<HTMLElement>("[data-i18n-aria-label]")) {
      const key = el.dataset.i18nAriaLabel;
      if (key) el.setAttribute("aria-label", t(key));
    }
    for (const el of document.querySelectorAll<HTMLElement>("[data-i18n-label]")) {
      const key = el.dataset.i18nLabel;
      if (key) el.setAttribute("label", t(key));
    }
  }
  if (changed) {
    for (const listener of listeners) listener(next);
  }
  return next;
}

export function subscribeLocale(listener: (locale: Locale) => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

export function mountLocale() {
  if (mounted) return;
  mounted = true;
  Events.On("settings", (event) => {
    const data = event.data as Partial<Values> | undefined;
    if (data?.locale) applyLocale(data.locale);
  });
  void SettingsService.GetSettings()
    .then((values) => {
      if (values?.locale) applyLocale(values.locale);
    })
    .catch(() => {
      /* daemon may not be ready yet during early startup */
    });
}
