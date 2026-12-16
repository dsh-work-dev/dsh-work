English | [简体中文](recovery-and-releases.zh-CN.md) | [日本語](recovery-and-releases.ja-JP.md)

# Version Recovery and Release Channels

## 1. Version snapshots and recovery

Version records (internal API: snapshots) restore a profile to a previously verified DSH runtime and plugin dependency set. The daemon owns the manager lock, recovery transaction, and Worker process; closing the UI does not cancel an active recovery.

### Recording and retention
- Normal startup captures dependency inputs before launching the Worker and verifies them again after readiness. Matching inputs update the profile's automatic `last-successful` point and the app-level `last-running` recovery pointer.
- Identical content refreshes the existing point. Automatic retention keeps the 2 most recent points per profile plus any referenced point. Manual points stay until deleted; points referenced by active pointers or an in-flight recovery are protected.
- Recording failure is surfaced in the UI without stopping a healthy Worker or overwriting the prior verified point. Removing an installed runtime does not invalidate version records because restore reinstalls the recorded DSH version.

### Storage contract
- Per-profile points live in `<profile>/.dsh-work/recovery.json`; `state.json` stores only the `last-running` pointer and in-flight recovery stage (`versionRecovery` schema version 1).
- Each point records ID, kind, label, timestamps, Run context, exact DSH version, plugin versions/sources/groups, ordered bundle list, `pnpm-lock.yaml`, required `pnpm-workspace.yaml`, Node and package-manager versions, platform, content digest, and optional automation lock identity (no profile data, conversation history, credentials, or `node_modules`).
- Limits: 64 MiB max per file, 4 MiB max per input file, 32 MiB max combined inputs, 128 max manual points, 1,024 max validated entries. Inputs containing recognized credentials are rejected.

### Restore transaction
1. Preview validates point integrity, digest, platform, matching Node version, adapter availability, automation contract compatibility, and target profile.
2. Stop the current Worker and verify cleanup.
3. Persist recovery stage and force-install the recorded DSH version into its managed runtime directory.
4. Remove direct profile dependencies via DSH's plugin CLI, reapply snapshot inputs, and force-install (`pnpm --force --frozen-lockfile --config.optimistic-repeat-install=false`). Host code never deletes `node_modules` directly.
5. Recapture installed versions/inputs, verify digest, start the Worker, and commit only after readiness passes.

### Failure policy and limits
- `automaticRuntimeRollback` (`true` = automatic recovery, `false` = user choice): cold-start failure targets the profile's `last-successful` point; switch failure targets `last-running`.
- Automatic fallback is bounded to 1 attempt (an interrupted recovery may resume once when automatic mode is enabled). Further failures require explicit user action.
- **Limits**: Supports pnpm registry dependencies with matching Node version (Node is not reinstalled). Local/Git sources, custom overrides, and lockless npm profiles are not reconstructed automatically. Restoring an older DSH version does not downgrade conversation data or DSH Work/extension binaries.

---

## 2. Release channels and update feeds

DSH Work publishes three independent Windows (`amd64`) release channels via `.github/workflows/release.yml`:

| Channel | Version shape | Source | Trigger |
|---|---|---|---|
| `stable` | `X.Y.Z` | Tag commit | Push tag `vX.Y.Z` (`.github/workflows/stable.yml`) |
| `beta` | `X.Y.Z-beta.N` | Tag commit | Push tag `vX.Y.Z-beta.N` (`.github/workflows/beta.yml`) |
| `nightly` | `X.Y.Z-nightly.YYYYMMDD.<run id>` | `main` | Daily `19:17 UTC` if `main` moved, or manual dispatch (`.github/workflows/nightly.yml`) |

`scripts/release-version.mjs` (`internal/release`) is the single authority computing release identity `{version, channel, base, sourceSha, date, runId, fileVersion}`. Nightly base auto-bumps one patch above the highest published stable release if `build/config.yml` is not already higher. Channels do not share SemVer precedence; each build follows its compiled-in channel.

### Linker-injected identity and update trust

`scripts/build-windows.ps1` injects and verifies four `internal/version` symbols: `Value`, `BuildChannel`, `DistributionFeed`, and `DistributionPublisher` (empty for unsigned releases). Local builds omit these and stay non-updatable.

Before running an update installer, `internal/selfupdate` enforces:
1. Downloaded bytes match the feed's `sha512` digest and `size`.
2. Installer embedded version metadata matches the feed's advertised version.
3. If `DistributionPublisher` is compiled in, the installer's Authenticode signature chains to a trusted Windows root (`WinVerifyTrust`, cache-only revocation) and its signer CN matches `DistributionPublisher` exactly.

