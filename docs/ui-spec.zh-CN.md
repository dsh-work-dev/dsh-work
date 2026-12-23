[English](ui-spec.md) | 简体中文 | [日本語](ui-spec.ja-JP.md)

# UI 规格

## 窗口界面与多入口架构

每个 DSH Work 窗口界面均加载独立的 Vite HTML 入口，避免轻量原生窗口携带无用的框架、样式表或语言包负载：

| 入口文件 | 原生窗口 | 职责 |
|---|---|---|
| `index.html` | `workspace` | 工作台外壳：自定义 40 px 顶栏、菜单、状态胶囊、启动界面、Overview 2.0、Settings 2.0 面板及嵌入式 DSH iframe。 |
| `permission.html` | `browser-permission` | 独立的高信任审批窗口，用于浏览器访问、站点规则、高风险操作与电脑控制授权。关闭即拒绝请求。 |
| `computer-control.html` | `computer-control` | 无边框置顶状态条，显示正在进行的电脑控制并提供即时 Stop 按钮。 |
| `computer-pointer.html` | `computer-pointer` | 鼠标穿透的 56×56 透明悬浮层，渲染 `branding/agent-pointer.svg`（零 UI 框架开销）。 |
| `pet.html` | `pet` | 无边框透明桌面宠物界面，支持 Canvas/WebM 播放、悬停拖拽手柄与紧凑活动气泡。 |

受信任界面在 DSH 启动中、已停止或故障状态下必须保持可用。DSH 内容运行在沙箱 iframe 中，不注入任何宿主控件。

## 前端架构

前端将框架无关的核心逻辑（约 65%）与薄响应式视图层（约 35%）分离：

- **核心层（零框架依赖）**：
  - `src/core/ipc/` — 对 Wails 生成绑定与 daemon 事件流的强类型封装。
  - `src/core/capabilities.ts` — 运行时能力存储，由 `HostService.GetCapabilities` 初始化并经 `"capabilities"` 实时事件更新。
  - `src/core/i18n/` — 按语言（`en`、`zh-CN`、`ja-JP`）与领域拆分的 JSON 词条目录，具备编译期键名类型检查。
  - `src/core/theme/` — 声明式 `ThemeManifest` 结构、带 WCAG 4.5:1 对比度护栏的运行时 Token 编译器，以及 `dsh-theme.ts` DSH iframe token 映射器。
  - `src/design-system/styles/` — 纯 CSS 级联层（`@layer reset, tokens, base, primitives, layout, features, themes`）。
  - 原样保留的纯 TS 引擎：`whale-sim.ts`（启动界面 Character Tide Canvas）、`pet_player.ts`（宠物 Canvas/WebM）与 `SortableJS`（Overview 布局排序）。
- **视图层**：**SolidJS 2.0** + 无样式无障碍原语（`@ark-ui/solid` 或 `@kobalte/core` v2）用于复杂浮层（`Dialog`、`Select`、`DropdownMenu`、`Tabs`、`Slider`、`Tooltip`）。标准控件（`Button`、`Input`、`Tag`、`ProgressBar`、`SettingRow`、`Notice`、`OperationLog`）直接使用语义化 HTML + CSS token。Solid 2.0 功能模块位于 `src/features/overview/`（`OverviewDashboard.tsx`、`ConversationTiles.tsx`、`UsageTiles.tsx`、`EnvironmentTiles.tsx`）与 `src/features/settings/`（`CapabilityNotice.tsx`、`ThemesPage.tsx`、`PrivacyPage.tsx` 以及 `pages/{NotificationsPage,DiagnosticsPage,AboutPage,RuntimesPage,ProfilesPage,PluginsPage,BrowserPage,ComputerPage,PetsPage,SplashPage,StoragePage}.tsx`）。

## 设计系统与双层主题引擎

### CSS 级联层

所有样式按严格层序加载：

```css
@layer reset, tokens, base, primitives, layout, features, themes;
```

规则：
- 功能与基础组件样式仅消费语义化 CSS token —— 除显式透明窗口表面重置外，禁止硬编码十六进制/RGB 颜色，禁止使用 `!important` 覆盖。
- 布局层负责几何尺寸、节奏、间距与断点；主题绝不改变结构、文案或阅读顺序。
- 图标统一使用单一图标族：`lucide`（支持 Tree-shaking 的 ES 模块，描边粗细与端帽由 token 驱动）。生产控件禁止使用 Emoji 或临时拼凑字符。

