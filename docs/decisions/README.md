# Decisions

This directory records Architecture Decision Records (ADRs) for Orb. Each ADR captures a significant decision, its context, consequences, and rejected alternatives.

## When to write an ADR

Write an ADR when a decision:

- Is hard to reverse.
- Affects multiple modules or ownership boundaries.
- Has non-obvious trade-offs.

## Index

| Number | Title | Status |
| --- | --- | --- |
| [`001-native-mygo-app.md`](001-native-mygo-app.md) | Native MyGo desktop app | Accepted |
| [`002-single-process-voice-cascade.md`](002-single-process-voice-cascade.md) | Single Go process with an in-process voice cascade | Accepted |
| [`003-acp-mounted-agents.md`](003-acp-mounted-agents.md) | ACP as the only way to mount agents, one process per session | Accepted |
| [`004-operational-feed-and-attention-policy.md`](004-operational-feed-and-attention-policy.md) | Operational feed and attention policy | Accepted |
| [`005-sunbeam-design-system-and-bundled-faces.md`](005-sunbeam-design-system-and-bundled-faces.md) | Sunbeam design system and bundled faces | Accepted |
| [`006-docs-and-delegation-workflow.md`](006-docs-and-delegation-workflow.md) | Documentation and multi-agent delegation workflow | Accepted |
| [`007-voice-first-superagent-harness.md`](007-voice-first-superagent-harness.md) | Voice-first SuperAgent harness | Accepted |
| [`008-agpl-license.md`](008-agpl-license.md) | AGPL-3.0 license | Accepted |
| [`009-microfrontend-surfaces-and-goals.md`](009-microfrontend-surfaces-and-goals.md) | Micro-frontend surfaces, Goal-first hierarchy, and declarative contracts | Accepted (amended by 010) |
| [`010-superagent-owned-goals.md`](010-superagent-owned-goals.md) | Superagent-owned goals with branch tasks; the user never addresses sub-agents | Accepted |

Use [`adr-template.md`](adr-template.md) when adding the next sequential ADR. Never reuse a number.
