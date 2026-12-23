# Workspace Agent Rules

## Toolchain and sandbox

- Do not relocate `GOPROXY`, `GOCACHE`, `GOMODCACHE`, `PNPM_HOME`, pnpm store, npm cache, or equivalent tool caches.
- Use the machine's resolved Go, Node, npm, and Wails toolchain with its native environment.
- If sandbox restrictions block a command, preserve the exact error and use a safe non-path-changing alternative or request escalation.

## Dependency-first implementation

- Prefer mature, maintained community libraries for general-purpose functionality before writing custom infrastructure.
- Compare API, maintenance, security, platform coverage, and lifecycle guarantees before replacing a library with custom code; record the justification in the governing doc section.

## Documentation and RED

- `red.toml` maps Research (`.research/records/`), Evolve (`.evolve/`), and Document (`README*.md`, `CONTRIBUTING*.md`, `COMMERCIAL*.md`, `AGENTS.md`, `docs/**`).
- Keep `.research/` and `.evolve/` local and out of Git. Keep `.agents/skills/` and `red.toml` tracked.
- Follow `.agents/skills/technical-writing/SKILL.md` for all documentation: plain engineering English as the canonical source, end-state specs only, exact symbols and paths, and 1:1 trilingual sync (`en`, `zh-CN`, `ja-JP`) for formal docs.
- Investigate and report code-vs-doc conflicts instead of silently picking one side.
- Run `red check --json` and `wails3 task docs:check` after changing docs or RED configuration.

## UI and frontend architecture

- Follow `docs/ui-spec.md` and `.agents/skills/ui-architecture/SKILL.md`.
- User-facing copy describes only an action, state, result, or decision the user needs. Never expose agent rules, architecture constraints, internal enum names, or storage keys in UI copy.
- Keep core logic (`core/ipc`, `core/i18n`, `core/theme`, CSS `@layer` tokens) framework-agnostic.
- Never add hardcoded hex/RGB colors or `!important` outside `tokens.css` / explicit transparent-surface resets. Never mutate `.shell-bar` DOM from outside `features/shell/`.
- Keep `en`, `zh-CN`, and `ja-JP` frontend locales 100% key-aligned.

## Testing discipline

- Follow `.agents/skills/testing-discipline/SKILL.md`.
- Prefer contract and end-to-end tests at real boundaries over brittle white-box unit tests coupled to private internals.
- Do not add tautological tests, mock-only assertions, or one-off debugging fragments.

## Verifying the running app

- Verify UI behavior over CDP (`DSH_WORK_WEBVIEW_DEBUG_PORT` and `scripts/dev-cdp.mjs`) per `docs/verification.md`. Never take over the user's mouse, keyboard, or screen.
- Start `wails3 task dev` from an ordinary terminal, not from inside an MSIX package context.
- Restore any appearance, Pet, Run context, or draft changes made while checking.
- Run `wails3 task verify` before finishing substantive changes.
