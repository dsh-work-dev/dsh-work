[English](architecture.md) | 简体中文 | [日本語](architecture.ja-JP.md)

# 架构说明

## 进程拓扑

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

daemon 持有宿主权限、管理器状态、Worker 生命周期、托盘、桌面宠物、通知与自动化租约。UI 客户端投影 daemon 状态；UI 崩溃或窗口关闭不会中断后台任务。daemon 是每用户进程，而非远程服务或系统级 Windows 服务。

## 模块映射

| 模块 | 职责 |
|---|---|
| `main.go` | 嵌入式前端资源与桌面入口 |
| `cmd/dsh-work` | 管理器 CLI（`dsh-work-cli`），支持在线控制 daemon 或加锁离线操作 |
| `cmd/dsh-cef-owner-mac` | macOS 内置 CEF 浏览器宿主辅助进程 |
| `internal/desktopapp` | daemon/UI 进程装配、窗口/菜单生命周期、daemon 流读取与按窗口分发 |
| `internal/daemon` | 当前用户 IPC 服务、`/control` 分发、`/stream` NDJSON 推送与 Worker HTTP 转发 |
| `internal/hostevents` | 传输无关的状态主题与带过期时间的一次性命令 |
| `internal/presence` | 按界面追踪焦点，用于通知抑制与页面跳转 |
| `internal/desktopclient` | 从受信任 UI 界面指向 daemon 的强类型 Wails 服务代理 |
| `internal/app` | 宿主命令、管理器编排、恢复事务与进程锁 |
| `internal/lifecycle` | 窗口关闭/退出策略、退出前检查、`Capabilities` 能力矩阵与强类型 `ErrorCode` 词汇表 |
| `internal/supervisor` | 平台无关的 Worker 进程监管契约 |
| `internal/platform` | 操作系统适配器（`windows`：Job Object、命名管道、原子替换；`mac`：Unix 套接字、Mach 对端认证、LaunchAgent、经 `supervisor_darwin.go` / `runtime_darwin.go` 的直接进程组监管；`linux`：共享契约） |
| `internal/dshadapter` | DSH 启动（`MinimumVersion` = `0.2.0-rc.2`）、Node 最低版本检查（`0.2.2-rc.1+` 要求 `>= 24.9.0`）、就绪检测、Profile/插件 CLI 语法与故障归因 |
| `internal/dshmanager` | 运行时目录、Profile、插件操作、版本快照、`state.json` 与 `.dsh-work/` 持久化 |
| `internal/acquisition` | 支持 HTTP `Range`/`If-Range` `.part` 断点续传下载（`verified_download.go`）、SHA-256 校验、`StallTimeout` 镜像切换、暂存与原子发布 |
| `internal/workspacecontext` | 按世代隔离的 DSH Workspace 上下文 |
| `internal/workerchannel` | 按世代隔离的 Worker 管道通道、认证 Cookie Jar 与活动生命周期 |
| `internal/workeripc` | 承载上游 HTTP 字节流的当前用户认证 OS 管道（按世代生成 HMAC） |
| `internal/desktopbridge` | Worker 资源/HTTP 代理、`/api/remote.mux` WebSocket 承载、上传/导出字节流与外链策略 |
| `internal/accountcallback` | daemon 持有的环回 OAuth 回调监听（`127.0.0.1`）与结果页 |
| `internal/hostplugins` | 内置 DSH 插件（`shell`、`account`、`pet`、`overview`、`automation`），每次启动经 `--patch` 挂载 |
| `internal/dshactivity` | 来自 `@dsh-work/pet` 的 SSE 活动投影与对话跳转 |
| `internal/dshinteraction` | 按工作台窗口上报的待处理 DSH 提问、审批与计划审查 |
| `internal/overviewpc` | 面向 Overview 的只读 5 s 本机采样（CPU、内存、磁盘、Worker Job 树角色） |
| `internal/settings` | 带版本号的宿主偏好设置（`settings.json`：语言、外观、恢复、宠物、通知、窗口几何） |
| `internal/storagepaths` | `config.toml` 存储根目录解析与迁移 |
| `internal/splash` | UI 持有的启动画面目录、媒体导入（<= 200 MiB）与受限 `/__splash/<id>` 服务 |
| `internal/automation` | 浏览器/电脑控制能力状态、绑定、策略、一次性许可、`browserruntime`、`browsernative`、`computerruntime`、`computeruia` |
| `internal/browserhost` | Chrome/Edge 原生宿主注册、父进程准入校验与未打包扩展发布 |
| `internal/embeddedbrowser` | 应用托管的 CEF 浏览器、`distribution`、`downloads` 与 `macowner` 监管 |
| `internal/notifications` | 通知词汇表、策略评估、路由与有界去重（1,024 条 ID） |
| `internal/nativeui` | 原生菜单、Toast 激活器注册、窗口几何持久化与宠物命中测试 |
| `internal/pet` | 纯数据宠物目录适配器（Codex v1/v2、`dsh-pet.json`、社区 `config.jsonc`+WebM）、缓存与时间线 |
| `internal/redact` | Worker 输出与日志共用的密钥脱敏 |
| `internal/logging` | 按进程划分的结构化 JSONL 日志（`slog` + `lumberjack.v2`）、轮转与崩溃捕获 |
| `internal/diagnostics` | 7 天问题聚合、脱敏 Markdown 报告（<= 12 KB）与诊断 ZIP 包（<= 24 MB） |
| `internal/release` & `internal/selfupdate` | 发布版本计算、更新源校验与 SHA-512/版本/Authenticode 更新安装 |
| `frontend` | 多入口 Solid 2.0 + 框架无关 UI 界面 |