Optional GitHub signing configuration (`WINDOWS_SIGNING_CERTIFICATE`, `WINDOWS_SIGNING_CERTIFICATE_PASSWORD`, `WINDOWS_PUBLISHER`, optional `WINDOWS_SIGNING_TIMESTAMP_URL`): certificate and publisher must be configured together; a partial configuration fails closed and blocks publication.

### Feeds and promotion

Each channel publishes one Wails schema-v1 `update.json` asset on a prerelease tagged `updater-<channel>`:

```text
https://github.com/dsh-work-dev/dsh-work/releases/download/updater-stable/update.json
https://github.com/dsh-work-dev/dsh-work/releases/download/updater-beta/update.json
https://github.com/dsh-work-dev/dsh-work/releases/download/updater-nightly/update.json
```

Pipeline stages (`cancel-in-progress: false` everywhere):
1. **plan** (`ubuntu-latest`): compute release identity and publication eligibility.
2. **build** (`windows-latest`): sync metadata (`scripts/sync-version.mjs`), build + optionally sign binaries and NSIS installer, verify checksums and version metadata. For publishable builds, install the Full candidate on the disposable runner, compare installed binaries with the build, verify CEF and require both computer engines to pass with the built frontend and animator.
3. **publish** (`ubuntu-latest`): verify installer bytes, generate/verify `wails3 updater manifest`, create GitHub Release (refusing to overwrite an already-published release).
4. **promote** (`ubuntu-latest`, concurrency group `feed-promotion`): run `.github/workflows/promote-feed.sh` against live `update.json`. Promotes only if missing or strictly newer; returns `idempotent` on identical version + digest; refuses older candidates, channel mismatches, digest conflicts, or malformed feeds.
5. **verify-feed** (`windows-latest`): fetch live feed and installer over HTTPS and verify channel + digest.

### Local verification and manual feed repair

```bash
node scripts/release-version.mjs --channel beta --version v0.1.0-beta.1 --source-sha deadbeef
bash .github/workflows/promote-feed.test.sh .github/workflows/promote-feed.sh
actionlint .github/workflows/*.yml
```

If a release published but feed promotion failed, download the release manifest and installer, run `wails3 updater verify -manifest <manifest> -dir <dir>`, run `.github/workflows/promote-feed.sh` against live `update.json`, and upload only on `promote`.

### Packaging editions (Base vs Full)

Both editions ship the same Core Host binary and Managed Component Store (`<CacheRoot>/components/<component>/current.json` with digest and signature verification):

- **Base (`base`)**: Ships the Core Host only without bundled embedded CEF (`lite` is kept as a compatibility alias). First-run setup and auto-bootstrap acquire missing Node and DSH runtimes, and optional components install on demand into the Managed Component Store, reaching full runtime parity with **Full**.
- **Full (`full`)**: Pre-packages embedded CEF alongside the Core Host for immediate availability.

Packaging entrypoints:
- **macOS**: `scripts/package-macos.mjs --edition base|full` (`wails3 task package:darwin` for Full, `wails3 task package:darwin:base` for Base; `lite` and `package:darwin:lite` remain compatibility aliases). For local macOS development (`wails3 task dev`), `scripts/wrap-macos-dev-app.mjs` wraps `bin/dsh-work` into an ad-hoc signed `bin/DSH Work Dev.app` bundle (`build/darwin/Info.dev.plist`) so `UNUserNotificationCenter`, TCC permissions, and Dock identity work without a release bundle.
- **Windows**: `scripts/build-windows.ps1 -Edition base|full` and `scripts/package-windows.ps1 -Edition base|full` (`lite` accepted as a compatibility alias).

### Resumable downloads and mirror failover

- **Verified HTTP downloads** (`internal/acquisition/verified_download.go`): `VerifiedHTTPDownloader` and `VerifiedArchive` write into `<destination>.part` alongside `<destination>.part.json`, resuming interrupted transfers via HTTP `Range` and `If-Range` (`206` append, `200` full restart, `416` full-file SHA-256 check or clean retry). Full-file SHA-256 verification runs before atomic rename to the final path. When a transfer stalls past `StallTimeout` (default `20s`), the attempt is canceled so `acquisition.Acquire` fails over to mirror candidates while retaining `.part` data for resume.
- **Automation package registry fallback** (`internal/platform/automationpackages/installer.go`): Tries `https://registry.npmjs.org/` first and falls back to `https://registry.npmmirror.com/`. During mirror installation, `package-lock.json` URLs are rewritten temporarily and restored to the canonical `package-lock.json` before atomic publication.

### Current release limits
- Automated release feeds publish Windows `amd64` installers only; macOS packaging (`task package:darwin` / `task package:darwin:base`) is built separately without an in-app updater feed yet.
- Nightly retention cleanup is not automated.
- Feeds are served directly from GitHub Releases with no mirror configured.
