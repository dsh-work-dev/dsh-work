[English](../README.md) | 简体中文 | [日本語](../ja-JP/README.md)

# DSH Work 文档

本目录存放 DSH Work 已验收的端态（End-State）规格文档。每份文档只描述系统当前的行为与代码必须遵守的契约。

## 规格文档

| 文档 | 范围 |
|---|---|
| [product.md](product.md) | 产品定位、领域术语、权责边界、隐私契约、能力清单与平台现状 |
| [architecture.md](architecture.md) | 进程拓扑、模块清单、IPC、宿主插件、存储布局、安装包、日志与运行不变量 |
| [ui-spec.md](ui-spec.md) | 多窗口面 UI 架构、Solid 2.0 + 无框架核心、设计系统、双层主题引擎、Shell、Startup、Settings 2.0、Overview 2.0 与桌面宠物 |
| [automation.md](automation.md) | Chrome/Edge 浏览器控制、内置 CEF 浏览器、Windows/macOS 电脑控制与组件管理 |
| [recovery-and-releases.md](recovery-and-releases.md) | 版本快照、恢复事务、失败策略、发布通道、更新信任与 Feed 晋升 |
| [verification.md](verification.md) | 安全标准、本地验证门禁、CDP 界面检查与测试边界 |
| [branding.md](branding.md) | 产品名（`DSH Work`）与技术标识（`dsh-work`）、视觉资产、分支与商标边界 |
| [licensing.md](licensing.md) | `AGPL-3.0-only` 范围、独立许可组件、贡献者协议与发布核对清单 |
| [enforcement.md](enforcement.md) | 权属记录、证据保全、违规核对、合规通知与升级流程 |

## 根目录文档

- [README.zh-CN.md](../../README.zh-CN.md) — 项目概览与快速开始
- [CONTRIBUTING.md](CONTRIBUTING.md) — 工具链、构建/测试工作流、CLI 用法与工程规则
- [COMMERCIAL.md](COMMERCIAL.md) — 许可例外与权利保留声明
- [AGENTS.md](../../AGENTS.md) — 自动化编码 Agent 仓库规则（英文规范源）

## 维护技术决策

技术决策直接写在所管辖的规格章节内，写明当前选择、原因、被否决方案及复审条件。决策变更时原地重写该节，历史由 Git 保留。
