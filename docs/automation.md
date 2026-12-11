English | [简体中文](automation.zh-CN.md) | [日本語](automation.ja-JP.md)

# Automation: Browser, Computer Control, and Components

All automation capabilities are owned and gated by `internal/automation.Service` in the Go daemon. Tool arguments from DSH agents can never choose a session, lifetime, route, browser binding, or bypass a Host permit.

## 1. External browser control (Windows Chrome / Edge)

### Setup and binding
1. Ensure a working Run context with Node is active (`Settings -> Environment -> Runtimes`).
2. In `Settings -> Automation -> Browser`, enable **Browser control** and **Use default browser**, then explicitly install **Playwright MCP** and **DSH Work extension** under Components.
3. Click **Open extension folder**, open `chrome://extensions` or `edge://extensions` in the target browser profile, enable Developer mode, and **Load unpacked** from that directory (keep the directory in place for updates).
4. In the extension popup, click **Connect to DSH Work**, verify the matching short code in Settings, and confirm the binding.
5. Select the bound profile. An offline selection never falls back to another profile. Optionally set a **Profile folder** launch hint to reopen that profile later.

### Permissions and resource isolation
- Each top-level conversation owns one MCP resource, one loopback CDP endpoint (random path, single client, Origin-checked), and one browser tab group. Child agents share their parent conversation's resources.
- Access, new-site, and risky-action confirmations appear in the independent native `browser-permission` window (`permission.html`). Focus defaults to **Deny**; closing the window rejects the request.
- Site rules (`allow` / `block`), action confirmation categories (payment, send, publish, delete, install, settings, submit, upload, unknown), and grant duration (`conversation` / `turn`) are configured in `Settings -> Security -> Permissions`. Password and OTP inputs remain manual.
- **Stop** releases the conversation's automation and ungroups its tabs while keeping tabs open. Disabling browser control stops all active conversations.

### Action indicator
- The extension renders a whale-tail pointer (`branding/agent-pointer.svg` + `.json`, 45×43.2 CSS px, hotspot `7.2, 7.2`) in an isolated CDP world with a closed shadow root.
- Untouched pages show no pointer. Explicit `browser_click` waits 150–350 ms (400 ms hard deadline including IPC) for pointer arrival before `mousePressed`; target change, scroll, or navigation cancels the click. `prefers-reduced-motion` positions immediately.
- The active tab's favicon shows an animated activity badge (static while waiting for permission) and restores on tab switch or release.

### Updating and repairing without losing bindings
- Stop active browser tasks and resolve pending requests before maintenance.
- Use **Repair** on a failed component; failed repairs keep the previous validated set usable and report `repairFailure` separately.
- After updating DSH Work, prepare the extension directory, click **Reload** (circular arrow) on the browser's extension card, then **Reconnect** in the popup. Handshakes check the loaded source revision (e.g. `0.2.0 · r14`), not just disk files.

## 2. Embedded CEF browser

`internal/embeddedbrowser` provides an application-managed Chromium Embedded Framework (CEF) browser surface integrated with the workbench and automation gateway:
- On **macOS**, the signed `DSH Work.app` embeds `DSH Work` broker (`dev.dsh.embeddedbrowser.broker`) and role-suffixed helpers (`Alerts`, `GPU`, `Plugin`, `Renderer`) backed by `org.cef.framework`.
- Every macOS embedded CEF profile uses a dedicated Keychain item (`DSH Work Browser Safe Storage`, account `DSH Work Browser`) and records its CEF version in `dsh-cef-engine.json`.
- Downloads (`internal/embeddedbrowser/downloads`) and macOS owner supervision (`internal/embeddedbrowser/macowner`) remain under Host lifecycle control.

## 3. Computer control

Engine installation and selection are separate: enabling computer control or selecting an engine only inspects installed components; downloads require an explicit action in `Settings -> Automation -> Computer`. There is no automatic fallback between engines.

### Engines and projected tools

