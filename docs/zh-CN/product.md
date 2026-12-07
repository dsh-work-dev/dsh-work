[English](../product.md) | 简体中文 | [日本語](../ja-JP/product.md)

# 产品规格

## 定位与目标

DSH Work 是 DeepSeek Harness（DSH）的桌面宿主。它将带版本号的外部 DSH 运行时封装为可启动、可观测、可恢复的桌面应用，本身不充当第二个 Agent 运行时。

在所有语言中，产品名称均为 **DSH Work**（窗口标题、安装包、托盘、菜单、通知及元数据）。开发构建的通知标识为 **DSH Work Dev**。技术标识符保持 `dsh-work` 拼写（`dsh-work`、`dsh-work-cli`、`dsh-work://`、`@dsh-work/*`、数据路径及注册表键）。详见 [branding.md](branding.md)。

## 职责边界

### DSH Work 负责
- 应用窗口、托盘生命周期与显式退出（`File -> Quit` 或托盘 Quit）。
- 受信任的设置、存储位置及原生桌面集成。
- 浏览器绑定、内置 CEF 浏览器、电脑控制租约、操作策略及独立权限窗口。
- 已安装的 DSH 与 Node 运行时目录、Run context、版本快照与恢复事务。
- Worker 进程监管、就绪校验、重启与清理。
- UI、CLI、daemon 与 DSH Worker 之间的本地认证 IPC。
- 桌面通知偏好、路由与原生投递。
- 桌面宠物目录、偏好设置、活动投影与原生悬浮层。
- 所有 DSH Work 界面的外观（主题与明暗模式），以及嵌入 DSH UI 的实时样式同步。

### DSH 负责
- Agent、提示词、模型、对话与会话历史。
- Profile 与 Profile 插件关联（仅通过 DSH 插件管理器或启动失败恢复流程修改）。
- Workspace 身份、目录与会话。
- DSH 的 Web UI 与页面内上下文提示。

### 归属规则
1. DSH 是对话与会话状态的唯一事实来源。
2. DSH Work 是桌面通知偏好、桌面宠物状态与工作台外观的唯一事实来源；它从不修改 DSH 持久化的 `ui-theme.preference`。
3. DSH Work 的通知偏好可抑制系统级通知，但从不移除或篡改 DSH 页面内提示。
4. 运行期间仅允许修改当前健康 Profile 的插件关联；非当前 Profile 为只读。唯一例外是启动失败恢复，在无 Worker 运行时可禁用或移除故障 Profile 的第三方插件。
5. Run context 切换以单一串行单元同时变更运行时、Node 选择、DSH 数据目录与 Profile，仅在新 Worker 通过就绪检查后提交。

## 隐私契约

受管的 `dsh-work` Profile 在 `cordis.patch.yml` 中固定关闭以下各项：
- 产品分析（`product-analytics`），
- 桌面遥测（`desktop-product-telemetry`），
- 反馈 OTel 会话导出，
- 官方 API 会话日志贡献，
- 插件清单上报。

即使上游默认值发生变化，Profile 初始化仍会强制应用这些默认值，同时保留无关的补丁项。日志与诊断信息仅保存在本地，除非用户显式复制或导出。功能性网络流量仅流向用户启用的模型提供商、Web 工具或浏览器集成。用户自行注册的 DSH 数据目录保留其原有配置。

## 领域术语表

| 术语 | 含义 |
|---|---|
| Daemon | 每用户后台进程，持有宿主状态、Worker 生命周期、托盘、桌面宠物、通知与自动化租约。 |
| 桌面 UI 客户端 | 持有工作台窗口（外壳、启动界面、Overview、Settings）并投影 daemon 状态的进程。 |
| 外壳（Shell） | 工作台窗口中的受信任顶层文档（顶栏、菜单、窗口控件、启动界面、Overview、Settings）。 |
| DSH frame | 外壳内的沙箱 iframe，位于 `http://wails.localhost:48217` 源，以 Worker 角色运行 DSH。 |
| Run context | 由选定的 DSH 运行时、Node 选择、DSH 数据目录与 Profile 组成的四元组，定义一个 Worker 世代。 |
| Workspace context | 在某 Worker 世代中于 DSH 内部选定的 DSH Workspace；绝不从宿主工作目录推断。 |
| 受管 DSH 数据目录 | 由 DSH Work 持有的 DSH 主目录（默认 `~/.dsh-work`），目录布局与官方 `$DSH_HOME` 一致。 |
| 应用数据（App data） | 可重建的 DSH Work 存储：运行时、宿主插件、`settings.json`、`state.json`、启动画面媒体与更新文件。 |
| 宿主插件 | 内置的 DSH Work 插件（`@dsh-work/shell`、`@dsh-work/account`、`@dsh-work/pet`、`@dsh-work/overview`、`@dsh-work/automation`），每次启动通过 `--patch` 挂载于用户 Profile 之外。 |
| 版本记录（快照） | 记录精确的 DSH 版本、插件版本/来源、锁文件及校验摘要，用于重建可用环境。 |
| Profile 记录 | 位于 `<profile>/.dsh-work/` 的单 Profile 宿主元数据（`recovery.json`、`provenance.json`、备份），克隆/备份/导出时跳过。 |

