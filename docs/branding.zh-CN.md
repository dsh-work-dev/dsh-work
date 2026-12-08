[English](branding.md) | 简体中文 | [日本語](branding.ja-JP.md)

# 名称与品牌使用

在所有语言中，产品名称均为 **DSH Work**（窗口标题、安装包、菜单、通知、文档与元数据）。请保留空格与大小写。

DSH Work 是 DeepSeek Harness（DSH）的桌面宿主。描述两者关系时应表述为兼容性与集成，不得暗示上游赞助或背书。产品名称不是法律实体，在合同或维权主张中不能替代权利人的法律主体身份。

## 产品名称与技术标识符

| 场景 | 精确形式 |
|---|---|
| 产品名称与公开文案 | `DSH Work` |
| 开发构建通知显示名 | `DSH Work Dev` |
| 代码仓库 | `dsh-work-dev/dsh-work` |
| 可执行文件与 CLI | `dsh-work.exe`、`dsh-work-cli.exe`（macOS/Linux 无 `.exe` 后缀） |
| Go 模块与宿主插件作用域 | `github.com/local/dsh-work`、`@dsh-work/*` |
| URL 协议与 Bundle ID | `dsh-work://`、`com.local.dsh-work` |
| 受管 Profile 与存储键 | `dsh-work` |

保持文件名、命令、URL、数据路径、注册表键、包名与 IPC 标识符精确不变，确保调整显示文案不会迁移用户数据或安装目录。

## 视觉资产

品牌标识为鲸尾剪影。请原样使用仓库提供的资产，不得重绘、拉伸、旋转、裁剪、添加外框或叠加特效：

| 用途 | 资产路径 |
|---|---|
| 应用图标 | `frontend/public/branding/dsh-work-appicon.png` |
| 浅色背景应用图标 | `frontend/public/branding/dsh-work-appicon-light.png` |
| 独立标识 | `frontend/public/branding/dsh-work-mark.png`、`frontend/public/branding/dsh-work-mark-black.png` |
| 托盘图标 | `frontend/public/branding/dsh-work-tray.png`、`frontend/public/branding/dsh-work-tray-dark.png`、`frontend/public/branding/dsh-work-tray-template.png` |
| Agent 指针（交互资产，非 Logo） | `frontend/public/branding/agent-pointer.json`、`frontend/public/branding/agent-pointer.svg` |

## 分支、引用与再分发

- 准确的文字引用、评测、教程与兼容性声明可提及 DSH Work，但不得暗示官方背书。
- 经修改或独立维护的分支必须使用不同的产品名称、图标与发布者身份，同时保留必需的版权、许可与署名声明。
- 未经修改的再分发必须标明精确版本号、原始来源（`https://github.com/dsh-work-dev/dsh-work/releases`）以及实际分发方，不得暗示官方身份。

## 代码许可与品牌授权

[LICENSE](../LICENSE) 仅规范版权许可，不授予任何商标许可或背书。品牌使用授权申请请通过[许可咨询渠道](../COMMERCIAL.zh-CN.md#申请例外许可)提交。仅在经权利人核实的情况下使用注册商标符号。误导性品牌使用按 [enforcement.zh-CN.md](enforcement.zh-CN.md) 处理。
