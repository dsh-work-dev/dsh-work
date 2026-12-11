English | [简体中文](ui-spec.zh-CN.md) | [日本語](ui-spec.ja-JP.md)

# UI Specification

## Window surfaces and multi-entry architecture

Each DSH Work window surface loads its own Vite HTML entrypoint so small native windows carry zero unused framework, stylesheet, or locale payload:

| Entrypoint | Native window | Role |
|---|---|---|
| `index.html` | `workspace` | Workbench shell: custom 40 px top bar, menus, status pills, Startup surface, Overview 2.0, Settings 2.0 panel, and framed DSH iframe. |
| `permission.html` | `browser-permission` | Independent high-trust approval window for browser access, site rules, risky actions, and computer access. Closing rejects the request. |
| `computer-control.html` | `computer-control` | Frameless always-on-top status bar showing active computer control and an immediate Stop button. |
| `computer-pointer.html` | `computer-pointer` | Click-through 56×56 transparent overlay rendering `branding/agent-pointer.svg` (zero UI framework overhead). |
| `pet.html` | `pet` | Frameless transparent Desktop Pet surface with Canvas/WebM playback, hover drag handle, and compact activity bubble. |

Trusted surfaces must stay usable while DSH is starting, stopped, or failed. DSH content runs inside the sandboxed iframe and receives no injected Host controls.

## Frontend architecture

The frontend separates framework-agnostic core logic (~65%) from a thin reactive view layer (~35%):

- **Core (zero framework dependency)**:
  - `src/core/ipc/` — typed wrappers over Wails generated bindings and daemon event streams.
  - `src/core/capabilities.ts` — runtime capability store hydrated from `HostService.GetCapabilities` and updated via the `"capabilities"` live event.
  - `src/core/i18n/` — split per-locale (`en`, `zh-CN`, `ja-JP`) domain JSON catalogs with compile-time key typing.
  - `src/core/theme/` — declarative `ThemeManifest` schema, runtime Token Compiler with WCAG 4.5:1 contrast guardrails, and `dsh-theme.ts` DSH iframe token mapper.
  - `src/design-system/styles/` — pure CSS cascade layers (`@layer reset, tokens, base, primitives, layout, features, themes`).
  - Pure TS engines retained as-is: `whale-sim.ts` (Startup Character Tide Canvas), `pet_player.ts` (Pet Canvas/WebM), and `SortableJS` (Overview layout reordering).
- **View layer**: **SolidJS 2.0** + headless unstyled accessibility primitives (`@ark-ui/solid` or `@kobalte/core` v2) for complex overlays (`Dialog`, `Select`, `DropdownMenu`, `Tabs`, `Slider`, `Tooltip`). Standard controls (`Button`, `Input`, `Tag`, `ProgressBar`, `SettingRow`, `Notice`, `OperationLog`) use semantic HTML + CSS tokens directly. Solid 2.0 feature modules live under `src/features/overview/` (`OverviewDashboard.tsx`, `ConversationTiles.tsx`, `UsageTiles.tsx`, `EnvironmentTiles.tsx`) and `src/features/settings/` (`CapabilityNotice.tsx`, `ThemesPage.tsx`, `PrivacyPage.tsx`, and `pages/{NotificationsPage,DiagnosticsPage,AboutPage,RuntimesPage,ProfilesPage,PluginsPage,BrowserPage,ComputerPage,PetsPage,SplashPage,StoragePage}.tsx`).

## Design system and dual-layer theme engine

### CSS cascade layers

All styles load in strict layer order:

```css
@layer reset, tokens, base, primitives, layout, features, themes;
```

Rules:
- Feature and primitive styles consume semantic CSS tokens only — no hardcoded hex/RGB colors and no `!important` overrides outside explicit transparent-window surface resets.
- Layout owns geometry, rhythm, spacing, and breakpoints; themes never change structure, copy, or reading order.
- Icons use one family: `lucide` (tree-shaken ES modules, stroke weight and caps driven by tokens). No emoji or improvised glyphs as production controls.

### Dual-layer theme architecture (17 built-in + custom themes)

1. **Layer 1 — Declarative `ThemeManifest` (JSON) + Runtime Token Compiler**:
   - Defines metadata (`id`, `name`, `author`, `modes`: `["system" | "light" | "dark"]`), a compact palette (`canvas`, `surface`, `text`, `muted`, `accent`, `danger`, `warning`, `success`, `line`), and geometry (`radius`, `fontBody`, `fontMono`, `borderStyle`, `density`).
   - The Token Compiler derives all 60+ semantic CSS custom properties (`--hover`, `--selection`, `--status-*-soft`, `--agent-primary`, `--agent-secondary`, `--popover-*`, etc.) using `color-mix()` and WCAG AA (≥ 4.5:1) text contrast checks.
   - Enables future user-created custom themes via safe JSON import/editing without arbitrary CSS injection.
2. **Layer 2 — Optional CSS Ornaments (`@layer themes`)**:
   - Used only for decorative effects tokens cannot express (such as `glass` aurora blur, `classic` bevels, `brutal` offset shadows, `neon` glow).
   - Never overrides component layout geometry.

