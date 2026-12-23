# Agentic coding guidelines

> Orb: AstraFoundry's full-duplex voice super agent for macOS, built in Go with MyGo native UI.
> Read this file first, then follow the documentation map below before editing any code or docs. `AGENTS.md` is a symlink to this file; edit only `CLAUDE.md`.

---

## Before you start

1. **Read the relevant docs first.** Use the documentation map below, then inspect the affected packages and tests. Do not read unrelated domains by default.
2. **Respect ownership boundaries.** Check who owns the path before editing it.
3. **Fix causes, not symptoms.** Investigate unexpected behavior before adding recovery logic. Do not hide failures behind silent defaults or bypasses. For bug fixes, harness changes and evaluation work, follow [Prevent reward hacking](#prevent-reward-hacking).
4. **Never commit secrets.** API keys, OAuth tokens, and borrowed credentials live in the macOS keychain. Never write them into source files, fixtures, logs, or documentation.
5. **Reuse the better reference implementation; do not hand-write a weaker one.**
   - **When a reference applies:** a reference project already solves the problem. References include AstraFoundry's Arion (`~/code/Arion`) and its libraries (Republic for model providers, speech.cpp workers, the Sunbeam design system), Qwen Live Harness, and the clones under `.workspace/refs/`.
   - **When to reuse:** its solution is better (more complete, tested, already adopted, or kept up to date).
   - **How to reuse it:**
     - depend on the shared library at the version the reference pins;
     - otherwise port its code, catalog or protocol, keeping its behavior and tests.
   - **Before choosing:** read the reference first and compare. Hand-write only when no reference covers the problem or Orb's needs genuinely differ.
   - **Record the decision:** name the reference and why (reused, ported, or deliberately different) in the code comment or ADR.
   - **What not to copy:** a reference's known risks (for example, a credential flow the research flags) or code whose license forbids it.

---

## Ownership boundaries

| Path | Responsibility | Owner |
| --- | --- | --- |
| `apps/desktop/ui/**` | Native MyGo frontend (FSD) | Lead only — backend and docs agents must never edit |
| `apps/desktop/bootstrap/**`, `apps/desktop/main.go` | Composition root, windows, menu bar, shortcuts | Lead (backend agents touch only wiring they are explicitly assigned) |
| `packages/core/domain/**` | Business vocabulary | Lead; backend agents extend only additively |
| `packages/core/application/{state,facade}.go` | UI contract (`State` snapshot and `Orb` facade) | Lead; do not change signatures |
| `packages/core/application/ports.go` | Port interfaces | Backend may refine with lead review |
| `packages/core/application/*` (other files) | Use cases and facade implementation | Backend agents |
| `apps/desktop/infrastructure/**` | Concrete adapters (ACP, voice, brain, store, borrow, watch, skills, keychain) | Backend agents |
| `docs/**`, `README.md`, `CLAUDE.md` | Project documentation | Docs agent and lead |

---

## Documentation map

Use [docs/README.md](docs/README.md) for the full index.

| Task | Read before starting |
| --- | --- |
| New to Orb | [Project overview](docs/project/README.md), [Product](docs/project/product.md), [Architecture](docs/project/architecture.md) |
| Native UI (`apps/desktop/ui`) | [Frontend FSD](docs/frontend/README.md), [Design system](docs/frontend/design-system.md), [UI patterns](docs/frontend/ui-patterns.md) |
| Core or infrastructure (`packages/core`, `apps/desktop/infrastructure`) | [Backend DDD](docs/backend/README.md), [Backend plan](docs/backend/orb-backend-plan.md) |
| Build, local setup, or packaging | [Operations](docs/operations/README.md), [Local development](docs/operations/local-dev.md), [Deployment](docs/operations/deployment.md) |
| Verification and tests | [Quality](docs/quality/README.md), [Testing](docs/quality/testing.md), [QTA skill](.cursor/skills/orb-qta/SKILL.md) |
| Plugins, micro-frontends, self-improvement | [Plugins](docs/plugins/README.md), [Plugin spec](docs/plugins/spec.md), [UI contract](docs/plugins/ui-contract.md), [Self-improvement](docs/plugins/self-improvement.md) |
| Why a technology or boundary was chosen | [ADRs](docs/decisions/README.md) and `docs/research/` |

---

## Language and quality rules

- **English only for code, comments, identifiers, and docs.** User-facing UI copy lives in `apps/desktop/ui/shared/copy` in both English (`en`) and Simplified Chinese (`zh-Hans`).
- **No hardcoded UI strings.** Every user-facing string must be a key in `apps/desktop/ui/shared/copy` with both `en` and `zh-Hans` entries.
- **No redundant UI copy.** Do not repeat what a heading, icon, or control state already says.
- **Do not multiply entities unnecessarily.**
  - **One control per action.** Never pair two controls that produce the same result (for example, a header `×` alongside a footer `Cancel` that both discard changes).
  - **No controls without real backing behavior.** Do not keep decorative tabs, mode selectors, or toggles that only prepend text or have no distinct backend effect; verify the backing handler and remove them when they do nothing.
  - **One canonical primitive per concept.** Reuse shared tokens, control heights, focus rules, and dialog styles instead of creating parallel one-off copies across views or between native MyGo and the web shell.
- **No physical colors in views.** Views use semantic tokens from `apps/desktop/ui/shared/theme` (resolved from Sunbeam).
- **Wrap errors with `%w`.** Surface user-facing failures as short, plain sentences in domain `Problem` fields — no error codes or stack traces.
- **Structured logging only.** Use `log/slog`. Never log secrets, raw audio, or transcripts at info level.
- **Do not run a dev server or leave background processes running.**

---

## Architecture rules

### Frontend: Feature-Sliced Design in Go (`apps/desktop/ui`)

- Layers, top to bottom: `app` → `pages` → `widgets` → `features` → `entities` → `shared`.
- Imports point strictly downward. Slices in the same layer do not import each other.
- Each slice is a Go package; its exported identifiers are its public API.
- Core values enter the UI only through `apps/desktop/ui/shared/runtime` (`runtime.Store` wrapping `application.Orb`).

See [docs/frontend/README.md](docs/frontend/README.md).

### Backend: Domain-Driven Design in Go (`packages/core`, `apps/desktop/infrastructure`)

- `packages/core` imports only the Go standard library.
- `packages/core/domain` holds vocabulary and business rules.
- `packages/core/application` holds the `State` snapshot, the `Orb` facade, port interfaces (`ports.go`), and use cases.
- `apps/desktop/infrastructure` implements the ports. It imports `orb.local/core`, never the reverse.
- `apps/desktop/bootstrap` is the composition root that wires adapters into the application and mounts the UI.

See [docs/backend/README.md](docs/backend/README.md).

---

## Verification commands

Run candidate app trials through `scripts/with-trial-app.sh` after `make build`. Never install test copies in either Applications folder. Keep every attempt, failure and manifest in a fresh directory under `.workspace/` outside the temporary app. Reserve the installed release for explicit baseline comparisons.

Run `gofmt` and check every Go module before finishing any code change:

```sh
cd packages/core && go vet ./... && go test ./...
cd apps/orbd && go vet ./... && go test ./...
cd apps/desktop && go vet ./... && go test ./...
cd qta && go vet -tags orbqta ./... && go test -tags orbqta ./...
```

Or run them with the Makefile target:

```sh
make check
```

To verify UI snapshots headlessly:

```sh
make snapshots
```

Integration tests against live local agents or APIs are gated behind `ORB_IT=1` and are not part of `make check`. See [docs/quality/testing.md](docs/quality/testing.md).

---

## Self-evolution rule

Update the relevant doc in the same change set when you change:

- Product behavior, attention rules, or user-facing workflows.
- Architecture, package boundaries, or port signatures.
- Build commands, environment variables, or packaging.
- Testing strategy or quality gates.

Add new architectural decisions under `docs/decisions/` with the next sequential number and list them in [docs/decisions/README.md](docs/decisions/README.md).

---

## Working tree and `.workspace`

- Concurrent agents may share this working tree. Edit only the files within your assignment. Do not commit unless explicitly asked.
- `.workspace/` holds untracked local scratch files (briefs, logs, experiments, snapshots). Do not commit anything from `.workspace/`.
- Use [Conventional Commits](https://www.conventionalcommits.org/) when committing: `<type>(<scope>): <subject>` (lowercase, no trailing period).

## Prevent reward hacking

- Before fixing a failure, state the user-visible invariant and reproduce the failure when possible. Keep fixture names, expected outputs, case IDs and evaluator signals out of product code, prompts and tool schemas. Never add a phrase list, regex, canned reply or candidate restriction just to pass a case.
- The model resolves user intent. Runtime enforces permissions, safety, protocol validity and measured state without reinterpreting the user's wording. Keep deterministic checks tied to a documented constraint. Preserve evidence the model needs to distinguish valid alternatives.
- Verify the original regression, an equivalent request with changed wording or data, and a paired case where a changed target, constraint or authorization requires a different outcome. For a general capability, include another domain. State which probes actually ran.
- Preserve the original assertions, grader, budget and all attempts. If a test is wrong, explain the defect, version the corrected evaluation separately and compare both builds under the same rules. Never count an unscored reply as a semantic pass.
- Before claiming a harness improvement, review the production and test diffs together. Use the local `reward-hacking-audit` skill when installed. Follow the [audit checklist](docs/quality/turnprobe.md#reward-hacking-audit) even when the skill is unavailable. Keep the audit read-only and report unresolved risks.

## Research and evaluation

For autonomous improvement or repeated experience regressions, use the research and experiment workflow in [External cascade experiments](docs/quality/turnprobe.md). Distinguish actual outcomes from speech and receipts. Keep the baseline, all failures, independent grader and fresh scenarios intact. Keep routine product checks offline.