### 双层主题架构（17 套内置 + 自定义主题）

1. **第一层 —— 声明式 `ThemeManifest`（JSON）+ 运行时 Token 编译器**：
   - 定义元数据（`id`、`name`、`author`、`modes`：`["system" | "light" | "dark"]`）、精简调色板（`canvas`、`surface`、`text`、`muted`、`accent`、`danger`、`warning`、`success`、`line`）以及几何参数（`radius`、`fontBody`、`fontMono`、`borderStyle`、`density`）。
   - Token 编译器基于 `color-mix()` 与 WCAG AA（≥ 4.5:1）文本对比度校验，派生全部 60+ 语义化 CSS 自定义属性（`--hover`、`--selection`、`--status-*-soft`、`--agent-primary`、`--agent-secondary`、`--popover-*` 等）。
   - 支持未来通过安全 JSON 导入/编辑创建用户自定义主题，无需任意 CSS 注入。
2. **第二层 —— 可选 CSS 装饰层（`@layer themes`）**：
   - 仅用于 token 无法表达的装饰效果（如 `glass` 极光模糊、`classic` 拟物斜角、`brutal` 偏移阴影、`neon` 霓虹辉光）。
   - 绝不覆盖组件布局几何。

### 内置主题（17 套）

`internal/settings/appearance.go` 与前端 `ThemeRegistry` 维护完全一致的有序列表：
- **默认**：`dsh`、`monochrome`
- **产品风格**：`chatgpt`、`claude`、`github`、`lobehub`
- **日常**：`soft`、`swiss`、`paper`、`glass`
- **表现力 / 复古**：`ink`（浅色）、`classic`（浅色）、`terminal`（深色）、`neon`（深色）、`brutal`（浅色）、`bauhaus`（浅色）、`deco`（深色）

选择 `dsh` 时，DSH 保持原生观感（仅接收明暗模式），DSH Work 界面匹配 DSH 色板。选择其他主题时，`dsh-theme.ts` 通过 `@dsh-work/shell` 将解析后的 token 映射至 DSH 的 `--dsw-*` token 与控件样本，且不修改 DSH 持久化的 `ui-theme.preference`。

## 工作台外壳

- 无边框窗口搭配 40 px 自定义顶栏，与左侧导航栏共享表面底色形成连续的 L 型外框（macOS 使用紧凑融合式混合标题栏，左侧红黄绿窗口按钮与右侧设置齿轮按钮垂直居中对齐）。右侧主区域（`DSH`、`Settings`、`Overview`）拥有自身连续的顶边与左边线及统一的内角圆角（`--radius-group` / `--dsw-radius-panel`）。
- 在 Windows/Linux 上，顶栏包含：品牌图标、菜单栏（`File`、`View`、`Settings`、`Help`）、显式 **状态胶囊槽位（Status Pill slot）**（承载浏览器控制活跃指示器与更新圆点 —— 外部功能向 shell store 发布状态，不得直接修改 `.shell-bar` DOM）、拖拽标题区域（`--wails-non-client-region: caption`）以及原生命中测试的最小化/最大化/关闭按钮。在 macOS 上，窗口内菜单栏由原生 macOS 系统菜单栏替代（`internal/desktopapp/menu_darwin.go`：`DSH Work`、`Edit`、`View`、`Window`、`Help`）。
- 即使正在 DSH 中输入，按 `Alt` 或 `F10` 仍可聚焦菜单。当 DSH 打开模态对话框时，顶栏同步应用相同的变暗遮罩。
- Settings 作为浮层面板在 40 px 顶栏下方打开，DSH 保持挂载于底层。点击 `Back to workbench` 或按 `Esc` 关闭。

## 启动界面