| Engine | Platforms | Capabilities |
|---|---|---|
| **Cua Driver** (`0.28.1` via `@modelcontextprotocol/client@2.2.0`) | Windows | `computer_windows`, `computer_observe` (screenshot + indexed UIA controls), `computer_click`, `computer_type` (append-only after dual native UIA `IsPassword` + `RuntimeId` checks), `computer_key` (with clipboard/system shortcuts withheld), `computer_scroll`, `computer_release`. |
| **AUV** (`@auv-js/sdk@0.0.43` + CLI `0.0.43`) | Windows, macOS (Apple Silicon) | `computer_windows`, `computer_observe` (screenshot), `computer_click` (window-local coordinates), `computer_scroll`, `computer_release`. Private launcher-token named pipe / LaunchAgent; `BACKGROUND_ONLY` delivery. |

Common execution rules:
- Input uses background delivery (`delivery_mode: "background"`) without stealing foreground focus; unsupported routes return an error.
- Native browser-window content and input are always refused (web pages must use browser tools).
- Each action consumes its observation; screenshots are stored via DSH's `createMcpToolDefinition` attachment service alongside a `computer_observation` JSON record.
- **macOS permissions**: Requires Screen & System Audio Recording (screenshots) and Accessibility (clicks). Signed packages launch the AUV LaunchAgent via the main `dsh-work` executable in guard mode so macOS attributes permissions to **DSH Work**; Basic mode attributes them to the DSH helper application instead.

### macOS permission guide
- Quick Start and `Settings -> Automation -> Computer` open one permission dialog for the selected engine. It lists Accessibility and Screen Recording with live state, opens the matching System Settings privacy pane per item, and polls every second until both are granted; closing the dialog dismisses the native guide.
- **Basic mode (`"official"`)**: macOS attributes both permissions to the DSH helper application (`DSH Computer Use.app`). DSH Work probes `permissionStatus` over a short-lived stdio helper connection (closing it immediately so `DSH Computer Use.app` is not running while Screen Recording is toggled, avoiding macOS's "Quit & Reopen" prompt), hosts the native floating drag panel for `DSH Computer Use.app` itself, and refreshes status when the workspace regains focus.
- **Advanced mode (`"auv"`)**: macOS attributes both permissions to **DSH Work**. `internal/macpermissions` probes `AXIsProcessTrusted` and `CGPreflightScreenCaptureAccess` in this process and shows its own native panel: it follows the System Settings window, hides while the application card is dragged into the permission list, reveals the application in Finder on right-click or Return, and closes once the permission is granted.
- When no guide can run (unsupported platform, missing helper, non-bundled application, System Settings unavailable), the service reports an unavailable code that the workspace maps to its own copy, and the dialog offers no guide action.

### Application identity, permissions, and desktop lease
- First observation of an app prompts via the independent permission window. Packaged Windows apps are identified by Package Family Name; other binaries by lowercase executable name + verified Authenticode signer (or full lowercase path).
- DSH Work and its children, password managers, security/credential UI, and elevated processes are blocked before observation. Code editors and terminals default to click-only; high-risk actions require DSH approval and a single-use, argument-bound Host permit.
- **Single desktop owner**: A Windows `Local` named mutex prevents concurrent computer control across DSH Work instances. Engine processes run in supervised Job Objects / process groups. Cleanup failure keeps the Stop bar visible in an error state and blocks further dispatch until resolved.
- **Stop bar & pointer**: `computer-control.html` and `computer-pointer.html` are Host-owned overlays excluded from target discovery. Clicking **Stop** revokes dispatch for the current user-message turn and terminates owned engine work.

## 4. Component management and frozen locks

- Component versions are locked to the running DSH Work release; checking release metadata (cached 1 h, manual **Check for updates**) never downloads files. Newer upstream releases display as pending compatibility.
- Component trees stage and validate before atomically swapping `current.json`. Previous Cua directories (`.driver-previous-*`) and extension directories are backed up for rollback on publication failure.
- Maintenance is refused while browser resources, pending permissions, execution permits, or computer desktop leases are active.
