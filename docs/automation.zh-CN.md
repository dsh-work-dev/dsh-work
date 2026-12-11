[English](automation.md) | 简体中文 | [日本語](automation.ja-JP.md)

# 自动化：浏览器、电脑控制与组件

所有自动化能力均由 Go daemon 中的 `internal/automation.Service` 持有并把关。来自 DSH Agent 的工具参数绝不能自行选择会话、生命周期、路由、浏览器绑定，或绕过宿主许可。

## 1. 外部浏览器控制（Windows Chrome / Edge）

### 安装与绑定
1. 确保已激活包含 Node 的可用 Run context（`Settings -> Environment -> Runtimes`）。
2. 在 `Settings -> Automation -> Browser` 中启用 **Browser control** 与 **Use default browser**，然后在 Components 下显式安装 **Playwright MCP** 与 **DSH Work extension**。
3. 点击 **Open extension folder**，在目标浏览器配置文件中打开 `chrome://extensions` 或 `edge://extensions`，开启开发者模式并从该目录执行 **Load unpacked**（保留该目录在原位以供后续更新）。
4. 在扩展弹窗中点击 **Connect to DSH Work**，在 Settings 中核对短验证码一致后确认绑定。
5. 选择已绑定的浏览器配置文件。离线选择绝不会回退到其他配置文件。可按需设置 **Profile folder** 启动提示，以便后续重新打开该配置文件。

### 权限与资源隔离
- 每个顶层对话独占一个 MCP 资源、一个环回 CDP 端点（随机路径、单客户端、Origin 校验）以及一个浏览器标签组。子 Agent 共享其父对话的资源。
- 访问授权、新站点访问及高风险操作确认均在独立的原生 `browser-permission` 窗口（`permission.html`）中展示。默认焦点位于 **Deny**；关闭窗口即拒绝请求。
- 站点规则（`allow` / `block`）、操作确认类别（payment、send、publish、delete、install、settings、submit、upload、unknown）与授权时长（`conversation` / `turn`）在 `Settings -> Security -> Permissions` 中配置。密码与 OTP 输入保持人工完成。
- 点击 **Stop** 会释放该对话的自动化控制并取消标签分组，同时保留已打开的标签页。关闭浏览器控制会停止所有活跃对话的自动化。

### 操作指示器
- 扩展在隔离的 CDP 世界中通过封闭 Shadow Root 渲染鲸尾指针（`branding/agent-pointer.svg` + `.json`，45×43.2 CSS px，热点 `7.2, 7.2`）。
- 未触及的页面不显示指针。显式 `browser_click` 会等待 150–350 ms（含 IPC 硬超时 400 ms）让指针到达目标后再触发 `mousePressed`；目标变更、滚动或导航会取消本次点击。`prefers-reduced-motion` 下直接定位。
- 活跃标签页的 Favicon 会显示动态活动徽标（等待权限审批时为静态），在切换标签或释放控制时恢复原状。

### 不丢失绑定的更新与修复
- 执行维护前需停止活跃的浏览器任务并处理完待审批请求。
- 组件异常时使用 **Repair**；修复失败时保留上一组校验通过的组件可用，并单独报告 `repairFailure`。
- 更新 DSH Work 后，先准备扩展目录，在浏览器扩展卡片上点击 **Reload**（环形箭头），再于弹窗中点击 **Reconnect**。握手会校验已加载的源码修订版本（如 `0.2.0 · r14`），而不仅检查磁盘文件。

## 2. 内置 CEF 浏览器

`internal/embeddedbrowser` 提供集成于工作台与自动化网关的应用托管 Chromium Embedded Framework（CEF）浏览器界面：
- 在 **macOS** 上，已签名的 `DSH Work.app` 内置 `DSH Work` broker（`dev.dsh.embeddedbrowser.broker`）及按角色命名的辅助进程（`Alerts`、`GPU`、`Plugin`、`Renderer`），底层由 `org.cef.framework` 驱动。
- 每个 macOS 内置 CEF Profile 使用独立钥匙串项（`DSH Work Browser Safe Storage`，账号 `DSH Work Browser`），并在 `dsh-cef-engine.json` 中记录 CEF 版本。
- 下载管理（`internal/embeddedbrowser/downloads`）与 macOS 宿主监管（`internal/embeddedbrowser/macowner`）均处于宿主生命周期控制之下。

## 3. 电脑控制

引擎安装与选择相互分离：启用电脑控制或选择引擎仅检查已安装组件；下载需在 `Settings -> Automation -> Computer` 中显式触发。引擎之间不进行自动回退。

### 引擎与映射工具