- 全窗口可替换启动画面（内置 Character Tide 鲸鱼动画或用户导入的图片/视频），下方为 56 px 状态栏，展示当前步骤标签、4 段进度条（Node、DSH、Profile/插件、启动）以及图标操作（Cancel、Settings、Logs、Quit）。
- 就绪后等待最多 1.2 s 完成收尾动画，随后在 300 ms 内淡出（在 `prefers-reduced-motion` 下瞬时切换）并释放场景。
- 首次运行时，`frontend/src/startup.ts` 在启动画面与进度条下自动准备 Node.js 与固定的 DSH 运行时。当 `worker-url` 就绪且 `SettingsService.GetQuickStartCompleted()` 返回 `false` 时，`frontend/src/shell.ts` 挂载独立的 Solid 2.0 快速配置浮层（`frontend/src/features/quickstart/QuickStartOverlay.tsx`，由 `frontend/src/first-run-setup.ts` 驱动），提供 **Apply & start**、**Skip for now** 与可选附加项（`CEF_INSTALL_MISSING` 时的内置浏览器按需下载、电脑控制中互斥的基础模式（`"official"`，原生内置）与高级模式（`"auv"`，精细管控）、桌面宠物）。持久化 `quickStartCompleted` 后关闭浮层并直接衔接至 DSH 的桌面登录与引导流程（`@dsh-work/account`，`globalThis.dshOnboarding = { setActive, hasApiKey }`），不重复登录、模型或工作区向导。
- 在 macOS 上，于快速开始或 `Settings -> Automation -> Computer` 中启用电脑控制、在启用状态下切换电脑引擎，或点击**查看权限**时，若辅助功能或屏幕录制权限未齐备，都会唤起同一个权限弹框（`frontend/src/features/permissions/MacPermissionDialog.tsx`）：逐项列出实时状态，逐项打开原生引导，关闭时不阻塞所在流程。
- 启动失败或需要下载时，调暗启动画面并唤起恢复面板，提供重试、版本恢复对话框、故障 Profile 第三方插件禁用/移除（优先列出错误输出提及的插件；启用数 ≥ 2 时提供一键禁用全部）以及自动展开的诊断日志（含复制与报告问题）。

## Settings 2.0

### 导航与可扩展性

Settings 采用 **5 个单一概念分组**，配合由声明式设置注册表驱动的顶层 **快速搜索（`⌘K` / `Ctrl+K`）**：

| 分组 | 页面 | 后续扩展归属 |
|---|---|---|
| **Appearance** | Themes（模式选择、带分类筛选与 JSON 导入的可视化主题画廊）、Splash、Pets | 字体、密度、布局偏好 |
| **Automation** | Browser（内置浏览器安装、内置浏览器可用时的链接打开方式切换、浏览器自动化）、Computer | 更多 Agent 工具与集成 |
| **Environment** | Runtimes（DSH 与 Node、启动失败回滚策略）、Profiles（列表 -> 详情、备份、Import from DSH）、Plugins（第三方、Upgrade All、官方加载器树、内置组件） | 代理、环境变量、模型提供商 |
| **Security** | Permissions（浏览器/电脑站点与应用规则、确认类别、授权时长、活动历史）、Privacy（受管 Profile 隐私契约状态） | 沙箱、审计控制 |
| **System** | 偏好与通知（语言、桌面通知）、Storage（App data 与 User data 路径及迁移）、Diagnostics（7 天问题、详细日志、导出诊断包）、About（版本、快速开始、更新通道与安装器） | CLI 工具、维护 |

内容较重的页面（`Browser`、`Computer`、`Plugins`）使用页内子标签（`Setup` / `Components` 等）避免冗长滚动墙。切换分区时保留选中项、滚动位置与返回焦点。

### 页面语法

