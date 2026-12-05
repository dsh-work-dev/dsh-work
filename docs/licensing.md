English | [简体中文](zh-CN/licensing.md) | [日本語](ja-JP/licensing.md)

# Licensing

DSH Work is licensed under `AGPL-3.0-only` ([LICENSE](../LICENSE), unmodified AGPLv3 text, version 3 only). Uses requiring an exception need express [written permission](../COMMERCIAL.md) from the relevant copyright holders.

## Scope and separately licensed components

`AGPL-3.0-only` covers project-owned source, documentation, and assets unless a file or component specifies another license:
- `browser-extension/` retains its `Apache-2.0` license (`browser-extension/LICENSE`, `browser-extension/NOTICE`, `browser-extension/PROVENANCE.txt`).
- Third-party dependencies, external DSH runtimes, and user plugins keep their own licenses.
- Code licenses grant no trademark rights; see [branding.md](branding.md).

## Distribution and network use

Commercial use is permitted under `AGPL-3.0-only`. Distributing covered binaries or modified source requires preserving notices, license texts, and Corresponding Source access. Under AGPL section 13, modified versions supporting remote network interaction must offer Corresponding Source to remote users. Using AI tools to transform covered code does not create a license exception.

## Contributions and commercial relicensing

Before merging an external copyrightable contribution, the maintainer must retain a signed contributor agreement covering both `AGPL-3.0-only` and commercial relicensing (confirming contributor authority and employer permission where required). Contributors keep copyright unless their agreement states otherwise. A PR or sign-off alone grants no commercial relicensing right.

Before issuing a written exception, verify ownership for every included contribution and list third-party exclusions. Git author metadata is provenance, not proof of ownership.

## Release compliance checklist

- Ship `LICENSE` and `COMMERCIAL.md` alongside every distributed binary/installer (already included in the Windows NSIS installer; apply to macOS DMG and other packages).
- Provide exact Corresponding Source and build/install instructions required by the AGPL (a bare repo URL alone does not prove completeness).
- Preserve third-party license texts and notices for bundled dependencies and keep separately licensed paths identified.
- Archive each release's exact source revision, source archive, build inputs, notices, and exception records.

## Rationale

`AGPL-3.0-only` plus discretionary written exceptions supports open collaboration while requiring reciprocal source availability for derivatives and modified network services. `Apache-2.0` was rejected because it allows closed-source derivatives; noncommercial licenses were rejected to keep an open-source license permitting commercial use. Revisit if contribution rights cannot be secured or adoption requirements change.
