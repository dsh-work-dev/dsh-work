import {contrastRatio, parseColor, type Rgba} from "../../dsh-theme";

export type ThemeMode = "system" | "light" | "dark";
export type ResolvedThemeMode = "light" | "dark";

export interface ThemePalette {
  canvas: string;
  surface: string;
  text: string;
  muted: string;
  accent: string;
  line: string;
  danger?: string;
  warning?: string;
  success?: string;
  navBg?: string;
}

export interface ThemeGeometry {
  radiusControl?: string;
  radiusGroup?: string;
  radiusDialog?: string;
  fontBody?: string;
  fontMono?: string;
  borderStyle?: "none" | "subtle" | "solid";
  density?: "compact" | "comfortable";
}

/**
 * Declarative ThemeManifest (Layer 1) for both built-in and future user-supplied
 * custom themes. Compiles safely to CSS custom properties without arbitrary CSS.
 */
export interface ThemeManifest {
  schemaVersion: 1;
  id: string;
  name: string;
  author?: string;
  modes: readonly ThemeMode[];
  light?: ThemePalette;
  dark?: ThemePalette;
  geometry?: ThemeGeometry;
  overrides?: Partial<Record<ResolvedThemeMode, Record<string, string>>>;
}

const WHITE: Rgba = [255, 255, 255, 1];
const BLACK: Rgba = [15, 17, 21, 1];

function pickOnColor(bg: string): string {
  const parsed = parseColor(bg);
  if (!parsed) return "#ffffff";
  return contrastRatio(parsed, WHITE) >= contrastRatio(parsed, BLACK) ? "#ffffff" : "#0f1115";
}

function ensureReadableText(fg: string, bg: string): string {
  const fgRgba = parseColor(fg);
  const bgRgba = parseColor(bg);
  if (!fgRgba || !bgRgba) return fg;
  if (contrastRatio(fgRgba, bgRgba) >= 4.5) return fg;
  return pickOnColor(bg);
}

/**
 * Compiles a declarative ThemeManifest into the full semantic CSS token map for
 * the requested resolved light/dark mode, enforcing WCAG AA (>= 4.5:1) text contrast.
 */
export function compileThemeManifest(
  manifest: ThemeManifest,
  mode: ResolvedThemeMode,
): Record<string, string> {
  const palette = mode === "dark" ? (manifest.dark ?? manifest.light) : (manifest.light ?? manifest.dark);
  if (!palette) return {};

  const safeText = ensureReadableText(palette.text, palette.canvas);
  const safeAccentOn = pickOnColor(palette.accent);
  const danger = palette.danger ?? (mode === "dark" ? "#ff6b72" : "#d92d20");
  const warning = palette.warning ?? (mode === "dark" ? "#f0b429" : "#b54708");
  const success = palette.success ?? (mode === "dark" ? "#56d364" : "#15803d");
  const navBg = palette.navBg ?? palette.surface;
  const g = manifest.geometry ?? {};
  const radiusControl = g.radiusControl ?? "10px";
  const radiusGroup = g.radiusGroup ?? "14px";
  const radiusDialog = g.radiusDialog ?? "20px";
  const borderWidth = g.borderStyle === "none" ? "0px" : "1px";

  const tokens: Record<string, string> = {
    "--canvas": palette.canvas,
    "--text": safeText,
    "--muted": palette.muted,
    "--line": palette.line,
    "--ink": safeText,
    "--on-ink": palette.canvas,
    "--accent": palette.accent,
    "--on-accent": safeAccentOn,
    "--focus": palette.accent,
    "--outline": palette.line,
    "--danger": danger,
    "--failed": danger,
    "--on-failed": pickOnColor(danger),
    "--status-success": success,
    "--status-warning": warning,
    "--status-danger": danger,
    "--status-wait": palette.accent,
    "--agent-primary": palette.accent,
    "--agent-secondary": `color-mix(in srgb, ${palette.accent} 65%, ${safeText})`,
    "--wash": `color-mix(in srgb, ${palette.surface} 70%, ${palette.canvas})`,
    "--hover": `color-mix(in srgb, ${safeText} 6%, ${palette.surface})`,
    "--selection": `color-mix(in srgb, ${palette.accent} 14%, ${palette.surface})`,
    "--nav-bg": navBg,
    "--nav-hover-bg": `color-mix(in srgb, ${safeText} 6%, ${navBg})`,
    "--nav-active-bg": `color-mix(in srgb, ${safeText} 10%, ${navBg})`,
    "--group-bg": palette.surface,
    "--group-foot-bg": `color-mix(in srgb, ${palette.surface} 85%, ${palette.canvas})`,
    "--group-border": `${borderWidth} solid ${palette.line}`,
    "--row-divider": `1px solid ${palette.line}`,
    "--dialog-bg": palette.canvas,
    "--dialog-border": `1px solid ${palette.line}`,
    "--popup-bg": palette.canvas,
    "--radius-control": radiusControl,
    "--radius-button": radiusControl,
    "--radius-select": radiusControl,
    "--radius-group": radiusGroup,
    "--dialog-radius": radiusDialog,
    "--button-bg": palette.surface,
    "--button-fg": safeText,
    "--button-border": `${borderWidth} solid ${palette.line}`,
    "--button-hover-bg": `color-mix(in srgb, ${safeText} 8%, ${palette.surface})`,
    "--primary-bg": palette.accent,
    "--primary-fg": safeAccentOn,
    "--primary-border": `1px solid ${palette.accent}`,
    "--primary-hover-bg": `color-mix(in srgb, ${palette.accent} 86%, ${safeText})`,
    "--input-bg": palette.canvas,
    "--input-border": `1px solid ${palette.line}`,
    "--switch-on-bg": palette.accent,
    "--switch-on-thumb": safeAccentOn,
  };

  if (g.fontBody) tokens["--font-body"] = g.fontBody;
  if (g.fontMono) tokens["--font-mono"] = g.fontMono;
  if (g.density === "compact") {
    tokens["--row-min-h"] = "46px";
    tokens["--row-pad-y"] = "8px";
  }

  const extra = manifest.overrides?.[mode];
  if (extra) {
    for (const [k, v] of Object.entries(extra)) {
      if (k.startsWith("--") && !/[;{}]/.test(v)) {
        tokens[k] = v;
      }
    }
  }
  return tokens;
}

const appliedKeys = new Set<string>();

export function applyCustomThemeTokens(tokens: Record<string, string>) {
  const root = document.documentElement;
  clearCustomThemeTokens();
  for (const [key, value] of Object.entries(tokens)) {
    root.style.setProperty(key, value);
    appliedKeys.add(key);
  }
}

export function clearCustomThemeTokens() {
  const root = document.documentElement;
  for (const key of appliedKeys) {
    root.style.removeProperty(key);
  }
  appliedKeys.clear();
}

export function validateThemeManifest(input: unknown): input is ThemeManifest {
  if (!input || typeof input !== "object") return false;
  const m = input as Partial<ThemeManifest>;
  if (m.schemaVersion !== 1 || typeof m.id !== "string" || !/^[a-z0-9][a-z0-9_-]{0,48}$/.test(m.id)) return false;
  if (typeof m.name !== "string" || !m.name.trim()) return false;
  if (!Array.isArray(m.modes) || m.modes.length === 0) return false;
  return Boolean(m.light || m.dark);
}
