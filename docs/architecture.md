English | [简体中文](architecture.zh-CN.md) | [日本語](architecture.ja-JP.md)

# Architecture

## Process topology

```text
User
  |
  v
Desktop UI client (Go + Wails, same executable)
  |-- workbench window: trusted shell (top bar, menus, startup, Overview, Settings)
  |     `-- DSH frame (http://wails.localhost:48217) --> Wails asset handler / byte streams
  `-- current-user local IPC ------------------------+
Manager CLI (dsh-work-cli) --> current-user IPC -----|
                                                     v
Per-user daemon (Go + Wails, --daemon)
  |-- Host & runtime manager --> Supervisor --> DSH Worker (authenticated pipe)
  |-- Tray, Desktop Pet overlay, native notifications
  |-- Automation service (Chrome/Edge MCP/CDP, embedded CEF, Cua/AUV computer control)
  |-- Independent permission & computer-control native windows
  `-- Loopback OAuth callback listener (127.0.0.1 ephemeral port)
```

The daemon owns Host authority, manager state, Worker lifetime, tray, Pet, notifications, and automation leases. UI clients project daemon state; a UI crash or window close leaves background tasks running. The daemon is a per-user process, never a remote service or system-wide Windows service.

## Module map

| Module | Responsibility |
|---|---|
| `main.go` | Embedded frontend assets and desktop entrypoint |
| `cmd/dsh-work` | Manager CLI (`dsh-work-cli`) for online daemon or locked offline control |
| `cmd/dsh-cef-owner-mac` | macOS embedded CEF browser owner helper |
| `internal/desktopapp` | Daemon/UI process assembly, window/menu lifetime, daemon stream reader, per-window dispatch |
| `internal/daemon` | Current-user IPC server, `/control` dispatch, `/stream` NDJSON push, Worker HTTP forwarding |
| `internal/hostevents` | Transport-neutral state topics and expiring one-shot commands |
| `internal/presence` | Per-surface focus tracking for notification suppression and navigation |
| `internal/desktopclient` | Typed Wails service proxies from trusted UI surfaces to the daemon |
| `internal/app` | Host commands, manager orchestration, recovery transactions, process locks |
| `internal/lifecycle` | Window close/quit policy, quit inspection, `Capabilities` matrix, typed `ErrorCode` vocabulary |
| `internal/supervisor` | Platform-neutral Worker process supervision contract |
| `internal/platform` | OS adapters (`windows`: Job Objects, named pipes, atomic replace; `mac`: Unix sockets, Mach peer auth, LaunchAgent, direct process-group supervision via `supervisor_darwin.go` / `runtime_darwin.go`; `linux`: shared contract) |
| `internal/dshadapter` | DSH launch (`MinimumVersion` = `0.2.0-rc.2`), Node floor checks (`>= 24.9.0` for `0.2.2-rc.1+`), readiness, profile/plugin CLI grammar, failure attribution |
| `internal/dshmanager` | Runtime catalog, profiles, plugin operations, version snapshots, `state.json` & `.dsh-work/` persistence |
| `internal/acquisition` | Resumable HTTP `Range`/`If-Range` `.part` downloads (`verified_download.go`), SHA-256 verification, `StallTimeout` mirror failover, staging, and atomic publication |
| `internal/workspacecontext` | Per-generation DSH Workspace context |
| `internal/workerchannel` | Per-generation Worker pipe channel, auth cookie jar, and activity lifetime |
| `internal/workeripc` | Current-user authenticated OS pipe carrying upstream HTTP bytes (HMAC per generation) |
| `internal/desktopbridge` | Worker asset/HTTP proxy, `/api/remote.mux` WebSocket carrier, upload/export byte streams, external link policy |
| `internal/accountcallback` | Daemon-owned loopback OAuth callback listener (`127.0.0.1`) and result pages |
| `internal/hostplugins` | Embedded DSH plugins (`shell`, `account`, `pet`, `overview`, `automation`) mounted per launch via `--patch` |
| `internal/dshactivity` | SSE activity projection from `@dsh-work/pet` and conversation navigation |
| `internal/dshinteraction` | Pending DSH questions, approvals, and plan reviews reported per workbench window |
| `internal/overviewpc` | Read-only 5 s machine sampling (CPU, memory, disk, Worker Job tree roles) for Overview |
| `internal/settings` | Versioned Host preferences (`settings.json`: locale, appearance, recovery, Pet, notifications, window geometry) |
| `internal/storagepaths` | `config.toml` storage root resolution and migration |
| `internal/splash` | UI-owned splash catalog, media import (<= 200 MiB), confined `/__splash/<id>` serving |
| `internal/automation` | Browser/computer capability state, bindings, policy, single-use permits, `browserruntime`, `browsernative`, `computerruntime`, `computeruia` |
| `internal/browserhost` | Chrome/Edge native-host registration, parent-process admission, unpacked extension publication |
| `internal/embeddedbrowser` | Application-managed CEF browser, `distribution`, `downloads`, and `macowner` supervision |
| `internal/notifications` | Notification vocabulary, policy evaluation, routing, bounded deduplication (1,024 IDs) |
| `internal/nativeui` | Native menus, toast activator registration, window geometry persistence, Pet hit-testing |
| `internal/pet` | Data-only Pet catalog adapters (Codex v1/v2, `dsh-pet.json`, community `config.jsonc`+WebM), cache, timeline |
| `internal/redact` | Secret scrubbing shared by Worker output and logs |
| `internal/logging` | Per-process structured JSONL logs (`slog` + `lumberjack.v2`), rotation, crash capture |
| `internal/diagnostics` | 7-day problem aggregation, anonymized Markdown report (<= 12 KB), diagnostics ZIP bundle (<= 24 MB) |
| `internal/release` & `internal/selfupdate` | Release version computation, feed verification, SHA-512/version/Authenticode update installation |
| `frontend` | Multi-entry Solid 2.0 + framework-agnostic UI surfaces |

## Dependency direction

Domain and policy packages depend only on values and narrow interfaces. Wails, DSH, OS, and filesystem primitives live at the edges. Frontends call only generated, allowlisted `internal/desktopclient` bindings; `DSH` iframe content has zero direct Host or filesystem authority.

## Desktop and Worker communication

- **UI <-> Daemon IPC**: Windows uses `go-winio` named pipes with current-user SID ACLs and remote-client rejection. macOS uses Unix domain sockets in a private per-user directory with Mach peer authentication. No TCP/UDP listener is opened for control IPC.
- **State push (`GET /stream`)**: Daemon pushes NDJSON state topics (`lifecycle`, `worker-url`, `update`, `preferences`, `acquisition`, plus `daemon.Snapshot.Capabilities`), expiring one-shot commands, and 10 s pings. Reconnecting UI receives full topic state plus up to 64 staged commands. Download progress throttles to 250 ms. Slow clients (> 256 messages behind) or 30 s silent streams close and exit the UI client cleanly. The UI reads the capability matrix via `HostService.GetCapabilities` and subscribes to the `"capabilities"` live event.
- **Worker transport**: Each Worker generation creates a fresh authenticated OS pipe with per-launch HMAC credentials. The Node carrier resolves DSH's `WebServer`/`Service` directly from the selected runtime executable and listens on the pipe using logical authority `http://127.0.0.1:1` (no TCP listener).
- **WebView <-> Worker carriers**:
  - Finite HTTP (`/api`, RPC, assets): native `fetch` through Wails asset handler.
  - DSH Gateway `/api/remote.mux`: Wails byte stream (`worker-websocket`; only this exact same-origin route is allowed).
  - Attachment upload `/api/session/uploadFileBinary`: Wails byte stream (`worker-fetch`, 64 KiB chunks with backpressure).
  - Session export `/api/session.export`: Host prompts for destination and writes ZIP directly (archive never enters WebView).
- **Origin isolation**: Trusted shell runs at `http://wails.localhost` with `Content-Security-Policy: frame-ancestors 'none'`. DSH runs inside an iframe at `http://wails.localhost:48217` (fixed label so browser storage survives restarts). Requests with Host `wails.localhost:48217` receive the Worker role; cross-origin requests from the DSH frame to shell routes or `/wails/*` management bindings are rejected.
- **OAuth callback**: Daemon owns one `127.0.0.1` ephemeral-port HTTP listener (the sole TCP listener) serving `GET /` and `GET /oauth/callback` for the active Worker generation, returning a result page linking to `dsh-work://open`.

## Host plugins

Five embedded DSH plugins are unpacked per application version+digest and mounted per launch via `--patch` outside user profiles:
- `@dsh-work/shell` — injects `__DSH_TRANSPORT__` (`ownsHost: true`), bridges menu commands, shortcuts, link policy, modal mask, and live DSH theme sync.
- `@dsh-work/account` — injects `dshDesktop` and `globalThis.dshOnboarding = { setActive, hasApiKey }` (`internal/hostplugins/account/client.js`) for seamless handoff to DSH's desktop login and onboarding, opens OAuth URLs in the system browser, and reports sign-out status.
- `@dsh-work/pet` — streams session activity snapshots over SSE, reports pending interactions, opens target conversations (`dsh-open-session`), serves `/__dshwork/quit-inspection`.
- `@dsh-work/overview` — serves `GET /__dshwork/overview` on the Worker channel and registers the `sidebar.panellist` Overview button.
- `@dsh-work/automation` — maps `exec.agent` to top-level sessions and forwards tool calls through the authenticated Host gateway.

When Computer Control runs in `"official"` mode on macOS or Windows and the resolved DSH runtime provides `@deepseek-ai/dsh-cua-bundle`, `internal/hostplugins/overlay.go` (`OfficialCUAEntries`) appends the official CUA Cordis entries (`@deepseek-ai/dsh-computer-use`, the platform provider package, `@deepseek-ai/dsh-cua`) to the same launch overlay. The macOS provider package is `@deepseek-ai/dsh-cua-macos` from DSH `0.2.3-alpha` and `@deepseek-ai/dsh-experimental-cua-macos` in the `0.2.2` line; the overlay mounts whichever package the runtime ships and reads the Cordis node id and injections from that runtime's own `dsh-cua-bundle` patch, so a renamed provider never silently leaves official CUA unmounted.

## Storage layout

`config.toml` (never moves) locates App data and User data independently (`Settings -> System -> Storage` migrates either):

| Root | Windows | macOS | Linux |
|---|---|---|---|
| `config.toml` | `%LOCALAPPDATA%\dsh-work` | `~/Library/Application Support/dsh-work` | `$XDG_CONFIG_HOME/dsh-work` |
| App data | `%APPDATA%\dsh-work` | `~/Library/Application Support/dsh-work` | `$XDG_DATA_HOME/dsh-work` |
| User data (managed DSH home) | `%USERPROFILE%\.dsh-work` | `~/.dsh-work` | `~/.dsh-work` |
| Cache & logs | `%LOCALAPPDATA%\dsh-work` | `~/Library/Caches`, `~/Library/Logs` | `$XDG_CACHE_HOME`, `$XDG_STATE_HOME` |

- **User data** matches official `$DSH_HOME` layout with per-profile `.dsh-work/` (`recovery.json`, `provenance.json`, backups).
- **App data** holds rebuildable state: runtimes, Node, host plugins, `settings.json`, `state.json`, `overview-journal.json`, `overview-cache.json`, `splash/catalog.json`, `browser-native/`, and update files.
- **Persistence contracts**: `state.json` is field-compatible without a top-level schema marker (atomic replace; ignores unknown fields; validates required identities). `settings.json` is explicitly versioned. On Windows, confined version-file reads use `google/safeopen` beneath the data root to avoid `os.Root` reparse-point errors on redirected AppData while preserving traversal safety.

## Runtime, profile, and plugin contracts

- **Runtime catalog**: Observed `--version` is authoritative; runtimes below `MinimumVersion` (`0.2.0-rc.2`) are refused. pnpm installs use `package-import-method=clone-or-copy` so locked native modules never pin other runtimes. Removal renames aside first, then deletes best-effort.
- **Managed `dsh-work` profile**: Maintained by `internal/dshadapter` (`@deepseek-ai/dsh-base`, `@deepseek-ai/dsh-web-app`), enforcing the privacy contract in `cordis.patch.yml` while preserving custom rows/comments. Cannot be renamed or deleted. `Import from DSH` performs additive, non-destructive merges where DSH Work wins conflicts.
- **Plugin activation**: While Ready, toggling plugins/loader entries calls DSH's `setBundleEnabled`/`setPluginEnabled`. On startup failure (no Worker running), the Host may persistently disable or remove third-party bundles of the failed profile from `dsh.profile.bundles` (except when failure is caused by damaged DSH session data).
- **First-run auto-bootstrap and capability matrix**: Whenever `RuntimeInstaller` and `NodeInstaller` are both available, the daemon sets `BootstrapDSHVersion` (`desktopbridge.EmbeddedBrowserRuntime`) so fresh installs acquire missing Node and DSH runtimes and prepare the managed `dsh-work` profile across platforms. Runtime feature availability is published as `lifecycle.Capabilities` (`runtimeInstall`, `embeddedBrowser`, `externalBrowser`, `computerControl`, `notifications`, `pet`, each reporting `available`, `reason`, and `remediation`) through `HostService.GetCapabilities`, `daemon.Snapshot.Capabilities`, and the `"capabilities"` live event.
- **macOS Worker supervision**: `internal/platform/mac/runtime_darwin.go` uses `macowner.RestrictedDSHAdapter` when a signed CEF host publication is present, and falls back to direct process-group supervision (`internal/platform/mac/supervisor_darwin.go`) in Base builds and unpackaged development environments.
- **Embedded CEF resolution and on-demand installation**: Embedded CEF resolves in three tiers (`bundled` -> `managed` at `<CacheRoot>/components/embedded-cef/current.json` -> `missing`) via `distribution.InspectManaged` and `macowner.OpenManagedPublication` with strict digest and code-signature checks. On-demand installation runs through `internal/embeddedbrowser/distribution/installer.go` (`ManagedInstaller`, `ResolveComponentRelease`, `DSH_WORK_CEF_COMPONENT_MANIFEST`), exposed via `EmbeddedBrowserService.GetComponentInstallState` and `EmbeddedBrowserService.InstallComponent`, pushing `"embedded-browser-install"` progress events and triggering a live `"capabilities"` refresh on completion.
- **Resumable downloads and mirror failover**: `internal/acquisition/verified_download.go` (`VerifiedHTTPDownloader` / `VerifiedArchive`) downloads into `<destination>.part` with a `.part.json` sidecar, resuming via HTTP `Range` / `If-Range` (`206`/`200`/`416`), verifying full-file SHA-256 before atomic rename, and failing over to mirror candidates on `StallTimeout`. `internal/platform/automationpackages/installer.go` falls back from `registry.npmjs.org` to `registry.npmmirror.com` and restores the canonical `package-lock.json` before publication.

## Installers, packaging, and notifications

- **Windows NSIS installer** (`build/windows/nsis/project.nsi`): Per-user install with atomic directory swap (`<dir>.new` / `<dir>.recovery`) protected by `Global\dsh-work-installer-<SID>`. Registers `dsh://` (backing up prior handler) and `dsh-work://`. Uninstaller keeps user data by default; checking "Delete user data" invokes `dsh-work-cli data purge --yes --during-uninstall`.
- **macOS bundle** (`DSH Work.dmg` -> `DSH Work.app`): Signed `dsh-work` executable (`com.local.dsh-work`) with embedded CEF broker (`dev.dsh.embeddedbrowser.broker`), helpers, and dedicated Keychain item (`DSH Work Browser Safe Storage`).
- **Notifications**: Fixed Windows AppUserModelID and CLSID (`dsh-work` / `{ca84fd06-433b-4c75-84ba-c74220f1f290}` for release; `dsh-work-dev` / `{2b99be78-db90-4fa9-9880-9221bd0a6cb8}` for dev). Pending DSH interactions notify unless the owning window is focused and viewing that session; approval buttons dispatch `dsh-answer-approval` (30 s TTL) to DSH's `PendingApproval.answer()`.

## Logging and diagnostics

Three-layer unidirectional pipeline: `redact` -> `logging` -> `diagnostics` -> daemon -> `desktopclient` -> frontend.
- Logs stay in the local non-migrating log root (`0700` dir, `0600` files), rotated via `lumberjack.v2`: `daemon.log` (5 MB × 5, 14 d), `worker.log` (10 MB × 3, 7 d), `ui.log` (2 MB × 3, 14 d), `crash/` (newest 10, 30 d).
- Secrets are scrubbed at write time; home paths (`~`) and hostnames (`<host>`) are anonymized on problem/report/bundle export.
- `verboseLogging` switches both daemon and UI `slog.LevelVar` to `DEBUG`. Frontend errors batch to `LogService.Write` (capped at 50/min).

## Runtime invariants

1. Daemon holds single-instance and manager locks before exposing mutable state.
2. Normal startup uses local files only; snapshot recovery is a separate explicit/policy-gated path.
3. Worker enters its OS process boundary (Windows Job Object / macOS process group) before execution.
4. Generation IDs scope startup, readiness, IPC, and events; obsolete generations are ignored.
5. Candidate and previous Worker generations never overlap during serialized Run-context switches.
6. Readiness requires authenticated channel checks plus a terminal WebView boot report replacing `data-dsh-boot` within 60 s.
7. Window close hides the window and keeps its WebView; explicit Quit (`HostService.RequestQuit`) checks active tasks/schedules via `/__dshwork/quit-inspection` before stopping the Worker tree.
8. Window geometry persists normal `X`/`Y`/size and maximized state (300 ms debounce), opening centered if the 40 px title strip does not overlap any screen work area by >= 100×40 px.
