import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import test from "node:test";
import {compileThemeManifest, validateThemeManifest, type ThemeManifest} from "../src/core/theme/manifest";
import {themes} from "../src/core/theme/registry";
import {contrastRatio, parseColor, type Rgba} from "../src/dsh-theme";
import {localeCatalog, hasTranslationInEveryLocale} from "../src/core/i18n/index";
import {settingsNavGroups, settingsNavItems} from "../src/features/settings/registry";

test("ThemeManifest compiler derives readable WCAG AA tokens and blocks unsafe overrides", () => {
  const manifest: ThemeManifest = {
    schemaVersion: 1,
    id: "custom-ocean",
    name: "Ocean",
    modes: ["light", "dark"],
    light: {
      canvas: "#ffffff",
      surface: "#f2f6fa",
      text: "#dddddd", // intentionally unreadable on white — compiler must fix
      muted: "#5b6570",
      accent: "#0066cc",
      line: "#d0d7de",
    },
    dark: {
      canvas: "#0c1117",
      surface: "#151c24",
      text: "#e6edf3",
      muted: "#8b949e",
      accent: "#58a6ff",
      line: "#30363d",
    },
    overrides: {
      light: {
        "--custom-safe": "12px",
        "bad-key": "red",
        "--inject": "red; body { display: none }",
      },
    },
  };

  assert.equal(validateThemeManifest(manifest), true);
  const lightTokens = compileThemeManifest(manifest, "light");
  const textColor = parseColor(lightTokens["--text"])!;
  const canvasColor = parseColor(lightTokens["--canvas"])!;
  assert.ok(contrastRatio(textColor, canvasColor) >= 4.5, "text contrast must meet WCAG AA");
  assert.equal(lightTokens["--custom-safe"], "12px");
  assert.equal("bad-key" in lightTokens, false);
  assert.equal("--inject" in lightTokens, false);

  const darkTokens = compileThemeManifest(manifest, "dark");
  assert.equal(darkTokens["--canvas"], "#0c1117");
});

test("trilingual i18n catalogs have 100% key parity and zero stale Codex branding", () => {
  const enKeys = Object.keys(localeCatalog("en")).sort();
  const zhKeys = Object.keys(localeCatalog("zh-CN")).sort();
  const jaKeys = Object.keys(localeCatalog("ja-JP")).sort();
  assert.deepEqual(zhKeys, enKeys);
  assert.deepEqual(jaKeys, enKeys);
  assert.equal(localeCatalog("en")["pets.empty.description"].includes("Codex"), false);
});

test("Settings 2.0 navigation uses 6 single-concept groups and valid i18n keys", () => {
  assert.equal(settingsNavGroups.length, 6);
  for (const group of settingsNavGroups) {
    assert.equal(hasTranslationInEveryLocale(group.labelKey), true, `missing ${group.labelKey}`);
  }
  for (const item of settingsNavItems) {
    assert.equal(hasTranslationInEveryLocale(item.labelKey), true, `missing ${item.labelKey}`);
  }
});

function extractCssVarBlocks(css: string): {selector: string; vars: Record<string, string>}[] {
  const clean = css.replace(/\/\*[\s\S]*?\*\//g, "");
  const blocks: {selector: string; vars: Record<string, string>}[] = [];
  const re = /([^{}]+)\{([^{}]*)\}/g;
  let m: RegExpExecArray | null;
  while ((m = re.exec(clean))) {
    const vars: Record<string, string> = {};
    for (const line of m[2].split(";")) {
      const idx = line.indexOf(":");
      if (idx === -1) continue;
      const key = line.slice(0, idx).trim();
      const val = line.slice(idx + 1).trim();
      if (key.startsWith("--")) vars[key] = val;
    }
    if (Object.keys(vars).length > 0) blocks.push({selector: m[1].trim(), vars});
  }
  return blocks;
}

function resolveCssVar(vars: Record<string, string>, name: string, depth = 0): string {
  if (depth > 10) return "";
  const raw = vars[name] ?? "";
  return raw
    .replace(/var\((--[^,)]+)(?:,\s*([^)]+))?\)/g, (_, ref: string, fallback?: string) => {
      const resolved = resolveCssVar(vars, ref.trim(), depth + 1);
      return resolved || (fallback ? fallback.trim() : "");
    })
    .trim();
}

const WHITE: Rgba = [255, 255, 255, 1];
const compositeOver = ([r, g, b, a]: Rgba, [R, G, B]: Rgba): Rgba => [
  r * a + R * (1 - a),
  g * a + G * (1 - a),
  b * a + B * (1 - a),
  1,
];

function resolveColorOver(vars: Record<string, string>, key: string, under: Rgba): Rgba | undefined {
  const raw = resolveCssVar(vars, key);
  if (!raw || raw === "transparent") return under;
  if (raw === "inherit" || raw === "currentColor" || raw.includes("gradient")) return undefined;
  const parsed = parseColor(raw);
  if (!parsed) return undefined;
  return parsed[3] < 1 ? compositeOver(parsed, under) : parsed;
}

