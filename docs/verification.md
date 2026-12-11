English | [简体中文](verification.zh-CN.md) | [日本語](verification.ja-JP.md)

# Verification and Safety Standards

## 1. Safety and reliability contract

### Authority
- The Go daemon Host is the sole authority for native effects. Worker messages, WebView content, process output, and persisted files are untrusted inputs.
- Frontends invoke only generated, allowlisted `internal/desktopclient` bindings; DSH Workspace content has zero direct process, filesystem, or native authority.
- Worker and channel messages are validated against the active generation before mutating Host state.
- Control IPC uses current-user authenticated OS transports (`go-winio` named pipes on Windows, Unix sockets + Mach auth on macOS).

### Data and privacy
- Managed `dsh-work` profile keeps analytics, telemetry, session-log contribution, and plugin-inventory reporting pinned off.
- Application data, runtimes, managed DSH home, user-registered DSH homes, and Workspaces remain separate ownership domains; user-owned DSH data is preserved by default.
- Secrets are scrubbed before logs reach disk; home paths and hostnames are anonymized on export. Never log credentials, tokens, cookies, sensitive form inputs, or full page content. No diagnostics leave the machine without explicit user action.

### Lifecycle reliability
- One owner serializes each lifecycle state machine; every attempt ends in success, cancellation, or a classified `lifecycle.ErrorCode`.
- Startup, shutdown, waits, retries, buffers, and logs are bounded. Cleanup is verified before reporting stopped/quit, or cleanup failure is surfaced explicitly.
- WebView refreshes or renderer crashes never restart the Worker or corrupt Host lifecycle state.

---

## 2. Local verification gates

Run the unified verification suite before merge:

```bash
wails3 task verify
```

`verify` checks:
- Locked toolchain (`scripts/verify-toolchain.ps1` / `scripts/verify-node.mjs`) and version sync (`scripts/sync-version.mjs --check`).
- Go formatting (`scripts/format-go.mjs`) and Go unit/contract/E2E tests (`task test`).
- Documentation & public-content hygiene (`scripts/check-public-content.mjs`, `scripts/check-docs.mjs`, `red check --json`).
- Frontend typecheck (`npm run typecheck`), lint/stylelint, theme/i18n contract tests, unit/component tests (`npm test`), and production multi-entry build (`npm run build`).
- Desktop and CLI binary builds (`task build`, `task build:dsh-work`).

---

## 3. Verifying the running app via CDP

Check UI behavior through the dev build's WebView DevTools port (`DSH_WORK_WEBVIEW_DEBUG_PORT`) and `scripts/dev-cdp.mjs`. Never take over the user's mouse, keyboard, or screen — screen-driving tools fight for focus and cannot see Windows WebView2 composition-hosted content.

### Channels

| Surface | Channel | Purpose |
|---|---|---|
| Workbench shell & DSH frame | CDP on `DSH_WORK_WEBVIEW_DEBUG_PORT` (e.g. `9333`) | `eval`, synthetic `click`/`type`, `shot` screenshots, console errors |
| Daemon WebViews (Permission window) | CDP on `port + 1` (e.g. `9334`, set `DSH_WORK_CDP_PORT=9334`) | Inspect visible permission dialog (never auto-approve without authorization) |
| Daemon & runtime | `bin/dsh-work-cli` | Status, runtime install, Run-context switches |
| Windows notifications | WinRT `ToastNotificationManager.History.GetHistory('dsh-work-dev')` | Verify delivered notification payload |

### Workflow
1. Start `wails3 task dev` from an ordinary terminal (never from inside an MSIX package context such as the Codex desktop app, which virtualizes `HKCU\Software\Classes` and AppData):
   ```powershell
   $env:DSH_WORK_WEBVIEW_DEBUG_PORT = '9333'; wails3 task dev
   ```
2. Target contexts by origin: shell (`wails.localhost:9245`) vs DSH frame (`wails.localhost:48217`, offset 40 px below window top).
3. Locate controls by ARIA role, `aria-label`, or text rather than fixed coordinates.
4. For theme verification, iterate `SettingsService.SetAppearance` across themes and modes, verify composited text contrast (≥ 4.5:1), and capture screenshots.
5. Restore all modified state (appearance, Pet visibility, Run context, drafts) after checking.

### Browser action-indicator checks
Exercise an isolated browser profile through real MCP tools (not bare CDP mouse events): confirm untouched documents show no pointer, first target reveals at `(24, 24)` and moves on a curved path, switching tabs retains per-document position, navigation resets only that document, distant click arrives before `mousedown` and cancels on target/navigation change, reduced-motion positions immediately, and release restores site favicons.

### Limits
- Debug ports exist only in `!production` builds.
- Windows toast banners sit outside WebViews; test the page half directly via `dsh-work/answer-approval` `postMessage`.
- Screen capture fails while the OS session is locked.
- Avoid Low-integrity checkout sandboxes on Windows when running `bin/dsh-work.exe` against AppData.