- 所有页面遵循 `PageTitle` -> `SettingsSection`（标题 + 右侧区块操作 + 单个 `SettingsGroup`）-> `SettingRow`（左侧标题与辅助说明，右侧控件）。单分组页面省略区块标题。
- 布尔控件统一使用 `Switch`（不使用零散原生复选框）。
- 所有模态框共用 `Dialog` / `ConfirmDialog` 原语，保持一致的页眉、页脚、`Esc` 关闭与焦点恢复。
- 操作错误显示在触发该操作的控件旁；失败的操作日志自动展开。临时成功提示 5 s 后自动清除，但不清除活跃错误或进度。
- `features/settings/CapabilityNotice.tsx`（由 `core/capabilities.ts` 驱动）针对不可用能力展示直白的可用性与引导提示，避免在点击时暴露原始平台错误。
- 当内置浏览器报告 `CEF_INSTALL_MISSING` 时，原位引导卡片（`internal/desktopbridge/embedded_browser.js` + `frontend/src/embedded-browser.ts`）与 Settings -> Browser 中的一键安装行（`frontend/src/features/settings/pages/BrowserPage.tsx`）会调用 `EmbeddedBrowserService.GetComponentInstallState` / `InstallComponent`，流式展示 `"embedded-browser-install"` 进度，并在就绪后刷新 `"capabilities"`。
- `features/settings/pages/` 下的 Solid 2.0 设置页面（`NotificationsPage.tsx`、`DiagnosticsPage.tsx`、`AboutPage.tsx`、`RuntimesPage.tsx`、`ProfilesPage.tsx`、`PluginsPage.tsx`、`BrowserPage.tsx`、`ComputerPage.tsx`、`PetsPage.tsx`、`SplashPage.tsx`、`StoragePage.tsx`）与 `ThemesPage.tsx`、`PrivacyPage.tsx` 一同经 `mountSettings2.tsx` 挂载。

## Overview 2.0

在 `features/overview/OverviewDashboard.tsx`（含 `ConversationTiles.tsx`、`UsageTiles.tsx`、`EnvironmentTiles.tsx`）中以 Solid 2.0 实现。可通过 DSH 侧边栏图标（`sidebar.panellist`）或 `View -> Overview` 进入。为只读展示界面（不含输入框）；交互操作仅用于打开已有对话、跳转 Settings 页面或打开 Environment 对话框。

- 页眉：标题、日期/时间、`Edit layout`、周期分段控件（`Today` / `Week` / `Month`）。
- 12 列网格（116 px 行高单位）承载三个分组，支持 SortableJS 拖拽排序并持久化至 `dsh-work-overview-layout`：
  - **Conversations**：`Orbit`（7×4）、`Output`（5×2）、`Recent results`（5×2）、`Timeline`（12×1）。
  - **Usage**：`Cost & balance`（3×2）、`Token usage`（5×2）、`Models & cache`（4×2）。
  - **Environment**：`DSH Work`（4×3 —— 打开 Environment 对话框 / 快速恢复）、`DSH`（4×3 —— Upgrade All / 管理插件）、`This computer`（4×3 —— CPU/内存/磁盘仪表、1 小时迷你趋势图、Agent 进程）、`Health`（12×1 —— 状态标签）。
- 缺失数据显示为 `—`，绝不显示为 `0`。DSH 停止时，过期的缓存读数显示“Last synced at”横幅。卡片内部不滚动。

## 桌面宠物

- 无边框透明窗口（`pet.html`），支持可选 `alwaysOnTop`（默认关闭）。
- `Settings -> Appearance -> Pets` 中的尺寸滑块范围为 **50% 至 300%**，步长 5%（100% 时标准精灵为 96×104 px；最小窗口宽度 240 px；为活动气泡预留 64 px；文字不随精灵缩放）。
- 活动气泡在状态变更时展示 8 s（或悬停时展示）高优先级对话标题与状态；点击即可在工作台中打开该对话。
- 透明边距通过基于 Alpha 通道的包围区域实现鼠标穿透（命中图过期超过 2 s 时回退为普通输入）。
- 支持位于 `$DSH_HOME/pets/<id>` 的 Codex v1/v2 精灵包（`pets/`、`avatars/`）、原生 `dsh-pet.json` 以及社区 `config.jsonc` + VP8/VP9 `webm/` 资源包（无音轨）。

## 文案、本地化与无障碍

- 文案仅描述用户所需的操作、状态、结果或决策；绝不暴露内部枚举名、存储键或 Agent 规则。
- 宿主支持 `en`、`zh-CN` 与 `ja-JP`，所有受信任界面与原生菜单保持 100% 词条键对齐；宿主不翻译 DSH 自身内容。
- 每个界面均覆盖初始、加载中、就绪、忙碌、禁用、等待、已取消、可恢复失败与终态失败状态，并提供具名步骤（不使用无标签加载圈或虚假百分比）。
- 所有控件均支持键盘可达、可见焦点环、正确的 ARIA 角色/状态、持久可见标签（占位符不充当标签）以及完整的 `prefers-reduced-motion` 支持。