test("all 17 built-in themes meet contrast, opaque popup, and control radius contracts", () => {
  const uiDir = path.resolve(import.meta.dirname, "../src/ui");
  const baseBlocks = extractCssVarBlocks(fs.readFileSync(path.join(uiDir, "tokens.css"), "utf8"));
  const rootLight: Record<string, string> = {};
  const rootDark: Record<string, string> = {};
  for (const b of baseBlocks) {
    if (b.selector === ":root") Object.assign(rootLight, b.vars);
    if (b.selector === ':root[data-theme="dark"]') Object.assign(rootDark, b.vars);
  }

  assert.equal(themes.length, 17, "expected all 17 built-in themes");

  for (const theme of themes) {
    const filePath = path.join(uiDir, "themes", `${theme.id}.css`);
    const themeBlocks = fs.existsSync(filePath)
      ? extractCssVarBlocks(fs.readFileSync(filePath, "utf8"))
      : [];
    const modes: ("light" | "dark")[] = [];
    if (theme.modes.includes("light")) modes.push("light");
    if (theme.modes.includes("dark")) modes.push("dark");

    for (const mode of modes) {
      const vars: Record<string, string> = {...rootLight};
      if (mode === "dark") Object.assign(vars, rootDark);
      for (const b of themeBlocks) {
        if (b.selector === `:root[data-theme-id="${theme.id}"]`) Object.assign(vars, b.vars);
        if (mode === "dark" && b.selector === `:root[data-theme-id="${theme.id}"][data-theme="dark"]`) {
          Object.assign(vars, b.vars);
        }
      }

      const popupRaw = resolveCssVar(vars, "--popup-bg");
      assert.notEqual(popupRaw, "transparent", `${theme.id}[${mode}] --popup-bg must not be transparent`);

      const radiusControl = parseFloat(resolveCssVar(vars, "--radius-control")) || 0;
      assert.ok(
        radiusControl <= 24,
        `${theme.id}[${mode}] --radius-control (${radiusControl}px) must stay <= 24px so rectangular controls do not clip`,
      );

      const canvas = resolveColorOver(vars, "--canvas", WHITE) ?? WHITE;
      const groupBg = resolveColorOver(vars, "--group-bg", canvas) ?? canvas;
      const navBg = resolveColorOver(vars, "--nav-bg", canvas) ?? canvas;
      const pairs: [string, string, string, Rgba, number][] = [
        ["text/group", "--text", "--group-bg", canvas, 4.5],
        ["text/dialog", "--text", "--dialog-bg", canvas, 4.5],
        ["muted/group", "--muted", "--group-bg", canvas, 4.5],
        ["primary", "--primary-fg", "--primary-bg", groupBg, 4.5],
        ["button", "--button-fg", "--button-bg", groupBg, 4.5],
        ["nav", "--nav-fg", "--nav-bg", canvas, 4.5],
        ["nav-active", "--nav-active-fg", "--nav-active-bg", navBg, 4.5],
        ["nav-heading", "--nav-heading-fg", "--nav-bg", canvas, 4.5],
        ["badge", "--badge-fg", "--badge-bg", groupBg, 4.5],
        ["accent", "--on-accent", "--accent", groupBg, 4.5],
        ["failed", "--on-failed", "--failed", groupBg, 4.5],
        ["switch-on", "--switch-on-thumb", "--switch-on-bg", groupBg, 3.0],
      ];
      if (theme.id !== "classic") {
        // Classic uses a teal desktop wallpaper as --canvas; its content lives in silver windows.
        pairs.push(["text/canvas", "--text", "--canvas", canvas, 4.5]);
        pairs.push(["muted/canvas", "--muted", "--canvas", canvas, 4.5]);
      }

      for (const [label, fgKey, bgKey, under, minRatio] of pairs) {
        if (resolveCssVar(vars, bgKey).includes("gradient")) continue;
        const bg = resolveColorOver(vars, bgKey, under);
        if (!bg) continue;
        const fg =
          resolveColorOver(vars, fgKey, bg) ??
          (resolveCssVar(vars, fgKey) === "inherit" ? resolveColorOver(vars, "--text", bg) : undefined);
        if (!fg) continue;
        const ratio = contrastRatio(fg, bg);
        assert.ok(
          ratio >= minRatio,
          `${theme.id}[${mode}] ${label}: contrast ${ratio.toFixed(2)} < ${minRatio} (${resolveCssVar(vars, fgKey)} on ${resolveCssVar(vars, bgKey)})`,
        );
      }
    }
  }
});

test("non-theme component CSS avoids hardcoded hex colors and disallowed !important", () => {
  const uiDir = path.resolve(import.meta.dirname, "../src/ui");
  const componentFiles = [
    "components.css",
    "layout.css",
    "pages.css",
    "dashboard.css",
    "overview-shell.css",
    "shell.css",
    "startup.css",
  ];
  for (const file of componentFiles) {
    const css = fs.readFileSync(path.join(uiDir, file), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");
    // Exclude CSS ID selectors (#foo) and data-URI SVG strokes (%23000) when checking for hex colors.
    const hexColors = css.match(/:\s*[^;{}]*#[0-9a-fA-F]{3,8}\b/g) ?? [];
    assert.deepEqual(hexColors, [], `${file} must not contain hardcoded hex colors`);
    const importants = (css.match(/[^;{}]*!important/g) ?? []).filter(
      (rule) => !/background:\s*transparent\s*!important|animation:\s*none\s*!important/.test(rule),
    );
    assert.deepEqual(importants, [], `${file} must not contain disallowed !important`);
  }
});
