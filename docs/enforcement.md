English | [简体中文](zh-CN/enforcement.md) | [日本語](ja-JP/enforcement.md)

# Responding to Suspected Infringement

Every enforcement claim requires four elements: an identifiable rights holder, protected material, an applicable license or right, and a documented violation. See [COMMERCIAL.md](../COMMERCIAL.md) and [licensing.md](licensing.md).

## 1. Verify standing and ownership

Before sending a formal notice or platform complaint, privately record:
- the claimant's legal identity, contact details, owned works, and authorization to act for other owners;
- development records, contributor agreements, assignments, and employer releases (Git author fields or repo ownership alone do not prove ownership of every file);
- per-file separation of original code, upstream code, third-party dependencies, and separately licensed components (`browser-extension/` is Apache-2.0).

Confirm jurisdiction-specific prerequisites (registrations, evidence formalities, limitation periods) with counsel before filing.

## 2. Retain release records proactively

For every public release, privately archive: source revision and archive, license and notices, build inputs/instructions, binaries, publication URLs, and signed contributor agreements. For AI-assisted material where authorship may matter, preserve design drafts and substantive human revisions.

## 3. Preserve violation evidence privately

Store case records privately (never commit evidence bundles or personal details to the public repo):
- Observer, collection date/timezone, URLs, repo/revision, product version, publisher, and distribution channel.
- Lawfully obtained binaries, source archives, pages, and screenshots showing distribution, notices, source offers, or branding.
- Exact steps taken to locate or request Corresponding Source and responses received (with dates).
- File/line comparisons mapping protected expression to the suspected copy, excluding common dependencies, boilerplate, and purely functional similarities. Keep raw originals separate from annotations.
- Applicable license clause, correspondence, and any claimed exception.

Collect only via authorized access and inspect untrusted binaries in an isolated environment.

## 4. Map facts to the applicable rule

| Observation | Required check |
|---|---|
| Covered binaries distributed without source access | Check AGPL section 6, distribution method, and actual Corresponding Source offer. |
| Modified covered source missing notices or license | Check AGPL sections 4 and 5 for the specific omitted obligation. |
| Modified covered software used over a network | Check AGPL section 13 source offer to remote users. |
| Covered code combined into a proprietary product | Review work boundaries and license coverage with counsel; coexistence or IPC alone does not prove coverage. |
| Apache-2.0 component reused | Check Apache-2.0 notice/attribution conditions; closed-source reuse alone is allowed. |
| Official branding or logo copied | Assess trademark, artwork, or misleading-origin rights separately from AGPL. |
| Similar features or alleged AI-rewritten code | Prove copied protected expression and provenance; feature similarity or AI-detector scores alone are insufficient. |

## 5. Seek compliance, then escalate

1. Send a factual compliance notice naming the rights holder, accused version/URLs, matched material, violated clauses, requested remedy, and a reasonable response date. Retain all delivery and reply records.
2. For AGPL violations, respect section 8 of [LICENSE](../LICENSE) (termination, 60-day notice condition, and first-notice 30-day cure/reinstatement).
3. If unresolved, evaluate platform complaints (such as GitHub DMCA notices for verified copyright claims; trademark complaints follow a separate path), settlement, or judicial relief with counsel.
4. Public statements must stick to verified facts and distinguish allegations from findings. Retract or correct unsupported claims promptly and archive closed cases privately.