| 引擎 | 平台 | 能力 |
|---|---|---|
| **Cua Driver**（`0.28.1`，经 `@modelcontextprotocol/client@2.2.0`） | Windows | `computer_windows`、`computer_observe`（截图 + 带索引的 UIA 控件）、`computer_click`、`computer_type`（经原生 UIA `IsPassword` + `RuntimeId` 双重校验后仅追加输入）、`computer_key`（拦截剪贴板/系统快捷键）、`computer_scroll`、`computer_release`。 |
| **AUV**（`@auv-js/sdk@0.0.43` + CLI `0.0.43`） | Windows、macOS（Apple Silicon） | `computer_windows`、`computer_observe`（截图）、`computer_click`（窗口局部坐标）、`computer_scroll`、`computer_release`。私有启动令牌命名管道 / LaunchAgent；`BACKGROUND_ONLY` 投递。 |

通用执行规则：
- 输入采用后台投递（`delivery_mode: "background"`），不抢占前台焦点；不支持的路径直接返回错误。
- 原生浏览器窗口的内容读取与输入一律拒绝（网页必须使用浏览器工具）。
- 每次操作都会消耗对应观测；截图通过 DSH 的 `createMcpToolDefinition` 附件服务保存，并附带 `computer_observation` JSON 记录。
- **macOS 权限**：需要屏幕与系统音频录制权限（截图）及辅助功能权限（点击）。签名包以守护模式通过主 `dsh-work` 可执行文件拉起 AUV LaunchAgent，使 macOS 将权限归属至 **DSH Work**；基础模式则归属至 DSH helper 应用。

### macOS 权限引导
- 快速开始与 `Settings -> Automation -> Computer` 针对当前所选引擎打开同一个权限弹框：逐项列出辅助功能与屏幕录制的实时状态，逐项打开对应的系统设置隐私页，并以 1 秒间隔轮询直至两项均已授权；关闭弹框即收起原生引导。
- **基础模式（`"official"`）**：macOS 将两项权限归属至 DSH helper 应用（`DSH Computer Use.app`）。DSH Work 通过短连接 stdio 代理探测 `permissionStatus`（探测后立即关闭连接，避免在开启屏幕录制开关时 helper 仍在运行而触发 macOS「退出并重新打开」提示），并由自身原生悬浮面板承接 `DSH Computer Use.app` 的拖拽引导，在工作台重新获得焦点时自动刷新授权状态。
- **高级模式（`"auv"`）**：macOS 将两项权限归属至 **DSH Work**。`internal/macpermissions` 在本进程内探测 `AXIsProcessTrusted` 与 `CGPreflightScreenCaptureAccess`，并展示自有原生面板：跟随系统设置窗口、在应用卡片被拖入权限列表时自动避让、支持右键或回车在 Finder 中定位应用，并在授权生效后自动收起。
- 当无法运行引导时（平台不支持、缺少 helper、应用非 .app 包、系统设置无法打开），服务返回不可用代码，由工作台映射为自身文案；此时弹框不再提供引导操作。

### 应用标识、权限与桌面租约
- 首次观测某应用时通过独立权限窗口请求授权。Windows 打包应用按 Package Family Name 识别；其他二进制文件按小写可执行文件名 + 经校验的 Authenticode 签名者（或完整小写路径）识别。
- DSH Work 及其子进程、密码管理器、安全/凭证界面以及提权进程在观测前即被拦截。代码编辑器与终端默认仅允许点击；高风险操作需要 DSH 审批及绑定参数的一次性宿主许可。
- **单一桌面持有者**：Windows `Local` 命名互斥锁防止多个 DSH Work 实例并发控制电脑。引擎进程运行在受监管的 Job Object / 进程组中。清理失败时，Stop 状态条保持错误态可见并阻止后续分发，直至问题解决。
- **Stop 状态条与指针**：`computer-control.html` 与 `computer-pointer.html` 属于宿主悬浮层，已从目标发现中排除。点击 **Stop** 会撤销当前用户消息轮次的分发权限并终止宿主名下的引擎任务。

## 4. 组件管理与版本锁定

- 组件版本与当前运行的 DSH Work 发布版本绑定；检查发布元数据（缓存 1 小时，支持手动 **Check for updates**）从不下载文件。较新的上游版本仅显示为待适配。
- 组件目录先暂存并校验，再原子替换 `current.json`。旧版 Cua 目录（`.driver-previous-*`）与扩展目录会保留备份，以便发布失败时回滚。
- 当存在活跃浏览器资源、待处理权限请求、执行许可或电脑控制桌面租约时，拒绝执行维护操作。
