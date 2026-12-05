import type {ThemeMode} from "./manifest";

export type ThemeCategory = "default" | "product" | "everyday" | "expressive";

export interface ThemeSwatch {
  canvas: string;
  surface: string;
  accent: string;
  text: string;
}

export interface ThemeInfo {
  id: string;
  label: string;
  category: ThemeCategory;
  modes: readonly ThemeMode[];
  swatch: {light?: ThemeSwatch; dark?: ThemeSwatch};
}

/**
 * Built-in themes in exact parity with internal/settings/appearance.go.
 * Custom themes (custom:<id>) can be layered on top via ThemeManifest.
 */
export const themes: readonly ThemeInfo[] = [
  {id: "dsh", label: "theme.dsh", category: "default", modes: ["system", "light", "dark"], swatch: {light: {canvas: "#ffffff", surface: "#f5f6f7", accent: "#3e69e1", text: "#0f1115"}, dark: {canvas: "#1b1c1d", surface: "#262729", accent: "#6d96ff", text: "#f2f3f5"}}},
  {id: "monochrome", label: "theme.monochrome", category: "default", modes: ["system", "light", "dark"], swatch: {light: {canvas: "#ffffff", surface: "#f4f4f4", accent: "#0a0a0a", text: "#0a0a0a"}, dark: {canvas: "#0b0b0b", surface: "#171717", accent: "#f2f2f2", text: "#f2f2f2"}}},
  {id: "chatgpt", label: "theme.chatgpt", category: "product", modes: ["system", "light", "dark"], swatch: {light: {canvas: "#ffffff", surface: "#f9f9f9", accent: "#10a37f", text: "#0d0d0d"}, dark: {canvas: "#212121", surface: "#2f2f2f", accent: "#10a37f", text: "#ececec"}}},
  {id: "claude", label: "theme.claude", category: "product", modes: ["system", "light", "dark"], swatch: {light: {canvas: "#faf9f5", surface: "#f0eee6", accent: "#d97757", text: "#141413"}, dark: {canvas: "#262624", surface: "#30302e", accent: "#d97757", text: "#faf9f5"}}},
  {id: "github", label: "theme.github", category: "product", modes: ["system", "light", "dark"], swatch: {light: {canvas: "#ffffff", surface: "#f6f8fa", accent: "#0969da", text: "#1f2328"}, dark: {canvas: "#0d1117", surface: "#161b22", accent: "#4493f8", text: "#e6edf3"}}},
  {id: "lobehub", label: "theme.lobehub", category: "product", modes: ["system", "light", "dark"], swatch: {light: {canvas: "#ffffff", surface: "#f8f8f8", accent: "#222222", text: "#080808"}, dark: {canvas: "#000000", surface: "#141414", accent: "#ffffff", text: "#eeeeee"}}},
  {id: "soft", label: "theme.soft", category: "everyday", modes: ["system", "light", "dark"], swatch: {light: {canvas: "#f7f6f2", surface: "#ffffff", accent: "#5b6cf9", text: "#1f2330"}, dark: {canvas: "#17181d", surface: "#20222a", accent: "#8c9aff", text: "#eef0f6"}}},
  {id: "swiss", label: "theme.swiss", category: "everyday", modes: ["system", "light", "dark"], swatch: {light: {canvas: "#ffffff", surface: "#f5f5f5", accent: "#e11d2e", text: "#111111"}, dark: {canvas: "#111111", surface: "#1b1b1b", accent: "#ff3b4d", text: "#f5f5f5"}}},
  {id: "paper", label: "theme.paper", category: "everyday", modes: ["system", "light", "dark"], swatch: {light: {canvas: "#f7f3ea", surface: "#fdfbf7", accent: "#7c5c3b", text: "#2c241b"}, dark: {canvas: "#1f1c18", surface: "#29251f", accent: "#d4a973", text: "#f0e8dc"}}},
  {id: "glass", label: "theme.glass", category: "everyday", modes: ["system", "light", "dark"], swatch: {light: {canvas: "#eef0fb", surface: "#ffffff", accent: "#7c5cff", text: "#1b1d2a"}, dark: {canvas: "#0b0d1c", surface: "#16162c", accent: "#a594ff", text: "#f2f3ff"}}},
  {id: "ink", label: "theme.ink", category: "expressive", modes: ["light"], swatch: {light: {canvas: "#f6f4ef", surface: "#fbfaf6", accent: "#1a1a1a", text: "#1a1a1a"}}},
  {id: "classic", label: "theme.classic", category: "expressive", modes: ["light"], swatch: {light: {canvas: "#008080", surface: "#c0c0c0", accent: "#000080", text: "#000000"}}},
  {id: "terminal", label: "theme.terminal", category: "expressive", modes: ["dark"], swatch: {dark: {canvas: "#090d0a", surface: "#101711", accent: "#39ff14", text: "#d7ffe0"}}},
  {id: "neon", label: "theme.neon", category: "expressive", modes: ["dark"], swatch: {dark: {canvas: "#0b0616", surface: "#150c29", accent: "#ff2bd6", text: "#f5e9ff"}}},
  {id: "brutal", label: "theme.brutal", category: "expressive", modes: ["light"], swatch: {light: {canvas: "#fffbe6", surface: "#ffffff", accent: "#ff5c00", text: "#111111"}}},
  {id: "bauhaus", label: "theme.bauhaus", category: "expressive", modes: ["light"], swatch: {light: {canvas: "#f4efe6", surface: "#ffffff", accent: "#d92b2b", text: "#111111"}}},
  {id: "deco", label: "theme.deco", category: "expressive", modes: ["dark"], swatch: {dark: {canvas: "#0e141b", surface: "#151f2a", accent: "#d4af37", text: "#f4ebd0"}}},
];

export const themeCategories: readonly {id: ThemeCategory; labelKey: string}[] = [
  {id: "default", labelKey: "themes.group.default"},
  {id: "product", labelKey: "themes.group.product"},
  {id: "everyday", labelKey: "themes.group.everyday"},
  {id: "expressive", labelKey: "themes.group.expressive"},
];

export function themeInfo(id: string | undefined): ThemeInfo {
  return themes.find((theme) => theme.id === id) ?? themes[0];
}

export function supportedMode(id: string | undefined, mode: string | undefined): ThemeMode {
  const modes = themeInfo(id).modes;
  return modes.includes(mode as ThemeMode) ? (mode as ThemeMode) : modes[0];
}
