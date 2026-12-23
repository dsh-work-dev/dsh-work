[English](recovery-and-releases.md) | 简体中文 | [日本語](recovery-and-releases.ja-JP.md)

# 版本恢复与发布通道

## 1. 版本快照与恢复

版本记录（内部 API 称快照）用于将 Profile 恢复到先前校验通过的 DSH 运行时与插件依赖集合。daemon 持有管理器锁、恢复事务与 Worker 进程；关闭 UI 不会取消正在进行的恢复。

### 记录与保留
- 正常启动在拉起 Worker 前采集依赖输入，并在就绪后再次核验。输入匹配时，更新该 Profile 的自动 `last-successful` 记录点以及应用级 `last-running` 恢复指针。
- 内容完全一致时仅刷新既有记录点。自动保留策略为每个 Profile 保留最近 2 个记录点以及所有被引用的记录点。手动记录点持续保留直至被删除；被活跃指针或进行中恢复引用的记录点受保护。
- 记录失败会在 UI 中提示，但不停止健康运行的 Worker，也不覆盖先前已验证的记录点。移除已安装运行时不会使版本记录失效，因为恢复时会重新安装所记录的 DSH 版本。

### 存储契约
- 单 Profile 记录点存放在 `<profile>/.dsh-work/recovery.json`；`state.json` 仅保存 `last-running` 指针与进行中的恢复阶段（`versionRecovery` schema 版本 1）。
- 每个记录点包含 ID、类型、标签、时间戳、Run context、精确 DSH 版本、插件版本/来源/分组、有序 bundle 列表、`pnpm-lock.yaml`、必需的 `pnpm-workspace.yaml`、Node 与包管理器版本、平台、内容摘要及可选自动化锁标识（不含 Profile 数据、对话历史、凭证或 `node_modules`）。
- 限制：单文件上限 64 MiB、单输入文件上限 4 MiB、合并输入上限 32 MiB、手动记录点上限 128 个、校验条目上限 1,024 条。包含可识别凭证的输入将被拒绝。

### 恢复事务
1. 预览阶段校验记录点完整性、摘要、平台、匹配的 Node 版本、适配器可用性、自动化契约兼容性与目标 Profile。
2. 停止当前 Worker 并确认清理完成。
3. 持久化恢复阶段，并将记录的 DSH 版本强制安装至受管运行时目录。
4. 通过 DSH 插件 CLI 移除 Profile 直接依赖，重新写入快照输入，并强制安装（`pnpm --force --frozen-lockfile --config.optimistic-repeat-install=false`）。宿主代码从不直接删除 `node_modules`。
5. 重新采集已安装版本与输入，校验摘要，启动 Worker，仅在就绪校验通过后提交。

### 失败策略与限制
- `automaticRuntimeRollback`（`true` = 自动恢复，`false` = 由用户选择）：冷启动失败回退至该 Profile 的 `last-successful` 记录点；切换失败回退至 `last-running`。
- 自动回退上限为 1 次（启用自动模式时，中断的恢复可续行一次）。后续失败需用户显式操作。
- **限制**：支持 Node 版本匹配的 pnpm 仓库依赖（不重新安装 Node）。本地/Git 来源、自定义覆盖以及无锁文件的 npm Profile 不支持自动重建。恢复旧版 DSH 不会降级对话数据或 DSH Work/扩展二进制文件。

---

## 2. 发布通道与更新源

DSH Work 通过 `.github/workflows/release.yml` 发布三个独立的 Windows（`amd64`）发布通道：

| 通道 | 版本格式 | 来源 | 触发条件 |
|---|---|---|---|
| `stable` | `X.Y.Z` | Tag 提交 | 推送标签 `vX.Y.Z`（`.github/workflows/stable.yml`） |
| `beta` | `X.Y.Z-beta.N` | Tag 提交 | 推送标签 `vX.Y.Z-beta.N`（`.github/workflows/beta.yml`） |
| `nightly` | `X.Y.Z-nightly.YYYYMMDD.<run id>` | `main` | 每日 `19:17 UTC`（当 `main` 有新提交时）或手动触发（`.github/workflows/nightly.yml`） |

`scripts/release-version.mjs`（`internal/release`）是计算发布标识 `{version, channel, base, sourceSha, date, runId, fileVersion}` 的唯一权威。若 `build/config.yml` 未高于已发布的最高正式版，nightly 基础版本会自动在其上递增一个修订号。各通道不共享 SemVer 优先级；每个构建仅跟踪其编译期绑定的通道。

### 链接期注入标识与更新信任链

`scripts/build-windows.ps1` 注入并校验四个 `internal/version` 符号：`Value`、`BuildChannel`、`DistributionFeed` 与 `DistributionPublisher`（未签名发布为空）。本地构建省略这些符号，保持不可自更新状态。

运行更新安装程序前，`internal/selfupdate` 强制校验：
1. 下载字节与更新源的 `sha512` 摘要及 `size` 一致。
2. 安装程序内嵌的版本元数据与更新源宣称的版本一致。
3. 若编译期注入了 `DistributionPublisher`，安装程序的 Authenticode 签名必须链接至受信任的 Windows 根证书（`WinVerifyTrust`，仅缓存吊销检查），且签名者 CN 与 `DistributionPublisher` 完全匹配。

