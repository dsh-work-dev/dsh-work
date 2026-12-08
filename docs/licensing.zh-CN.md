[English](licensing.md) | 简体中文 | [日本語](licensing.ja-JP.md)

# 许可说明

DSH Work 采用 `AGPL-3.0-only` 许可（[LICENSE](../LICENSE)，未修改的 AGPLv3 正文，仅限第 3 版）。需要许可例外的使用场景须获得相关版权方的明示[书面许可](../COMMERCIAL.zh-CN.md)。

## 适用范围与独立许可组件

除非文件或组件另有明示许可，`AGPL-3.0-only` 覆盖本项目拥有的源码、文档与资产：
- `browser-extension/` 保留其 `Apache-2.0` 许可（`browser-extension/LICENSE`、`browser-extension/NOTICE`、`browser-extension/PROVENANCE.txt`）。
- 第三方依赖、外部 DSH 运行时与用户插件继续受各自许可约束。
- 代码许可不授予商标权利；详见 [branding.zh-CN.md](branding.zh-CN.md)。

## 分发与网络使用

`AGPL-3.0-only` 允许商业使用。分发受覆盖的二进制文件或修改后的源码时，必须保留版权与许可声明、许可正文并提供 Corresponding Source 访问。根据 AGPL 第 13 条，支持远程网络交互的修改版本必须向远程用户提供 Corresponding Source。使用 AI 工具转换受覆盖代码不产生许可例外。

## 贡献与商业再许可

合并外部具有可版权性的贡献前，维护者必须留存已签署的贡献者协议，同时覆盖 `AGPL-3.0-only` 与商业再许可（并在需要时确认贡献者授权及雇主同意）。除非协议另有约定，贡献者保留其版权。仅提交 PR 或 sign-off 不授予商业再许可权。

签发书面例外许可前，必须核实每一项纳入贡献的权属并列明第三方排除项。Git 作者元数据仅反映来源记录，不构成权属证明。

## 发布合规检查清单

- 随每个分发的二进制文件/安装包一并附带 `LICENSE` 与 `COMMERCIAL.md`（Windows NSIS 安装包已包含；同样适用于 macOS DMG 及其他发行包）。
- 提供 AGPL 要求的精确 Corresponding Source 及构建/安装说明（仅提供仓库 URL 不足以证明完整性）。
- 保留打包依赖的第三方许可正文与声明，并明确标示独立许可路径。
- 归档每次发布的精确源码修订版本、源码归档包、构建输入、声明文件与例外许可记录。

## 选型理由

`AGPL-3.0-only` 搭配可酌情授予的书面例外，既支持开放协作，又要求衍生作品及经修改的网络服务对等开放源码。未采用 `Apache-2.0` 是因其允许闭源衍生；未采用非商业许可是为保持允许商业使用的开源许可属性。若后续无法确保贡献权属或采用需求变化，可再行评估。
