[English](verification.md) | 简体中文 | [日本語](verification.ja-JP.md)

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

### PC 工作流

`pc.yml` 每次都检查公开内容和文档。纯文档改动到此结束。代码改动还会在三个平台上运行 Go 测试，在 Linux 上运行前端测试和类型检查，并轻量编译应用。

拉取请求由 `.github/workflows/pc-scope.sh` 对照基准提交检查全部改动，包括已删除的路径。电脑操作相关改动会加测原生预览，影响 Windows 的浏览器改动会加跑内置 CEF 构建和测试。`platform-ipc.yml` 单独选择 IPC 测试。向 `main` 推送代码或手动执行完整构建时，还会生成 Windows 安装包和 macOS 磁盘镜像。找不到比较基准时执行完整构建。

运行 `gh workflow run pc.yml --ref BRANCH -f profile=quick` 执行常规检查。`profile=changes` 只按最后一次提交的改动选择检查，`profile=full` 执行默认的完整构建。设置 `windows_computer_views=true` 会启用完整构建，并在安装包验收时运行一次 Windows 控件和双引擎测试。

### 电脑视图验收

macOS 和 Windows 的原生预览检查不发送 Agent 输入。跳过必测用例会使任务失败。工作流保留结果七天。

运行 `gh workflow run pc.yml --ref BRANCH -f windows_computer_views=true` 可加测 Windows 后台输入和 Full 安装包。本地验收时，在已解锁的 x64 桌面上用 PowerShell 7 运行 `./scripts/test-windows-computer-views.ps1`。脚本控制的 Agent 通过官方 CUA 和 AUV 分别操作独立测试窗口，无需模型服务。查看 `bin/computer-views/` 下的日志和窗口计数，核对点击、滚动、焦点及停止后有无额外输入。

在一次性 Windows 运行器上，临时普通用户负责启动测试窗口。官方 CUA 必须通过 UI Automation 读到列表。截图错误 `0x80070057` 会单独告警。发布前还需在 Windows 本机运行脚本，确认能截取 900 × 600 的窗口图像。

macOS 真实操作验收需要已解锁的 Apple 芯片 Mac、Google Chrome，以及已获录屏和辅助功能授权的测试宿主。使用独立宿主时运行 `DSH_WORK_CEF_MAC_PUBLICATION=/path/to/publication.json scripts/test-macos-computer-views.sh both`。每个引擎分别通过 Chrome CDP 和 WKWebView 验收。

发布 macOS 版本前，在本机检出候选提交并对 Full 镜像运行 `scripts/test-macos-computer-views.sh --dmg "/path/to/DSH Work.dmg"`。脚本从只读镜像复制应用，弹出卷，再验证副本的签名和 CEF。验收使用包内的 AUV 宿主、动画程序及 IPC 桥，搭配从该提交构建的控制页。可在命令末尾追加 `official` 或 `auv` 单独排查一个引擎。保留记录提交、镜像摘要和四组结果的 `bin/computer-views.log`。

### 限制
- 调试端口仅存在于 `!production` 构建中。
- Windows Toast 横幅位于 WebView 之外；页面侧可通过 `dsh-work/answer-approval` `postMessage` 直接测试。
- 操作系统锁屏时屏幕截图会失败。
- 在 Windows 上针对 AppData 运行 `bin/dsh-work.exe` 时，避免使用低完整性（Low-integrity）检出沙箱。