## 核心能力

- **启动与启动画面**：在四段式启动进度条（Node、DSH、Profile/插件、启动）上方展示可替换的启动画面（默认 Character Tide Canvas 动画，或导入的图片/视频）。在未配置的首次运行时，提供一键配置流程，包含主操作 **Auto setup & start**、次操作 **Configure manually** 与 **Use existing DSH environment**，以及可选附加项（内置浏览器按需下载、电脑控制中互斥的标准官方内置 `"official"` 与精细控制 `"auv"` 模式、桌面宠物）；DSH 就绪后直接衔接至 DSH 的桌面登录与引导流程，不重复登录、模型或工作区向导。启动失败时打开恢复面板，提供重试、快照恢复、第三方插件禁用/移除（优先列出错误输出中提及的插件）及有界诊断日志。
- **运行时、Profile 与插件管理**：安装、切换与移除 DSH 和 Node 运行时；克隆、导出、导入、重命名、备份 Profile，以及从现有 DSH 目录迁移（`Import from DSH`）；安装、升级（单独升级或原子化 Upgrade All）、启用/禁用与移除第三方及官方加载器条目。
- **版本恢复**：在健康启动时自动记录最近一次成功快照，并支持手动快照。恢复时通过包管理器重新安装精确版本的 DSH 与插件，就绪校验通过后再提交。
- **Overview**：由宿主渲染的仪表盘（对话轨道、产出、近期结果、时间线、费用/余额、Token 用量、模型/缓存、DSH Work、DSH、本机、健康状态），支持拖拽排序；在 DSH 停止或故障时仍可使用。
- **账号登录与深链**：通过 daemon 持有的环回回调监听在系统浏览器中打开 DeepSeek OAuth，并处理 `dsh://open` 与 `dsh-work://open` 以聚焦工作台。
- **窗口生命周期与托盘**：关闭工作台会隐藏窗口并保留 WebView，后台任务继续在 daemon 中运行；首次关闭时给出一次说明。显式 Quit 在停止 Worker 进程树前会检查活跃任务与已激活的定时任务。
- **通知**：为任务完成、需要交互（提问、含 Allow Once / Reject 的审批、计划审查）、错误及可选生命周期事件投递系统原生通知。当用户正在查看该对话时自动抑制。
- **自动化**：通过未打包扩展控制外部 Chrome/Edge、内置 CEF 浏览器（Full 版预打包，Base 版可通过原位引导卡片或 Settings -> Browser 按需安装）以及受限电脑控制（macOS/Windows 上互斥的标准官方内置 `"official"` 经 `@deepseek-ai/dsh-cua-bundle` 与精细控制 `"auv"` 模式，外加 Windows Cua Driver），全部由独立宿主权限窗口把关。
- **桌面宠物**：透明无边框悬浮窗，支持 50%–300% 缩放、置顶切换、对话活动气泡与直达对话跳转。
- **诊断与更新**：本地有界 JSONL 日志、7 天问题汇总及一键定位、脱敏 Markdown 问题报告、诊断 ZIP 导出，以及跨 `stable`、`beta`、`nightly` 通道的应用内更新检查与安装。

## 平台支持与限制

- **Windows（`amd64`）**：参考平台。完整支持 daemon 命名管道 IPC、Job Object Worker 监管、NSIS 每用户安装/卸载程序、Chrome/Edge 原生宿主、Cua Driver + AUV 电脑控制、自更新及原生宠物/Toast 通知集成。
- **macOS（Apple Silicon）**：支持本地 Unix 套接字/Mach daemon IPC、签名 `.app`/`.dmg` 打包（`package:darwin`）、带独立钥匙串项的内置 CEF 浏览器以及 AUV 电脑控制。Windows 专属能力（NSIS 安装包、Chrome/Edge 注册表原生宿主、Cua Driver）仅限 Windows。
- **Linux**：共享契约可编译；生产级进程监管、原生打包与自动化对等能力尚未实现。
- **外部浏览器分发**：采用开发者模式加载未打包扩展；不支持签名 CRX/商店包及 MSIX 上下文中的原生宿主注册。
- **版本恢复限制**：适用于 Node 版本匹配的 pnpm 仓库依赖；本地/Git 来源及无锁文件的 npm Profile 不支持自动重建。
- **远程访问**：不支持。本地 IPC 端点仅限当前用户访问。
