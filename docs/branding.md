English | [简体中文](branding.zh-CN.md) | [日本語](branding.ja-JP.md)

# Name and Brand Use

**DSH Work** is the product name in every language (window titles, installers, menus, notifications, docs, and metadata). Keep the space and capitalization.

DSH Work is a desktop host for DeepSeek Harness (DSH). Describe that relationship as compatibility and integration, never as upstream sponsorship or endorsement. The product name is not a legal entity and does not replace the rights holder's legal identity in contracts or claims.

## Product name vs technical identifiers

| Context | Exact form |
|---|---|
| Product name and public prose | `DSH Work` |
| Development notification display name | `DSH Work Dev` |
| Repository | `dsh-work-dev/dsh-work` |
| Executables and CLI | `dsh-work.exe`, `dsh-work-cli.exe` (no `.exe` on macOS/Linux) |
| Go module and host plugin scope | `github.com/local/dsh-work`, `@dsh-work/*` |
| URL scheme and bundle ID | `dsh-work://`, `com.local.dsh-work` |
| Managed profile and storage keys | `dsh-work` |

Keep filenames, commands, URLs, data paths, registry keys, package names, and IPC identifiers exact so renaming display text never moves user data or installations.

## Visual assets

The brand mark is the whale-tail silhouette. Use the supplied assets as-is; do not redraw, stretch, rotate, crop, add enclosing shapes, or apply effects:

| Use | Asset path |
|---|---|
| Application icon | `frontend/public/branding/dsh-work-appicon.png` |
| Light-background application icon | `frontend/public/branding/dsh-work-appicon-light.png` |
| Standalone marks | `frontend/public/branding/dsh-work-mark.png`, `frontend/public/branding/dsh-work-mark-black.png` |
| Tray icons | `frontend/public/branding/dsh-work-tray.png`, `frontend/public/branding/dsh-work-tray-dark.png`, `frontend/public/branding/dsh-work-tray-template.png` |
| Agent pointer (interaction asset, not logo) | `frontend/public/branding/agent-pointer.json`, `frontend/public/branding/agent-pointer.svg` |

## Forks, references, and redistribution

- Accurate text references, reviews, tutorials, and compatibility statements may name DSH Work without implying endorsement.
- Modified or independently maintained forks must use distinct product names, icons, and publisher identity while preserving required copyright, license, and attribution notices.
- Unmodified redistributions must identify the exact version, original source (`https://github.com/dsh-work-dev/dsh-work/releases`), and the actual distributor without implying official status.

## Code license vs brand permission

[LICENSE](../LICENSE) governs copyright permissions only; it grants no trademark license or endorsement. Brand permission requests go through the [licensing inquiry channel](../COMMERCIAL.md#requesting-an-exception). Use registration symbols only when verified by the rights holder. Handle misleading brand use per [enforcement.md](enforcement.md).
