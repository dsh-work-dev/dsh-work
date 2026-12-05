English | [简体中文](zh-CN/README.md) | [日本語](ja-JP/README.md)

# DSH Work Documentation

This directory holds the accepted end-state specifications for DSH Work. Every document describes what the system does today and the contracts code must preserve.

## Specifications

| Document | Scope |
|---|---|
| [product.md](product.md) | Purpose, domain glossary, ownership boundaries, privacy contract, capabilities, and platform status |
| [architecture.md](architecture.md) | Process topology, module map, IPC, host plugins, storage layout, installers, logging, and runtime invariants |
| [ui-spec.md](ui-spec.md) | Multi-surface UI architecture, Solid 2.0 + framework-agnostic core, design system, dual-layer theme engine, Shell, Startup, Settings 2.0, Overview 2.0, and Desktop Pet |
| [automation.md](automation.md) | Chrome/Edge browser control, embedded CEF browser, Windows and macOS computer control, and component management |
| [recovery-and-releases.md](recovery-and-releases.md) | Version snapshots, restore transactions, failure policies, release channels, update trust, and feed promotion |
| [verification.md](verification.md) | Safety standards, local verification gates, CDP UI inspection, and test boundaries |
| [branding.md](branding.md) | Product name (`DSH Work`) vs technical identifiers (`dsh-work`), visual assets, forks, and trademark boundaries |
| [licensing.md](licensing.md) | `AGPL-3.0-only` scope, separately licensed components, contributor agreements, and release checklist |
| [enforcement.md](enforcement.md) | Ownership records, evidence preservation, allegation assessment, compliance notices, and escalation |

## Root documents

- [README.md](../README.md) — overview and quick start
- [CONTRIBUTING.md](../CONTRIBUTING.md) — toolchain, build/test workflow, CLI usage, and engineering rules
- [COMMERCIAL.md](../COMMERCIAL.md) — licensing exceptions and reservation of rights
- [AGENTS.md](../AGENTS.md) — repository rules for automated coding agents (English canonical)

## Maintaining decisions

Technical decisions live in the specification section they govern, stating the current choice, rationale, rejected options, and revisit conditions. When a decision changes, rewrite that section in place; Git preserves history.