### Built-in themes (17)

`internal/settings/appearance.go` and the frontend `ThemeRegistry` maintain the exact same ordered list:
- **Defaults**: `dsh`, `monochrome`
- **Product styles**: `chatgpt`, `claude`, `github`, `lobehub`
- **Everyday**: `soft`, `swiss`, `paper`, `glass`
- **Expressive / Retro**: `ink` (light), `classic` (light), `terminal` (dark), `neon` (dark), `brutal` (light), `bauhaus` (light), `deco` (dark)

Under `dsh`, DSH keeps its native look (receiving only light/dark mode) while DSH Work surfaces match DSH's palette. Under all other themes, `dsh-theme.ts` maps resolved tokens to DSH `--dsw-*` tokens and control samples via `@dsh-work/shell` without modifying DSH's stored `ui-theme.preference`.

## Workbench shell

- Frameless window with a custom 40 px top bar sharing the left sidebar surface color as one continuous L-shaped frame (on macOS, a unified compact hybrid title bar with traffic lights vertically centered on the left and a right-side Settings gear button). The right main pane (`DSH`, `Settings`, `Overview`) owns its top and left border with a unified inner corner radius (`--radius-group` / `--dsw-radius-panel`).
- On Windows/Linux, the top bar contains: brand icon, menu bar (`File`, `View`, `Settings`, `Help`), explicit **Status Pill slot** (for active browser-control indicator and update dot — external features publish state to the shell store rather than mutating `.shell-bar` DOM), drag caption region (`--wails-non-client-region: caption`), and native-hit-tested minimize/maximize/close buttons. On macOS, the in-window menu bar is replaced by the native macOS system menu bar (`internal/desktopapp/menu_darwin.go`: `DSH Work`, `Edit`, `View`, `Window`, `Help`).
- `Alt` or `F10` focuses menus even while typing in DSH. When DSH opens a modal dialog, the top bar applies the same dimmed mask.
- Settings opens as an overlay panel inside the workbench below the 40 px bar while DSH stays mounted underneath. `Back to workbench` or `Esc` closes it.

## Startup surface

- Full-window replaceable splash (built-in Character Tide whale animation or user-imported image/video) above a 56 px bottom status bar showing current step label, 4 progress segments (Node, DSH, profile/plugins, start), and icon actions (Cancel, Settings, Logs, Quit).
- On ready, waits up to 1.2 s for closing animation, fades out over 300 ms (instant under `prefers-reduced-motion`), and releases the scene.
- On first run, `frontend/src/startup.ts` automatically prepares Node.js and the pinned DSH runtime under the splash and progress bar. Once `worker-url` becomes ready and `SettingsService.GetQuickStartCompleted()` returns `false`, `frontend/src/shell.ts` mounts the standalone Solid 2.0 Quick Start overlay (`frontend/src/features/quickstart/QuickStartOverlay.tsx`, backed by `frontend/src/first-run-setup.ts`) with **Apply & start**, **Skip for now**, and optional add-ons (Embedded Browser on-demand download when `CEF_INSTALL_MISSING`, Computer Control with mutually exclusive Basic mode (`"official"`, built-in) vs Advanced mode (`"auv"`, fine-grained), and Desktop Pet). Persisting `quickStartCompleted` dismisses the overlay directly into DSH's desktop login and onboarding (`@dsh-work/account`, `globalThis.dshOnboarding = { setActive, hasApiKey }`) without duplicating login, model, or workspace wizards.
- On macOS, enabling Computer Control in Quick Start or `Settings -> Automation -> Computer`, switching the computer engine while enabled, or clicking **View permissions** opens one shared permission dialog (`frontend/src/features/permissions/MacPermissionDialog.tsx`) when Accessibility or Screen Recording is missing. It lists live permission states, opens the native guide per item, and closes without blocking the surrounding flow.
- On failure or required download, dims the splash and raises a recovery panel with Retry, Version Restore dialog, failed-profile third-party plugin Disable/Remove (prioritizing plugins named in error output, plus Disable All when >= 2 enabled), and auto-expanded diagnostic log with Copy and Report Problem.

## Settings 2.0

### Navigation and scalability

Settings uses **5 single-concept groups** plus a top-level **Quick Search (`⌘K` / `Ctrl+K`)** backed by a declarative setting registry:

| Group | Pages | Future expansion home |
|---|---|---|
| **Appearance** | Themes (mode picker, categorized visual gallery with filter bar & JSON import), Splash, Pets | Fonts, density, layout preferences |
| **Automation** | Browser (built-in browser setup, Open links in external/built-in browser when available, browser automation), Computer | Additional agent tools & integrations |
| **Environment** | Runtimes (DSH & Node, startup failure rollback policy), Profiles (list -> detail, backups, import from DSH), Plugins (third-party, Upgrade All, official loader tree, built-in components) | Proxies, environment variables, model providers |
| **Security** | Permissions (browser/computer site & app rules, confirmation categories, grant duration, activity history), Privacy (managed profile privacy contract status) | Sandboxing, audit controls |
| **System** | Preferences & Notifications (language, desktop notifications), Storage (App data & User data paths + migration), Diagnostics (7-day problems, verbose logging, export bundle), About (version, Quick Start, update channel & installer) | CLI tools, maintenance |

