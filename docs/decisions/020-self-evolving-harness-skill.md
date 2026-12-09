# Self-evolving skill for learning other harnesses

## Status

Accepted

## Context

Hermes Agent stores procedures as `SKILL.md` files with frontmatter, grouped by category. The agent lists skill names, views one skill, or views one file inside a skill, and revises them with a manage operation (`create`, `patch`, `delete`, including files). A session can pin skills with `skills.auto_load` so the pin is part of the session prompt rather than something repeated on every turn.

Orb already learns other harnesses through inherit and borrow. After onboarding, `kickInherit` scans with `borrow.Scanner` and publishes one Feed offer. That scan is the only inventory of connectors, skills, and instructions. The first start did not tell the agent to load a procedure for reading that offer and bringing items in.

## Decision

Orb keeps one seed skill, `evolve/self-evolving`, as `SKILL.md` under the daemon skills directory (`<data>/skills`). Its `learn-harnesses` submodule tells the agent to inspect what inherit and borrow already found and to bring items in only when the user accepts that offer. The same directory holds `references/learn-harnesses.md` so the agent can view that file alone.

The library in `packages/core/skill` is the vocabulary and the operations:

- List returns names only.
- View returns one skill's `SKILL.md`.
- View one file returns a path that stays inside that skill.
- Manage creates, patches, and deletes a skill and its files. A new description wider than the index (60 characters) is rejected. Name, description, and a non-empty body are required. The body cap is 100,000 characters.

`kickInherit` arms the prompt before it publishes the offer. The first start tells the agent to load `self-evolving` and does not include the skill body. Later starts pin `skills.auto_load` when that list is already stored in `<data>/skills/autoload.json`; otherwise they pin only this skill. The pin is applied once, when the voice session opens, through the session personalization slot. Later turns of that session do not receive the body.

The daemon also offers `list_skills`, `view_skill`, and `manage_skill` as optional voice tools, pointed at the same library. They are not copied into the fixed voice prompt.

The skills loader reads `<category>/<name>/SKILL.md` next to `<id>/skill.json`. A category directory is not a broken command skill. A command directory that lost `skill.json` still fails the load. The seed file is written when it is missing and is not overwritten when it is already there, so a patch survives the next start.

## Consequences

- The agent has one procedure for other harnesses, and that procedure reuses the borrow offer instead of growing a second scanner.
- The skill can be revised in place. The seed returns only when `SKILL.md` is absent.
- Session prompts stay small: a name and an instruction to view, not the document on every turn.
- Plugins can list the document skill without a command badge. The UI already treats an unknown kind as a plain instruction skill, so no new copy key is required.

## Alternatives considered

- **Paste the skill into the fixed voice prompt.** Rejected. That repeats the body on every session and skips progressive disclosure.
- **Scan harness homes from the skill.** Rejected. `borrow.Scanner` is already the inventory. A second walk would drift from the offer the user answers.
- **A background review that rewrites skills after complex turns.** Rejected. Hermes ships that fork, and this product keeps unattended skill rewriting out of scope. Evolution is an explicit manage call.
- **Copy Hermes tool names and YAML metadata into the skill.** Rejected. The frontmatter Orb already understands is a flat `name` and `description`. The tools are Orb's `list_skills`, `view_skill`, and `manage_skill`.

## References

- [Reference teardown: Hermes Agent](../research/reference-teardown.md)
- [ADR 012](012-proactive-offers-feed-approvals-plugins.md)
- [`packages/core/skill`](../../packages/core/skill)
- [`apps/orbd/internal/runtime/inherit.go`](../../apps/orbd/internal/runtime/inherit.go)
