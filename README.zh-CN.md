[English](README.md) | 简体中文 | [日本語](README.ja-JP.md)

# DSH Work

DSH Work 是 [DeepSeek Harness (DSH)](https://github.com/deepseek-ai/deepseek-harness) 的本地优先桌面宿主。它将独立版本化的 DSH 运行时封装为可控、可观测、可恢复的桌面应用，同时将 Agent、对话、插件与 Workspace 的所有权保留在 DSH 侧。

## 核心能力

- **本地优先隐私**：受管的 `dsh-work` Profile 默认关闭产品分析、桌面与反馈遥测、会话日志上报和插件清单上报。功能性网络请求仅流向你启用的模型服务商、联网工具或浏览器集成。
- **进程隔离**：单用户后台守护进程（Daemon）统一持有 DSH Worker、托盘、桌面宠物、系统通知与自动化租约。关闭或崩溃 UI 窗口不会中断后台任务。
- **运行时与配置档案管理**：管理 DSH 与 Node 运行时、Profile、第三方与官方插件、版本快照，以及自动或手动环境恢复。
- **桌面与浏览器自动化**：通过解压扩展控制 Chrome/Edge、使用内置 CEF 浏览器，或运行受控电脑操作（Windows 支持 Cua Driver / AUV，macOS 支持 AUV），全部由独立权限窗口把关。
- **统一工作台**：自定义顶栏、可替换启动画面、支持与 DSH 实时同步的多主题引擎、桌面宠物悬浮层，以及在 DSH 停止时仍可用的概览页。

## 快速开始

按 `toolchain.lock.json` 准备锁定工具链（Go 1.25.14、Wails v3.0.0-beta.16、Node.js >= 24.9.0、npm >= 11）。

```bash
wails3 task frontend:install
wails3 task dev
```

运行本地完整校验套件：

```bash
wails3 task verify
```

构建桌面应用与管理 CLI：

```bash
wails3 task build
wails3 task build:dsh-work
```

## 文档

完整端态规格文档见 [docs/zh-CN/README.md](docs/zh-CN/README.md)：

- [产品规格](docs/zh-CN/product.md) — 定位、术语表、权责边界与平台现状
- [架构规格](docs/zh-CN/architecture.md) — 进程拓扑、IPC、宿主插件、存储与运行不变量
- [UI 规格](docs/zh-CN/ui-spec.md) — 多窗口面架构、设计系统、主题引擎、Settings 2.0、Overview 2.0 与桌面宠物
- [自动化](docs/zh-CN/automation.md) — 浏览器控制、内置浏览器、电脑控制与组件管理
- [版本恢复与发布通道](docs/zh-CN/recovery-and-releases.md) — 版本快照、恢复策略、发布通道与更新源
- [验证与安全标准](docs/zh-CN/verification.md) — 安全边界、本地验证门禁与 CDP 界面检查
- [贡献指南](docs/zh-CN/CONTRIBUTING.md) — 工具链、工作流、CLI 用法与工程规则

## 许可与品牌

除单独声明许可的组件（如 Apache-2.0 的 `browser-extension/`）外，DSH Work 采用 [AGPL-3.0-only](LICENSE) 许可。该许可允许商业使用。书面例外许可说明见 [docs/zh-CN/COMMERCIAL.md](docs/zh-CN/COMMERCIAL.md)。许可、署名与品牌规范见 [docs/zh-CN/licensing.md](docs/zh-CN/licensing.md) 与 [docs/zh-CN/branding.md](docs/zh-CN/branding.md)。
