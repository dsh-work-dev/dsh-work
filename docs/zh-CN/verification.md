[English](../verification.md) | 简体中文 | [日本語](../ja-JP/verification.md)

# 验证与安全标准

## 1. 安全与可靠性契约

### 权限边界
- Go daemon 宿主是所有原生副作用的唯一权威。Worker 消息、WebView 内容、进程输出及持久化文件均视为不可信输入。
- 前端仅调用经代码生成且在白名单中的 `internal/desktopclient` 绑定；DSH Workspace 内容没有任何直接的进程、文件系统或原生权限。
- Worker 与通道消息在修改宿主状态前均按当前活跃世代进行校验。
- 控制 IPC 使用经当前用户认证的操作系统传输通道（Windows 为 `go-winio` 命名管道，macOS 为 Unix 套接字 + Mach 认证）。

### 数据与隐私
- 受管的 `dsh-work` Profile 固定关闭分析、遥测、会话日志贡献与插件清单上报。
- 应用数据、运行时、受管 DSH 主目录、用户注册的 DSH 主目录与 Workspace 保持各自独立的归属域；默认保留用户自有 DSH 数据。
- 日志落盘前完成密钥脱敏；导出时对主目录路径与主机名进行匿名化处理。绝不记录凭证、令牌、Cookie、敏感表单输入或完整页面内容。未经用户显式操作，任何诊断信息均不会离开本机。

### 生命周期可靠性
- 每个生命周期状态机由单一持有者串行化推进；每次尝试均以成功、取消或已分类的 `lifecycle.ErrorCode` 结束。
- 启动、关闭、等待、重试、缓冲区与日志均有界。报告已停止/已退出前必须确认清理完成，否则显式暴露清理失败。
- WebView 刷新或渲染进程崩溃绝不重启 Worker，也不破坏宿主生命周期状态。

---

## 2. 本地验证门禁

合并前运行统一验证套件：

```bash
wails3 task verify
```

`verify` 检查项包括：
- 锁定工具链（`scripts/verify-toolchain.ps1` / `scripts/verify-node.mjs`）与版本同步（`scripts/sync-version.mjs --check`）。
- Go 格式化（`scripts/format-go.mjs`）与 Go 单元/契约/E2E 测试（`task test`）。
- 文档与公开内容检查（`scripts/check-public-content.mjs`、`scripts/check-docs.mjs`、`red check --json`）。
- 前端类型检查（`npm run typecheck`）、Lint/Stylelint、主题/i18n 契约测试、单元/组件测试（`npm test`）以及生产多入口构建（`npm run build`）。
- 桌面端与 CLI 二进制构建（`task build`、`task build:dsh-work`）。

---

## 3. 通过 CDP 验证运行中的应用

通过开发构建的 WebView DevTools 端口（`DSH_WORK_WEBVIEW_DEBUG_PORT`）与 `scripts/dev-cdp.mjs` 验证 UI 行为。绝不接管用户的鼠标、键盘或屏幕 —— 屏幕驱动工具会争夺焦点，且无法读取 Windows WebView2 合成托管内容。

### 验证通道

| 界面 | 通道 | 用途 |
|---|---|---|
| 工作台外壳与 DSH frame | `DSH_WORK_WEBVIEW_DEBUG_PORT` 上的 CDP（例如 `9333`） | `eval`、合成 `click`/`type`、`shot` 截图、控制台错误检查 |
| Daemon WebView（权限窗口） | `port + 1` 上的 CDP（例如 `9334`，设置 `DSH_WORK_CDP_PORT=9334`） | 检查可见权限弹窗（未经授权不得自动批准） |
| Daemon 与运行时 | `bin/dsh-work-cli` | 状态查询、运行时安装、Run context 切换 |
| Windows 通知 | WinRT `ToastNotificationManager.History.GetHistory('dsh-work-dev')` | 验证已投递的通知负载 |

### 验证流程
1. 在普通终端中启动 `wails3 task dev`（切勿在 MSIX 打包上下文中运行，例如 Codex 桌面应用，此类环境会虚拟化 `HKCU\Software\Classes` 与 AppData）：
   ```powershell
   $env:DSH_WORK_WEBVIEW_DEBUG_PORT = '9333'; wails3 task dev
   ```
2. 按源定位上下文：外壳（`wails.localhost:9245`）与 DSH frame（`wails.localhost:48217`，位于窗口顶部下方 40 px 处）。
3. 通过 ARIA 角色、`aria-label` 或文本定位控件，避免使用固定坐标。
4. 验证主题时，遍历 `SettingsService.SetAppearance` 覆盖各主题与明暗模式，校验合成文本对比度（≥ 4.5:1）并截屏留证。
5. 检查结束后恢复所有改动状态（外观、桌面宠物可见性、Run context、草稿等）。

### 浏览器操作指示器检查
通过真实 MCP 工具（而非裸 CDP 鼠标事件）驱动隔离的浏览器配置文件，确认：未触及文档不显示指针；首个目标在 `(24, 24)` 处显现并沿曲线移动；切换标签页时保留各文档指针位置；页面导航仅重置当前文档；远距离点击在 `mousedown` 前到达并在目标变化或导航时取消；`prefers-reduced-motion` 下瞬时定位；释放控制后恢复站点 Favicon。

### 限制
- 调试端口仅存在于 `!production` 构建中。
- Windows Toast 横幅位于 WebView 之外；页面侧可通过 `dsh-work/answer-approval` `postMessage` 直接测试。
- 操作系统锁屏时屏幕截图会失败。
- 在 Windows 上针对 AppData 运行 `bin/dsh-work.exe` 时，避免使用低完整性（Low-integrity）检出沙箱。
