import {Events} from "@wailsio/runtime";
import type {Appearance} from "../../../bindings/github.com/local/dsh-work/internal/settings/models";
import {applyCustomThemeTokens, clearCustomThemeTokens, compileThemeManifest, type ResolvedThemeMode, type ThemeManifest, type ThemeMode} from "./manifest";
import {supportedMode, themeInfo} from "./registry";

export type AppearanceMode = ThemeMode;
export interface AppearanceState {
  theme: string;
  mode: AppearanceMode;
  resolved: ResolvedThemeMode;
}

const cacheKey = "dsh-work.appearance";
const customManifests = new Map<string, ThemeManifest>();
const listeners = new Set<(state: AppearanceState) => void>();

let current: AppearanceState = {theme: "dsh", mode: "system", resolved: "light"};
let systemMedia: MediaQueryList | undefined;
let mounted = false;

type AppearanceInput = {theme?: string; mode?: string} | undefined;

function resolveMode(mode: AppearanceMode): ResolvedThemeMode {
  return mode === "system" ? (systemMedia?.matches ? "dark" : "light") : mode;
}

function normalize(value: AppearanceInput): AppearanceState {
  const custom = value?.theme ? customManifests.get(value.theme) : undefined;
  if (custom) {
    const mode = custom.modes.includes(value?.mode as AppearanceMode)
      ? (value?.mode as AppearanceMode)
      : custom.modes[0];
    return {theme: custom.id, mode, resolved: resolveMode(mode)};
  }
  const theme = themeInfo(value?.theme).id;
  const mode = supportedMode(theme, value?.mode);
  return {theme, mode, resolved: resolveMode(mode)};
}

export function registerCustomTheme(manifest: ThemeManifest) {
  customManifests.set(manifest.id, manifest);
}

export function listCustomThemes(): ThemeManifest[] {
  return Array.from(customManifests.values());
}

export function applyAppearance(value: AppearanceInput) {
  current = normalize(value);
  const root = document.documentElement;
  root.dataset.themeId = current.theme;
  root.dataset.themePreference = current.mode;
  root.dataset.theme = current.resolved;
  root.style.colorScheme = current.resolved;

  const custom = customManifests.get(current.theme);
  if (custom) {
    applyCustomThemeTokens(compileThemeManifest(custom, current.resolved));
  } else {
    clearCustomThemeTokens();
  }

  try {
    localStorage.setItem(cacheKey, JSON.stringify({theme: current.theme, mode: current.mode}));
  } catch {
    /* cache only */
  }
  for (const listener of listeners) listener({...current});
  window.dispatchEvent(new Event("dsh-work:appearance"));
}

export function currentAppearance(): AppearanceState {
  return {...current};
}

export function subscribeAppearance(listener: (state: AppearanceState) => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

export function mountAppearance(read: () => Promise<Appearance>) {
  if (!systemMedia && typeof window.matchMedia === "function") {
    systemMedia = window.matchMedia("(prefers-color-scheme: dark)");
  }
  let cached: AppearanceInput;
  try {
    cached = JSON.parse(localStorage.getItem(cacheKey) ?? "null") ?? undefined;
  } catch {
    cached = undefined;
  }
  applyAppearance(cached);
  if (mounted) return;
  mounted = true;
  systemMedia?.addEventListener("change", () => {
    if (current.mode === "system") applyAppearance(current);
  });
  let published = false;
  Events.On("appearance", (event) => {
    published = true;
    applyAppearance(event.data as Appearance);
  });
  void read()
    .then((value) => {
      if (!published) applyAppearance(value);
    })
    .catch((error) => console.error("Could not read dsh-work appearance", error));
}
