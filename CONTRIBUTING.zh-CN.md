[English](CONTRIBUTING.zh-CN.md) | 简体中文 | [日本語](CONTRIBUTING.ja-JP.md)

# 参与贡献 DSH Work

## 贡献者许可

DSH Work 采用 `AGPL-3.0-only` 许可，并保留酌情授予书面例外许可的权利。提交受版权保护的代码前，请通过 [许可咨询](https://github.com/dsh-work-dev/dsh-work/issues) 联系维护者，签署同时涵盖 AGPL 分发与商业再许可权的贡献者协议。

仅提交 PR 或 sign-off 不构成商业再许可授权。在签署并留存协议前，维护者不会合并外部受版权保护的贡献。协议私密保存，不放在公开 PR 中。详见 [docs/licensing.zh-CN.md](docs/licensing.zh-CN.md)。

## 工具链

使用 `toolchain.lock.json` 锁定的版本：

- Go `1.25.14`
- Wails CLI 与 Go 模块 `v3.0.0-beta.16`
- Node.js `^24.22.3 || >=26.13.1`
- npm `>= 11`（前端依赖由 `frontend/package-lock.json` 锁定）

使用本机已解析的 Go、Node、npm 与 Wails 环境。禁止为绕过沙箱错误而迁移 `GOPROXY`、`GOCACHE`、`GOMODCACHE`、npm 缓存或 pnpm 存储路径。

安装锁定前端依赖：

```bash
wails3 task frontend:install
```

安装真实 DSH 冒烟测试所需的本地锁定 fixture（显式开发操作，正常应用启动永不执行）：

```bash
wails3 task setup:dsh
```

## 开发工作流

启动 Wails 开发循环：

```bash
wails3 task dev
```

在不接管鼠标和键盘的前提下检查运行中的界面，遵循 [docs/verification.zh-CN.md](docs/verification.zh-CN.md)。

提交评审前运行完整本地校验：

```bash
wails3 task verify
```

单项校验命令：

```bash
wails3 task format:check
wails3 task test
wails3 task frontend:test
wails3 task frontend:typecheck
wails3 task frontend:build
wails3 task docs:check
```

构建与运行二进制：

```bash
wails3 task build
wails3 task build:dsh-work
wails3 task run
```

平台专项检查与打包：

- Windows 真实 DSH 冒烟测试：`wails3 task test:windows-real-dsh`
- Windows 桌面生命周期集成验证：`wails3 task test:desktop`
- Windows 单用户 NSIS 安装包（需 `PATH` 或默认位置安装 NSIS `3.12.0`）：`wails3 task package:windows`
- macOS Apple Silicon 应用与 DMG（需设置 `DSH_WORK_MAC_CEF_SDK`）：`wails3 task package:darwin`

## 管理 CLI

`bin/dsh-work-cli` 优先连接运行中的单用户守护进程执行在线操作；守护进程不可达时，管理命令在既有管理锁下执行离线访问（不绕过活跃锁）。`status` 与 `restart` 要求守护进程正在运行；`stop --wait` 在已停止状态下幂等。CLI 不会自动拉起守护进程。

```bash
bin/dsh-work-cli status
bin/dsh-work-cli runtime list
bin/dsh-work-cli profile list
bin/dsh-work-cli use --runtime "<runtime-id>" --data-directory dsh-work --profile dsh-work
bin/dsh-work-cli plugin list --data-directory dsh-work --profile dsh-work
```

## 发布分支

- `main`：DSH 候选版与正式版。
- `dsh-preview`：DSH Alpha 版。日常变更合入 `main` 并合并至 `dsh-preview`。切换运行时前在对应分支锁定并验证精确 DSH 版本。

## 工程规则

- 每次交付一个端到端切片。
- 将 OS、Wails 与 DSH 细节封装在窄适配器后；策略与生命周期状态留在领域模块。
- 通用基础设施优先采用成熟维护的社区依赖；确需自研时在对应文档记录理由。
- 返回强类型结果与稳定 `lifecycle.ErrorCode`，禁止解析展示文案作为控制协议。
- 每个进程、goroutine、定时器、订阅与缓冲区必须有单一所有者与有界生命周期；透传取消并验证所有终止路径的清理。
- 默认保留用户自有的 DSH 数据；持久化或协议格式变更须同步记录兼容性契约。
- 禁止向 WebView 暴露任意原生方法，禁止在日志中记录凭据、令牌、Cookie、敏感表单值或完整页面内容。
- 平台差异留在平台适配器内，如实报告未支持的生产行为。
- 所有界面变更遵循 [docs/ui-spec.zh-CN.md](docs/ui-spec.zh-CN.md)。

## RED 知识工作流

`red.toml` 定义了仓库的 Research、Evolve 与 Document 位置：

- `.research/records/` — 未定论的调查与证据（本地保留，不入 Git）。
- `.evolve/` — 进行中或待验收的变更（本地保留，不入 Git）。
- Document 路径（`README*.md`、`CONTRIBUTING.md`、`COMMERCIAL.md`、`AGENTS.md`、`docs/**`）— 已验收的端态规格。

变更验收后更新 Document，保持正式文档 `en`、`zh-CN`、`ja-JP` 三语同步，并运行校验：

```bash
red check --json
wails3 task docs:check
```

## 评审核对清单

提交评审前确认：

- 可观测行为与三语端态文档一致。
- 关键边界或依赖决策已写入对应文档章节。
- 取消、失败与清理路径已由契约或 E2E 测试覆盖。
- 日志、诊断与测试夹具不含敏感信息或个人数据。
- `wails3 task verify` 全部通过。
