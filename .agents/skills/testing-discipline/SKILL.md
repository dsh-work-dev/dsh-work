---
name: testing-discipline
description: Keep DSH Work's Go and frontend test suites lean, high-signal, and contract/E2E driven.
---

# Testing Discipline

## What to test

- **Test public contracts and real boundaries**: IPC protocols, lifecycle state transitions, permission/security enforcement, atomic persistence/recovery, cross-locale/theme invariants, and end-to-end user flows.
- **Prefer table-driven tests** over many fragmented single-case files in the same package.
- **Prefer one end-to-end contract test** over ten mock-heavy unit tests that wire fake implementations together.

## What not to write

- **No tautological tests**: never test Go/JS language semantics, constant assignments, or mocks that only assert the mock was called.
- **No implementation-coupled white-box tests**: never assert private helper call order, internal struct field layouts unrelated to wire/disk contracts, or brittle HTML class/DOM-structure strings.
- **No leftover debugging fragments**: when fixing a bug, fold the regression assertion into the owning contract or E2E test suite rather than leaving a 25-line one-off file behind.

## Verification

- Go: `wails3 task test`
- Frontend: `wails3 task frontend:test`
- Full gate: `wails3 task verify`