## 依赖方向

领域与策略包仅依赖值对象与窄接口；Wails、DSH、操作系统与文件系统原语位于边界层。前端仅调用经代码生成且在白名单中的 `internal/desktopclient` 绑定；`DSH` iframe 内容没有任何直接的宿主或文件系统权限。

## 桌面端与 Worker 通信

- **UI <-> Daemon IPC**：Windows 使用带当前用户 SID ACL 且拒绝远程客户端的 `go-winio` 命名管道；macOS 使用位于私有每用户目录、带 Mach 对端认证的 Unix 域套接字。控制 IPC 不开放任何 TCP/UDP 监听。
- **状态推送（`GET /stream`）**：daemon 推送 NDJSON 状态主题（`lifecycle`、`worker-url`、`update`、`preferences`、`acquisition`，以及 `daemon.Snapshot.Capabilities`）、带过期时间的一次性命令以及 10 s 心跳。重连 UI 会收到完整主题状态及最多 64 条暂存命令。下载进度节流至 250 ms。落后超过 256 条消息的慢客户端或静默 30 s 的流会关闭并令 UI 客户端干净退出。UI 通过 `HostService.GetCapabilities` 读取能力矩阵，并订阅 `"capabilities"` 实时事件。
- **Worker 传输**：每个 Worker 世代创建一条全新的认证 OS 管道，并附带本次启动专用的 HMAC 凭证。Node 承载层直接从选定运行时可执行文件解析 DSH 的 `WebServer`/`Service`，以逻辑权威 `http://127.0.0.1:1` 监听该管道（不开启 TCP 监听）。
- **WebView <-> Worker 承载**：
  - 有限 HTTP（`/api`、RPC、静态资源）：经 Wails 资源处理器使用原生 `fetch`。
  - DSH 网关 `/api/remote.mux`：Wails 字节流（`worker-websocket`，仅允许此精确同源路径）。
  - 附件上传 `/api/session/uploadFileBinary`：Wails 字节流（`worker-fetch`，64 KiB 分块带背压）。
  - 会话导出 `/api/session.export`：宿主弹出保存路径并直接写入 ZIP（压缩包不经过 WebView）。
- **源隔离**：受信任外壳运行在 `http://wails.localhost`，带有 `Content-Security-Policy: frame-ancestors 'none'`。DSH 运行在 `http://wails.localhost:48217` 的 iframe 中（固定标签以确保浏览器存储在重启后保留）。Host 为 `wails.localhost:48217` 的请求被赋予 Worker 角色；来自 DSH frame 指向外壳路由或 `/wails/*` 管理绑定的跨源请求均被拒绝。
- **OAuth 回调**：daemon 独占一个 `127.0.0.1` 临时端口 HTTP 监听（唯一的 TCP 监听），为当前活跃 Worker 世代提供 `GET /` 与 `GET /oauth/callback`，并返回指向 `dsh-work://open` 的结果页。

## 宿主插件

五个内置 DSH 插件按应用版本+摘要解包，每次启动通过 `--patch` 挂载于用户 Profile 之外：
- `@dsh-work/shell` — 注入 `__DSH_TRANSPORT__`（`ownsHost: true`），桥接菜单命令、快捷键、外链策略、模态遮罩与 DSH 实时主题同步。
- `@dsh-work/account` — 注入 `dshDesktop` 与 `globalThis.dshOnboarding = { setActive, hasApiKey }`（`internal/hostplugins/account/client.js`）以无缝衔接 DSH 的桌面登录与引导流程，在系统浏览器中打开 OAuth URL，并上报退出登录状态。
- `@dsh-work/pet` — 通过 SSE 流式推送会话活动快照，上报待处理交互，打开目标对话（`dsh-open-session`），并提供 `/__dshwork/quit-inspection`。
- `@dsh-work/overview` — 在 Worker 通道上提供 `GET /__dshwork/overview`，并注册 `sidebar.panellist` 中的 Overview 按钮。
- `@dsh-work/automation` — 将 `exec.agent` 映射到顶层会话，并通过受认证的宿主网关转发工具调用。

