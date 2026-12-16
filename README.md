English | [简体中文](README.zh-CN.md) | [日本語](README.ja-JP.md)

# DSH Work

DSH Work is a local-first desktop host for [DeepSeek Harness (DSH)](https://github.com/deepseek-ai/deepseek-harness). It runs a versioned DSH runtime as a managed desktop application while leaving agents, conversations, plugins, and Workspaces under DSH ownership.

## Core capabilities

- **Local-first privacy**: The managed `dsh-work` profile disables product analytics, desktop and feedback telemetry, session-log contribution, and plugin-inventory reporting. Functional traffic goes only to the model provider, web tools, or browser integrations you enable.
- **Process isolation**: A per-user background daemon owns the DSH Worker, tray, Desktop Pet, notifications, and automation leases. Closing or crashing the UI window leaves background tasks running.
- **Runtime and profile management**: Manage DSH and Node runtimes, profiles, third-party and official plugins, version snapshots, and automatic or manual recovery.
- **Desktop and browser automation**: Control Chrome/Edge via the unpacked extension, use the embedded CEF browser, or run scoped computer control (Cua Driver on Windows, AUV on Windows/macOS) gated by an independent permission window.
- **Unified workbench**: Custom top bar, replaceable startup splash, multi-theme appearance engine with DSH synchronization, Desktop Pet overlay, and an Overview dashboard that stays usable even when DSH is stopped.

## Quick start

Check `toolchain.lock.json` for pinned tool versions (Go 1.25.14, Wails v3.0.0-beta.16, Node.js ^24.22.3 || >=26.13.1, npm >= 11).

```bash
wails3 task frontend:install
wails3 task dev
```

Run the local verification suite:

```bash
wails3 task verify
```

Build the desktop app and manager CLI:

```bash
wails3 task build
wails3 task build:dsh-work
```

## Documentation

Read the full specification in [docs/README.md](docs/README.md):

- [Product specification](docs/product.md) — purpose, glossary, ownership boundaries, and platform status
- [Architecture](docs/architecture.md) — process topology, IPC, host plugins, storage, and runtime invariants
- [UI specification](docs/ui-spec.md) — multi-surface layout, design system, themes, Settings, Overview, and Desktop Pet
- [Automation](docs/automation.md) — browser control, embedded browser, computer control, and component management
- [Recovery and releases](docs/recovery-and-releases.md) — version snapshots, recovery policy, release channels, and update feeds
- [Verification and safety](docs/verification.md) — security boundaries, local verification, and CDP UI checks
- [Contributing](CONTRIBUTING.md) — toolchain, workflow, CLI usage, and engineering rules

## License and brand

DSH Work is licensed under [AGPL-3.0-only](LICENSE), except where a component declares another license (such as the Apache-2.0 `browser-extension/`). Commercial use is permitted under AGPL-3.0-only. Discretionary written exceptions are described in [COMMERCIAL.md](COMMERCIAL.md). See [docs/licensing.md](docs/licensing.md) and [docs/branding.md](docs/branding.md) for licensing, attribution, and brand rules.
