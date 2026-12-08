---
name: technical-writing
description: Write and maintain DSH Work documentation in plain engineering prose with 1:1 trilingual (en, zh-CN, ja-JP) end-state specifications.
---

# Technical Writing

Follow these rules whenever creating or editing repository documentation.

## Prose rules (cursor/pstack/technical-writing)

- **Cut every word that does no work.** Prefer short, direct sentences and compact tables over narrative paragraphs.
- **Use everyday engineering words.** Write `use` instead of `utilize`, `start` instead of `initialize` (when not referring to an init symbol), `keep` instead of `maintain`.
- **No artificial jargon or marketing language.** Never invent abstract terms when a concrete symbol, file path, CLI flag, or command exists.
- **Precision over synonyms.** Reference the exact Go package, file path, CLI command, config key, or `lifecycle.ErrorCode`.
- **End-state truth only.** Describe what the system does today and what contracts code must preserve. Do not keep evolution history, scratch test logs, or "superseded" notes; Git keeps history.
- **Graceful fallback.** If a strict formatting rule makes a sentence awkward, rewrite it for clarity.

## Trilingual parity

- English (`en`) is the canonical source (`README.md`, `CONTRIBUTING.md`, `COMMERCIAL.md`, `docs/*.md`).
- Formal docs must maintain 1:1 parity using filename suffixes in the same directory: `zh-CN` (`*.zh-CN.md`, e.g., `README.zh-CN.md`, `CONTRIBUTING.zh-CN.md`, `COMMERCIAL.zh-CN.md`, `docs/*.zh-CN.md`) and `ja-JP` (`*.ja-JP.md`, e.g., `README.ja-JP.md`, `CONTRIBUTING.ja-JP.md`, `COMMERCIAL.ja-JP.md`, `docs/*.ja-JP.md`). Do not use locale subdirectories under `docs/`.
- Every mirror must have the exact same H1/H2/H3 heading structure as its English source and include the language switcher line at the top.
- Never translate `DSH Work`, `dsh-work`, file paths, CLI commands, symbol names, config keys, or error codes.
- `AGENTS.md` and `.agents/skills/**` stay English-only to prevent rule drift.

## Verification

Run after any documentation change:

```bash
node scripts/check-docs.mjs
red check --json
```