当电脑控制在 macOS 或 Windows 上以 `"official"` 模式运行且解析到的 DSH 运行时包含 `@deepseek-ai/dsh-cua-bundle` 时，`internal/hostplugins/overlay.go`（`OfficialCUAEntries`）会在同一启动覆层中追加官方 CUA Cordis 条目（`@deepseek-ai/dsh-computer-use`、平台提供方包、`@deepseek-ai/dsh-cua`）。macOS 提供方包自 DSH `0.2.3-alpha` 起为 `@deepseek-ai/dsh-cua-macos`，在 `0.2.2` 线为 `@deepseek-ai/dsh-experimental-cua-macos`；覆层挂载运行时实际提供的那一个，并从该运行时自带的 `dsh-cua-bundle` 补丁读取 Cordis 节点 id 与 inject，使提供方改名不会再静默导致官方 CUA 未挂载。

## 存储布局

`config.toml`（位置固定不迁移）分别定位 App data 与 User data（可在 `Settings -> System -> Storage` 单独迁移）：

| 根目录 | Windows | macOS | Linux |
|---|---|---|---|
| `config.toml` | `%LOCALAPPDATA%\dsh-work` | `~/Library/Application Support/dsh-work` | `$XDG_CONFIG_HOME/dsh-work` |
| App data | `%APPDATA%\dsh-work` | `~/Library/Application Support/dsh-work` | `$XDG_DATA_HOME/dsh-work` |
| User data（受管 DSH 主目录） | `%USERPROFILE%\.dsh-work` | `~/.dsh-work` | `~/.dsh-work` |
| 缓存与日志 | `%LOCALAPPDATA%\dsh-work` | `~/Library/Caches`, `~/Library/Logs` | `$XDG_CACHE_HOME`, `$XDG_STATE_HOME` |

- **User data** 遵循官方 `$DSH_HOME` 布局，并在各 Profile 下存放 `.dsh-work/`（`recovery.json`、`provenance.json`、备份）。
- **App data** 存放可重建状态：运行时、Node、宿主插件、`settings.json`、`state.json`、`overview-journal.json`、`overview-cache.json`、`splash/catalog.json`、`browser-native/` 与更新文件。
- **持久化契约**：`state.json` 不含顶层 schema 标记但保持字段兼容（原子替换、忽略未知字段、校验必需标识）。`settings.json` 带有显式版本号。在 Windows 上，数据根目录下的受限版本文件读取使用 `google/safeopen`，以在保留路径穿越防护的同时避免重定向 AppData 上的 `os.Root` 重解析点错误。

## 运行时、Profile 与插件契约

- **运行时目录**：以实测 `--version` 输出为准；低于 `MinimumVersion`（`0.2.0-rc.2`）的运行时将被拒绝。pnpm 安装使用 `package-import-method=clone-or-copy`，防止被锁定的原生模块牵连其他运行时。移除操作先重命名移出，再尽力删除。
- **受管 `dsh-work` Profile**：由 `internal/dshadapter` 维护（`@deepseek-ai/dsh-base`、`@deepseek-ai/dsh-web-app`），在 `cordis.patch.yml` 中强制执行隐私契约，同时保留自定义行与注释。不可重命名或删除。`Import from DSH` 执行增量、非破坏性合并，冲突时以 DSH Work 为准。
- **插件启用控制**：在 Ready 状态下，切换插件或加载器条目会调用 DSH 的 `setBundleEnabled`/`setPluginEnabled`。启动失败（无 Worker 运行）时，宿主可在 `dsh.profile.bundles` 中持久化禁用或移除故障 Profile 的第三方 bundle（因 DSH 会话数据损坏导致的失败除外）。
- **首次运行自动引导与能力矩阵**：只要 `RuntimeInstaller` 与 `NodeInstaller` 均可用，daemon 即配置 `BootstrapDSHVersion`（`desktopbridge.EmbeddedBrowserRuntime`），使全新安装在各平台自动获取缺失的 Node 与 DSH 运行时并准备受管 `dsh-work` Profile。运行时功能可用性以 `lifecycle.Capabilities`（`runtimeInstall`、`embeddedBrowser`、`externalBrowser`、`computerControl`、`notifications`、`pet`，每项包含 `available`、`reason` 与 `remediation`）通过 `HostService.GetCapabilities`、`daemon.Snapshot.Capabilities` 与 `"capabilities"` 实时事件发布。
- **macOS Worker 监管**：当存在已签名的 CEF 宿主发布物时，`internal/platform/mac/runtime_darwin.go` 使用 `macowner.RestrictedDSHAdapter`；在 Base 构建与未打包开发环境中回退至直接进程组监管（`internal/platform/mac/supervisor_darwin.go`）。
- **内置 CEF 解析与按需安装**：内置 CEF 按三级链路解析（`bundled` -> `managed` 位于 `<CacheRoot>/components/embedded-cef/current.json` -> `missing`），经 `distribution.InspectManaged` 与 `macowner.OpenManagedPublication` 执行严格的摘要与代码签名校验。按需安装由 `internal/embeddedbrowser/distribution/installer.go`（`ManagedInstaller`、`ResolveComponentRelease`、`DSH_WORK_CEF_COMPONENT_MANIFEST`）执行，通过 `EmbeddedBrowserService.GetComponentInstallState` 与 `EmbeddedBrowserService.InstallComponent` 暴露，推送 `"embedded-browser-install"` 进度事件，并在完成后触发 `"capabilities"` 实时刷新。
- **断点续传下载与镜像容灾**：`internal/acquisition/verified_download.go`（`VerifiedHTTPDownloader` / `VerifiedArchive`）将下载写入 `<destination>.part` 与 `.part.json` 伴随文件，通过 HTTP `Range` / `If-Range` 续传（`206`/`200`/`416`），在原子重命名前完成全文件 SHA-256 校验，并在触发 `StallTimeout` 时切换至镜像候选源。`internal/platform/automationpackages/installer.go` 支持从 `registry.npmjs.org` 回退至 `registry.npmmirror.com`，并在发布前恢复标准 `package-lock.json`。

