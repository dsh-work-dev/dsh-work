---
name: ui-architecture
description: Author and maintain DSH Work's multi-entry Solid 2.0 frontend, design system, dual-layer theme engine, Settings 2.0, and Overview 2.0.
---

# UI Architecture

Read `docs/ui-spec.md` before making structural frontend changes.

## Layer boundaries

1. **Framework-agnostic core (`frontend/src/core/`)**: IPC wrappers, split `en`/`zh-CN`/`ja-JP` i18n catalogs, `ThemeManifest` compiler, `dsh-theme.ts`, and pure TS data models. Keep zero SolidJS imports here.
2. **Design system (`frontend/src/design-system/`)**:
   - Styles follow strict cascade layers: `@layer reset, tokens, base, primitives, layout, features, themes;`.
   - Never hardcode hex/RGB colors or `!important` outside `tokens.css` or explicit transparent-surface resets (`pet`, `computer-pointer`).
   - Use shared primitives (`Button`, `Switch`, `Select`, `Dialog`, `SettingsSection`, `SettingRow`, `Notice`, `OperationLog`). Do not introduce raw checkboxes for boolean settings or ad-hoc `<dialog>` markup.
3. **Feature views (`frontend/src/features/`)**:
   - Features do not import each other's internals and never mutate `.shell-bar` DOM directly (publish state to the shell store instead).
   - Keep individual view components focused (aim for < 300 lines; extract subcomponents or pure `model.ts` helpers when growing).
4. **Multi-entry surfaces**:
   - `index.html` (workbench), `permission.html`, `computer-control.html`, `computer-pointer.html`, `pet.html`. Never bundle Settings or Overview into tiny overlay windows.

## Adding a setting or theme

- **New setting**: Register metadata (id, group, page, i18n keys, search keywords) in the declarative Settings registry so navigation and `⌘K` search pick it up automatically. Keep the 6 single-concept groups (`General`, `Appearance`, `Automation`, `Environment`, `Security`, `System`).
- **New theme**: Add its id/modes to `internal/settings/appearance.go` and `ThemeRegistry` in the same order, define its `ThemeManifest` palette/geometry, and keep any special ornaments strictly inside `@layer themes`. Verify WCAG AA (≥ 4.5:1) contrast via the theme contract test.
- **i18n**: Add every key to `en`, `zh-CN`, and `ja-JP` in the same commit; never hardcode user-facing copy.

## Verification

```bash
cd frontend && npm run typecheck && npm test && npm run build
```
