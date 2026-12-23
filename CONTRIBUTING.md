English | [简体中文](CONTRIBUTING.zh-CN.md) | [日本語](CONTRIBUTING.ja-JP.md)

# Contributing to DSH Work

## Contributor licensing

DSH Work uses `AGPL-3.0-only` and reserves discretionary written licensing exceptions. Before submitting copyrightable code, open a [licensing inquiry](https://github.com/dsh-work-dev/dsh-work/issues) to execute a contributor agreement covering both AGPL distribution and commercial relicensing.

A pull request or sign-off alone does not grant commercial relicensing rights. Maintainers do not merge external copyrightable contributions until a signed agreement is on file. Agreements are stored privately, not in public PRs. See [docs/licensing.md](docs/licensing.md).

## Toolchain

Use the versions pinned in `toolchain.lock.json`:

- Go `1.25.14`
- Wails CLI and Go module `v3.0.0-beta.16`
- Node.js `^24.22.3 || >=26.13.1`
- npm `>= 11` (frontend dependencies pinned by `frontend/package-lock.json`)

Use your machine's resolved Go, Node, npm, and Wails environment. Do not relocate `GOPROXY`, `GOCACHE`, `GOMODCACHE`, npm cache, or pnpm store paths to work around sandbox errors.

Install frontend dependencies:

```bash
wails3 task frontend:install
```

Install the pinned local DSH fixture for real-DSH smoke tests (explicit dev action; normal app startup never runs this):

```bash
wails3 task setup:dsh
```

## Development workflow

Start the Wails development loop:

```bash
wails3 task dev
```

To inspect the running UI without taking over the mouse or keyboard, follow [docs/verification.md](docs/verification.md).

Run all local checks before opening a PR:

```bash
wails3 task verify
```

Targeted checks:

```bash
wails3 task format:check
wails3 task test
wails3 task frontend:test
wails3 task frontend:typecheck
wails3 task frontend:build
wails3 task docs:check
```

Build and run binaries:

```bash
wails3 task build
wails3 task build:dsh-work
wails3 task run
```

Platform-specific checks and packaging:

- Windows real-DSH tracer bullet: `wails3 task test:windows-real-dsh`
- Windows integrated desktop lifecycle: `wails3 task test:desktop`
- Windows per-user NSIS installer (requires NSIS `3.12.0` on `PATH` or default install location): `wails3 task package:windows`
- macOS Apple Silicon app and DMG (requires `DSH_WORK_MAC_CEF_SDK`): `wails3 task package:darwin`

## Manager CLI

`bin/dsh-work-cli` connects to the running per-user daemon for online operations. When no daemon is reachable, it falls back to locked offline access for manager commands (never bypassing an active lock). `status` and `restart` require a running daemon. `stop --wait` is idempotent when stopped. The CLI never starts the daemon automatically.

```bash
bin/dsh-work-cli status
bin/dsh-work-cli runtime list
bin/dsh-work-cli profile list
bin/dsh-work-cli use --runtime "<runtime-id>" --data-directory dsh-work --profile dsh-work
bin/dsh-work-cli plugin list --data-directory dsh-work --profile dsh-work
```

## Release branches

- `main`: DSH release candidates and stable releases.
- `dsh-preview`: DSH alpha releases. Land ordinary changes on `main` and merge into `dsh-preview`. Pin and verify an exact DSH version on each branch before switching runtimes.

## Engineering rules

- Ship one end-to-end slice at a time.
- Keep OS, Wails, and DSH details behind narrow adapters. Keep policy and lifecycle state in domain modules.
- Prefer mature, maintained dependencies over custom infrastructure. Record the reason when custom code is required.
- Return typed results and stable `lifecycle.ErrorCode` values. Never parse display text as a control protocol.
- Give every process, goroutine, timer, subscription, and buffer one owner and a bounded lifetime. Propagate cancellation and verify cleanup on every terminal path.
- Preserve user-owned DSH data by default. Document compatibility contracts for any persisted or wire format change.
- Never expose arbitrary native methods to WebView content, and never log credentials, tokens, cookies, sensitive form inputs, or full page content.
- Keep platform differences inside platform adapters and report unsupported behavior honestly.
- Follow [docs/ui-spec.md](docs/ui-spec.md) for all interface changes.

## RED knowledge workflow

`red.toml` maps the repository's Research, Evolve, and Document locations:

- `.research/records/` — unresolved investigations and evidence (local, not tracked in Git).
- `.evolve/` — active or proposed changes (local, not tracked in Git).
- Document paths (`README*.md`, `CONTRIBUTING.md`, `COMMERCIAL.md`, `AGENTS.md`, `docs/**`) — accepted end-state specifications.

Update Document paths when changes are accepted, keep formal docs synchronized in `en`, `zh-CN`, and `ja-JP`, and verify with:

```bash
red check --json
wails3 task docs:check
```

## Review checklist

Before requesting review, confirm:

- Observable behavior matches the end-state docs in all three languages.
- Key boundary or dependency decisions are recorded in the governing doc section.
- Cancellation, failure, and cleanup paths are covered by contract or E2E tests.
- Logs, diagnostics, and fixtures contain no secrets or personal data.
- `wails3 task verify` passes cleanly.
