English | [简体中文](zh-CN/product.md) | [日本語](ja-JP/product.md)

# Product Specification

## Purpose

DSH Work is the desktop host for DeepSeek Harness (DSH). It runs a versioned external DSH runtime as a startable, observable, and recoverable desktop application without becoming a second agent runtime.

The product name is **DSH Work** in every language (window titles, installers, tray, menus, notifications, and metadata). Development builds label notifications **DSH Work Dev**. Technical identifiers keep the `dsh-work` spelling (`dsh-work`, `dsh-work-cli`, `dsh-work://`, `@dsh-work/*`, data paths, and registry keys). See [branding.md](branding.md).

## Ownership boundaries

### DSH Work owns
- Application windows, tray lifecycle, and explicit Quit (`File -> Quit` or tray Quit).
- Trusted settings, storage locations, and native desktop integrations.
- Browser bindings, embedded CEF browser, computer-control leases, operation policy, and the independent permission window.
- Installed DSH and Node runtime catalogs, Run contexts, version snapshots, and recovery transactions.
- Worker process supervision, readiness validation, restart, and cleanup.
- Authenticated local IPC between the UI, CLI, daemon, and DSH Worker.
- Desktop notification preferences, routing, and native delivery.
- Desktop Pet catalog, preferences, activity projection, and native Pet overlay.
- Appearance (theme and light/dark mode) of all DSH Work surfaces and live styling of the framed DSH UI.