可选的 GitHub 签名配置（`WINDOWS_SIGNING_CERTIFICATE`、`WINDOWS_SIGNING_CERTIFICATE_PASSWORD`、`WINDOWS_PUBLISHER`、可选 `WINDOWS_SIGNING_TIMESTAMP_URL`）：证书与发布者必须同时配置；部分配置将按 fail-closed 原则阻断发布。

### 更新源与晋升流程

每个通道在标签为 `updater-<channel>` 的 prerelease 上发布一份 Wails schema-v1 `update.json` 资产：

```text
https://github.com/dsh-work-dev/dsh-work/releases/download/updater-stable/update.json
https://github.com/dsh-work-dev/dsh-work/releases/download/updater-beta/update.json
https://github.com/dsh-work-dev/dsh-work/releases/download/updater-nightly/update.json
```

流水线阶段（全局设置 `cancel-in-progress: false`）：
1. **plan**（`ubuntu-latest`）：计算发布标识与发布资格。
2. **build**（`windows-latest`）：同步元数据（`scripts/sync-version.mjs`），构建并按需签名二进制与 NSIS 安装包，校验校验和与版本元数据。对可发布的构建，在一次性运行器上安装 Full 候选包，比对安装文件与构建产物，验证 CEF，并要求两个电脑操作引擎使用本次构建的前端和动画程序通过验收。
3. **publish**（`ubuntu-latest`）：校验安装包字节，生成/校验 `wails3 updater manifest`，创建 GitHub Release（拒绝覆盖已发布的 Release）。
4. **promote**（`ubuntu-latest`，并发组 `feed-promotion`）：针对线上 `update.json` 运行 `.github/workflows/promote-feed.sh`。仅当缺失或严格更新时晋升；版本与摘要均一致时返回 `idempotent`；拒绝更旧候选、通道不匹配、摘要冲突或格式错误的更新源。
5. **verify-feed**（`windows-latest`）：通过 HTTPS 拉取线上更新源与安装包并校验通道与摘要。

### 本地验证与手动修复更新源

```bash
node scripts/release-version.mjs --channel beta --version v0.1.0-beta.1 --source-sha deadbeef
bash .github/workflows/promote-feed.test.sh .github/workflows/promote-feed.sh
actionlint .github/workflows/*.yml
```

若 Release 已发布但更新源晋升失败，可下载该 Release 的 manifest 与安装包，运行 `wails3 updater verify -manifest <manifest> -dir <dir>`，再针对线上 `update.json` 执行 `.github/workflows/promote-feed.sh`，仅在返回 `promote` 时上传。

### 打包版本（Base 与 Full）

两个版本共用同一份 Core Host 二进制与受管组件仓库（`<CacheRoot>/components/<component>/current.json`，带摘要与签名校验）：

- **Base（`base`）**：仅包含 Core Host，不预打包内置 CEF（保留 `lite` 作为兼容别名）。首次运行配置与自动引导获取缺失的 Node 与 DSH 运行时，可选组件按需安装至受管组件仓库，安装后运行时行为与 **Full** 完全一致。
- **Full（`full`）**：随 Core Host 预打包内置 CEF，开箱即用。

打包入口：
- **macOS**：`scripts/package-macos.mjs --edition base|full`（Full 使用 `wails3 task package:darwin`，Base 使用 `wails3 task package:darwin:base`；`lite` 与 `package:darwin:lite` 保留为兼容别名）。在本地 macOS 开发（`wails3 task dev`）中，`scripts/wrap-macos-dev-app.mjs` 将 `bin/dsh-work` 封装为带 ad-hoc 签名的 `bin/DSH Work Dev.app`（`build/darwin/Info.dev.plist`），使 `UNUserNotificationCenter`、TCC 权限与 Dock 标识无需正式打包即可生效。
- **Windows**：`scripts/build-windows.ps1 -Edition base|full` 与 `scripts/package-windows.ps1 -Edition base|full`（接受 `lite` 作为兼容别名）。

### 断点续传下载与镜像容灾

- **经校验的 HTTP 下载**（`internal/acquisition/verified_download.go`）：`VerifiedHTTPDownloader` 与 `VerifiedArchive` 将数据写入 `<destination>.part` 及 `<destination>.part.json` 伴随文件，通过 HTTP `Range` 与 `If-Range` 续传中断的传输（`206` 追加、`200` 全量重启、`416` 全文件 SHA-256 校验或清理重试）。在原子重命名至最终路径前执行全文件 SHA-256 校验。当传输停滞超过 `StallTimeout`（默认 `20s`）时取消本次尝试，由 `acquisition.Acquire` 切换至镜像候选源并保留 `.part` 数据以供续传。
- **自动化包源镜像回退**（`internal/platform/automationpackages/installer.go`）：优先使用 `https://registry.npmjs.org/`，失败时回退至 `https://registry.npmmirror.com/`。镜像安装期间临时改写 `package-lock.json` 源地址，并在原子发布前恢复标准 `package-lock.json`。

### 当前发布限制
- 自动发布更新源目前仅发布 Windows `amd64` 安装包；macOS 打包（`task package:darwin` / `task package:darwin:base`）单独构建，尚无应用内更新源。
- Nightly 历史版本清理尚未自动化。
- 更新源直接由 GitHub Releases 提供，未配置镜像。
