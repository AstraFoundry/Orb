# ADR 008: AGPL-3.0 license

## Title

License Orb under the GNU Affero General Public License v3.0 only.

## Status

Accepted

## Context

Orb is AstraFoundry's full-duplex voice super agent, published as a public repository. The tree previously carried no project license. Phase 2 plans a cloud steward that mounts a local Orb runtime over the network, so the license has to cover hosted use as well as distributed binaries.

AstraFoundry's other public desktop apps, [Kumo](https://github.com/AstraFoundry/KumoApp) and [Arion](https://github.com/AstraFoundry/Arion), use AGPL-3.0-only.

## Decision

The repository is licensed under the GNU Affero General Public License v3.0 only (SPDX `AGPL-3.0-only`). The full text is [`LICENSE`](../../LICENSE).

Bundled third-party components keep their own notices:

- Lucide icons, ISC, `apps/desktop/ui/shared/icons/svg/LICENSE`
- LobeHub Icons, MIT, `apps/desktop/ui/shared/icons/svg/LICENSE-lobehub` and `apps/desktop/ui/shared/icons/agents/LICENSE`
- Bundled faces, SIL Open Font License, `apps/desktop/ui/shared/typography/fonts/`

## Consequences

- Anyone may use, modify, and redistribute Orb. Offering a modified Orb over a network, including a hosted steward, requires publishing the corresponding source under the same license.
- AstraFoundry, as copyright holder, can run its own hosted edition or grant a separate commercial license, for as long as it owns or is licensed to relicense every contribution.
- The third-party licenses already in the tree (ISC, MIT, OFL) remain compatible with distributing Orb under AGPL-3.0.

## Alternatives considered

- **MIT / Apache-2.0.** Broad adoption, and a hosted fork can stay closed.
- **GPL-3.0-only.** Copyleft applies when binaries are distributed. A network steward would not have to release its source.
- **No license.** A public repository with no license grants no reuse rights.

## References

- [GNU AGPL-3.0](https://www.gnu.org/licenses/agpl-3.0.html)
- [Architecture: Phase 2 cloud steward](../project/architecture.md#phase-2-boundary-cloud-steward-planned)