### DSH owns
- Agents, prompts, models, conversations, and session history.
- Profiles and profile plugin associations (modified only through DSH's plugin manager or startup-failure recovery).
- Workspace identity, directories, and sessions.
- DSH's web UI and contextual in-page notices.

### Ownership rules
1. DSH is the source of truth for conversation and session state.
2. DSH Work is the source of truth for desktop notification preferences, Desktop Pet state, and workbench appearance; it never modifies DSH's persisted `ui-theme.preference`.
3. A DSH Work notification preference may suppress OS notifications, but never removes or alters DSH in-page notices.
4. Only the current healthy profile's plugin associations may be modified while running; non-current profiles are read-only. The sole exception is startup-failure recovery, which may disable or remove third-party plugins of the failed profile while no Worker is running.
5. A Run-context switch changes runtime, Node selection, DSH data directory, and profile as one serialized unit, committing only after the new Worker passes readiness checks.

## Privacy contract

The managed `dsh-work` profile pins the following off in `cordis.patch.yml`:
- product analytics (`product-analytics`),
- desktop telemetry (`desktop-product-telemetry`),
- feedback OTel session export,
- official-API session-log contribution,
- plugin-inventory reporting.

Profile initialization enforces these defaults while preserving unrelated patch entries, even if upstream defaults change. Logs and diagnostics stay local until the user explicitly copies or exports them. Functional network traffic follows only the model providers, web tools, or browser integrations the user enables. User-registered DSH data directories keep their owners' configuration.

## Domain glossary

| Term | Meaning |
|---|---|
| Daemon | Per-user background process owning Host state, Worker lifetime, tray, Pet, notifications, and automation leases. |
| Desktop UI client | Process owning the workbench window (shell, startup, overview, Settings) and projecting daemon state. |
| Shell | Trusted top-level document in the workbench window (top bar, menus, window controls, startup, overview, Settings). |
| DSH frame | Sandboxed iframe inside the shell on origin `http://wails.localhost:48217` running DSH with the Worker role. |
| Run context | Selected tuple of DSH runtime, Node selection, DSH data directory, and profile defining one Worker generation. |
| Workspace context | DSH Workspace selected inside DSH for a Worker generation; never inferred from the Host's working directory. |
| Managed DSH data directory | DSH home owned by DSH Work (default `~/.dsh-work`), laid out identically to official `$DSH_HOME`. |
| App data | Rebuildable DSH Work storage: runtimes, host plugins, `settings.json`, `state.json`, splash media, and update files. |
| Host plugin | Embedded DSH Work plugin (`@dsh-work/shell`, `@dsh-work/account`, `@dsh-work/pet`, `@dsh-work/overview`, `@dsh-work/automation`) mounted per launch via `--patch` outside user profiles. |
| Version record (snapshot) | Recorded exact DSH version, plugin versions/sources, lock files, and verification digest used to reconstruct a working environment. |
| Profile records | Per-profile DSH Work metadata in `<profile>/.dsh-work/` (`recovery.json`, `provenance.json`, backups), skipped by clone/backup/export. |

## Core capabilities

- **Startup and splash**: Displays a replaceable splash (default Character Tide canvas animation, or imported image/video) above a four-segment startup bar (Node, DSH, profile/plugins, start). On an unconfigured first run, offers a One-Click Setup flow with primary **Auto setup & start**, secondary **Configure manually** and **Use existing DSH environment**, and optional add-on selection (Embedded Browser on-demand download, Computer Control with mutually exclusive Standard Official built-in `"official"` vs Fine-Grained `"auv"` modes, and Desktop Pet); once DSH is ready, hands off directly to DSH's desktop login and onboarding without duplicating login, model, or workspace wizards. Failures open a recovery panel listing retry, snapshot restore, third-party plugin disable/remove (prioritizing plugins named in failure output), and bounded diagnostic logs.
- **Runtime, profile, and plugin management**: Install, switch, and remove DSH and Node runtimes; clone, export, import, rename, back up, and migrate profiles from an existing DSH folder (`Import from DSH`); install, upgrade (individually or via atomic Upgrade All), enable/disable, and remove third-party and official loader entries.
- **Version recovery**: Automatically records the last successful snapshot on healthy startup and supports manual snapshots. Restoring reinstalls exact DSH and plugin versions via the package manager and verifies readiness before committing.
- **Overview**: Host-rendered dashboard (conversations orbit, output, recent results, timeline, cost/balance, token usage, models/cache, DSH Work, DSH, this computer, health) with drag-and-drop reordering; stays usable while DSH is stopped or failed.
- **Account sign-in and deep links**: Opens DeepSeek OAuth in the system browser via a daemon-owned loopback callback listener and handles `dsh://open` and `dsh-work://open` to focus the workbench.
- **Window lifecycle and tray**: Closing the workbench hides it and retains the WebView; background tasks continue in the daemon. First close explains this once. Explicit Quit checks for active tasks or armed schedules before stopping the Worker tree.
- **Notifications**: Native OS notifications for completion, interaction-required (questions, approvals with Allow Once / Reject, plan reviews), errors, and optional lifecycle events. Suppressed when the user is actively viewing that conversation.
- **Automation**: External Chrome/Edge control via unpacked extension, embedded CEF browser (pre-packaged in Full or installed on demand in Base via the in-place landing card or Settings -> Browser), and scoped computer control (mutually exclusive Standard Official built-in `"official"` via `@deepseek-ai/dsh-cua-bundle` on macOS/Windows vs Fine-Grained `"auv"` on Windows/macOS, plus Windows Cua Driver), all gated by an independent Host permission window.
- **Desktop Pet**: Transparent, frameless overlay with 50%–300% sizing, always-on-top toggle, conversation activity bubble, and direct conversation navigation.
- **Diagnostics and updates**: Local bounded JSONL logs, 7-day problem summary with one-click navigation, anonymized Markdown issue report, diagnostics ZIP export, and in-app update checking/installation across `stable`, `beta`, and `nightly` channels.

## Platform status and limits

- **Windows (`amd64`)**: Reference platform. Full daemon named-pipe IPC, Job Object Worker supervision, NSIS per-user installer/uninstaller, Chrome/Edge native host, Cua Driver + AUV computer control, self-update, and native Pet/toast integration.
- **macOS (Apple Silicon)**: Supported for local Unix-socket/Mach daemon IPC, signed `.app`/`.dmg` packaging (`package:darwin`), embedded CEF browser with dedicated Keychain item, and AUV computer control. Windows-only features (NSIS installer, Chrome/Edge registry native host, Cua Driver) remain Windows-scoped.
- **Linux**: Shared contracts compile; production process supervision, native packaging, and automation parity are not yet implemented.
- **External browser distribution**: Uses unpacked developer-mode extension loading; signed CRX/store packages and MSIX-context native-host registration are not supported.
- **Version recovery limits**: Targets pnpm-managed registry dependencies with matching Node version; local/Git sources and npm-only lockless profiles are not reconstructed automatically.
- **Remote access**: Not supported. Local IPC endpoints are current-user only.