Heavy pages (`Browser`, `Computer`, `Plugins`) use in-page sub-tabs (`Setup` / `Components`, etc.) to prevent long scrolling walls. Switching sections preserves selection, scroll position, and return focus.

### Page grammar

- Every page uses `PageTitle` -> `SettingsSection` (heading + trailing section actions + one `SettingsGroup`) -> `SettingRow` (title + supporting text on the left, control on the right). Single-group pages omit the section heading.
- Boolean controls use `Switch` uniformly (no stray raw checkboxes).
- All modals use the shared `Dialog` / `ConfirmDialog` primitive with consistent header, footer, `Esc` dismissal, and focus restoration.
- Operation errors appear beside the triggering operation; failed operation logs expand automatically. Transient success notices clear after 5 s without clearing active errors or progress.
- `features/settings/CapabilityNotice.tsx` (backed by `core/capabilities.ts`) displays plain-language availability and remediation notices for unavailable capabilities instead of surfacing raw platform errors on click.
- When Embedded Browser reports `CEF_INSTALL_MISSING`, an in-place landing card (`internal/desktopbridge/embedded_browser.js` + `frontend/src/embedded-browser.ts`) and a one-click install row in Settings -> Browser (`frontend/src/features/settings/pages/BrowserPage.tsx`) invoke `EmbeddedBrowserService.GetComponentInstallState` / `InstallComponent`, stream `"embedded-browser-install"` progress, and refresh `"capabilities"` once ready.
- Solid 2.0 Settings pages under `features/settings/pages/` (`NotificationsPage.tsx`, `DiagnosticsPage.tsx`, `AboutPage.tsx`, `RuntimesPage.tsx`, `ProfilesPage.tsx`, `PluginsPage.tsx`, `BrowserPage.tsx`, `ComputerPage.tsx`, `PetsPage.tsx`, `SplashPage.tsx`, `StoragePage.tsx`) alongside `ThemesPage.tsx` and `PrivacyPage.tsx` mount via `mountSettings2.tsx`.

## Overview 2.0

Implemented in Solid 2.0 under `features/overview/OverviewDashboard.tsx` (`ConversationTiles.tsx`, `UsageTiles.tsx`, `EnvironmentTiles.tsx`). Entered from DSH's sidebar icon (`sidebar.panellist`) or `View -> Overview`. Read-only presentation surface (no composer); actions open existing conversations, Settings pages, or the Environment dialog.

- Header: title, date/time, `Edit layout`, period segmented control (`Today` / `Week` / `Month`).
- Three groups over a 12-column grid (116 px row unit) with SortableJS drag-and-drop persisted in `dsh-work-overview-layout`:
  - **Conversations**: `Orbit` (7×4), `Output` (5×2), `Recent results` (5×2), `Timeline` (12×1).
  - **Usage**: `Cost & balance` (3×2), `Token usage` (5×2), `Models & cache` (4×2).
  - **Environment**: `DSH Work` (4×3 — opens Environment dialog / quick recovery), `DSH` (4×3 — Upgrade All / Manage Plugins), `This computer` (4×3 — CPU/mem/disk gauges, 1 h sparkline, agent processes), `Health` (12×1 — status chips).
- Missing data displays as `—`, never `0`. Stale cached readings display a "Last synced at" banner when DSH is stopped. Tiles never scroll internally.

## Desktop Pet

- Frameless transparent window (`pet.html`), optional `alwaysOnTop` (off by default).
- Size slider in Settings -> Appearance -> Pets ranges from **50% to 300%** in 5% steps (canonical sprite 96×104 px at 100%; minimum window width 240 px; 64 px reserved for activity bubble; text does not scale with sprite).
- Activity bubble shows prioritized conversation title and status for 8 s on change (or on hover); clicking opens that conversation in the workbench.
- Transparent margins pass pointer input through via alpha-derived bounding regions (fallback to normal input if hit map is stale > 2 s).
- Supports Codex v1/v2 sprite packages (`pets/`, `avatars/`), native `dsh-pet.json`, and community `config.jsonc` + VP8/VP9 `webm/` packages (no audio tracks) under `$DSH_HOME/pets/<id>`.

## Copy, localization, and accessibility

- Copy describes only the action, state, result, or decision the user needs; never exposes internal enum names, storage keys, or agent rules.
- Host supports `en`, `zh-CN`, and `ja-JP` with 100% key parity across all trusted surfaces and native menus; DSH content is never translated by the Host.
- Every surface covers initial, loading, ready, busy, disabled, waiting, cancelled, recoverable failure, and terminal failure states with named steps (no unlabeled spinners or fake percentages).
- All controls are keyboard reachable with visible focus rings, proper ARIA roles/states, persistent visible labels (placeholders are not labels), and full `prefers-reduced-motion` support.