## 安装包、打包与通知

- **Windows NSIS 安装包**（`build/windows/nsis/project.nsi`）：每用户安装，使用受 `Global\dsh-work-installer-<SID>` 保护的原子目录交换（`<dir>.new` / `<dir>.recovery`）。注册 `dsh://`（备份原有处理程序）与 `dsh-work://`。卸载默认保留用户数据；勾选“Delete user data”时调用 `dsh-work-cli data purge --yes --during-uninstall`。
- **macOS 应用包**（`DSH Work.dmg` -> `DSH Work.app`）：已签名的 `dsh-work` 可执行文件（`com.local.dsh-work`），内置 CEF broker（`dev.dsh.embeddedbrowser.broker`）、辅助进程及独立钥匙串项（`DSH Work Browser Safe Storage`）。
- **通知**：固定 Windows AppUserModelID 与 CLSID（正式版 `dsh-work` / `{ca84fd06-433b-4c75-84ba-c74220f1f290}`；开发版 `dsh-work-dev` / `{2b99be78-db90-4fa9-9880-9221bd0a6cb8}`）。待处理 DSH 交互除非所属窗口已聚焦且正在查看该会话，否则发送通知；审批按钮向 DSH 的 `PendingApproval.answer()` 分发 `dsh-answer-approval`（30 s TTL）。

## 日志与诊断

三层单向管线：`redact` -> `logging` -> `diagnostics` -> daemon -> `desktopclient` -> frontend。
- 日志保留在本地不随数据迁移的日志根目录（目录 `0700`，文件 `0600`），经 `lumberjack.v2` 轮转：`daemon.log`（5 MB × 5，14 天）、`worker.log`（10 MB × 3，7 天）、`ui.log`（2 MB × 3，14 天）、`crash/`（最新 10 份，30 天）。
- 写入时即脱敏密钥；导出问题汇总、报告或诊断包时将主目录路径脱敏为 `~`，主机名脱敏为 `<host>`。
- `verboseLogging` 同时将 daemon 与 UI 的 `slog.LevelVar` 切换为 `DEBUG`。前端错误批量写入 `LogService.Write`（上限 50 条/分钟）。

## 运行时不变式

1. daemon 在暴露任何可变状态前必须先持有单实例锁与管理器锁。
2. 正常启动仅使用本地文件；快照恢复是独立的显式或策略触发路径。
3. Worker 在执行前即进入其操作系统进程边界（Windows Job Object / macOS 进程组）。
4. 世代 ID 限定启动、就绪、IPC 与事件的作用域；过期世代一律忽略。
5. 串行 Run context 切换期间，候选 Worker 世代与旧世代绝不重叠。
6. 就绪判定要求通过认证通道检查，且在 60 s 内收到替换 `data-dsh-boot` 的终态 WebView 启动报告。
7. 关闭窗口仅隐藏窗口并保留 WebView；显式退出（`HostService.RequestQuit`）在停止 Worker 进程树前经 `/__dshwork/quit-inspection` 检查活跃任务与定时任务。
8. 窗口几何持久化常规 `X`/`Y`/尺寸及最大化状态（300 ms 防抖）；若 40 px 标题条与任意屏幕工作区重叠不足 100×40 px，则居中打开。
