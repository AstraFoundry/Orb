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
| [`009-microfrontend-surfaces-and-goals.md`](009-microfrontend-surfaces-and-goals.md) | Micro-frontend surfaces, Goal-first hierarchy, and declarative contracts | Accepted (amended by 010, 011) |
| [`010-superagent-owned-goals.md`](010-superagent-owned-goals.md) | Superagent-owned goals with branch tasks; the user never addresses sub-agents | Accepted (amended by 011, 018) |
| [`011-feed-and-goals-as-separate-sections.md`](011-feed-and-goals-as-separate-sections.md) | Feed and Goals as separate sections; every control does one visible thing | Accepted (amended by 012, 023) |
| [`012-proactive-offers-feed-approvals-plugins.md`](012-proactive-offers-feed-approvals-plugins.md) | Orb offers first, every approval lives in the Feed, plugins replace skills and memory pages | Accepted (amended by 014, 023) |
| [`013-open-page-as-orb-tools.md`](013-open-page-as-orb-tools.md) | The open page is Orb's tools (AG-UI frontend tools) | Accepted |
| [`014-decisions-in-goal-comments.md`](014-decisions-in-goal-comments.md) | Decisions live where the work lives: Orb triages, then asks in the goal's comments | Accepted (amended by 023) |
| [`015-model-providers-through-republic.md`](015-model-providers-through-republic.md) | Language models through Republic, as Arion does; models picked from the provider's list | Accepted |
| [`016-unified-models-and-qwen3-tts.md`](016-unified-models-and-qwen3-tts.md) | Unified Models section (LLM, ASR, TTS, Realtime) and Qwen3-TTS local & cloud support | Accepted |
| [`017-dispatch-gate-for-goal-branches.md`](017-dispatch-gate-for-goal-branches.md) | Dispatch gate for goal branches | Accepted |
| [`018-live-timelines-for-branch-sessions.md`](018-live-timelines-for-branch-sessions.md) | Live timelines for branch sessions | Accepted |
| [`019-voice-rest-and-stage-length.md`](019-voice-rest-and-stage-length.md) | Voice rest, wake, and a short home stage | Accepted |
| [`020-self-evolving-harness-skill.md`](020-self-evolving-harness-skill.md) | Self-evolving skill for learning other harnesses | Accepted |
| [`021-replace-stale-daemon-when-idle.md`](021-replace-stale-daemon-when-idle.md) | Replace a stale daemon only once it is idle | Accepted |
| [`022-comments-answered-in-thread.md`](022-comments-answered-in-thread.md) | Comments are answered in their thread; follow-ups read as comments; internal links | Accepted (amended by 024) |
| [`023-projects-layered-feed-and-search.md`](023-projects-layered-feed-and-search.md) | Projects the superagent files goals into, a layered Feed with one queue, live cards, and search | Accepted (amended by 024) |
| [`024-agent-subscriptions-glyphs-folding.md`](024-agent-subscriptions-glyphs-folding.md) | Superagent-owned subscriptions, project glyphs, folding projects, and one send key | Accepted |
| [`025-astrafoundry-account-and-avatar-menu.md`](025-astrafoundry-account-and-avatar-menu.md) | AstraFoundry account sign-in (ported from Arion) and the avatar menu at the sidebar foot | Accepted |
| [`026-orb-domains-center-and-account-gateway.md`](026-orb-domains-center-and-account-gateway.md) | `orb.astrafoundry.si` static site, `api.orb.astrafoundry.si` center as the API gateway, `astrafoundry.si` as the only account gateway | Proposed |
| [`027-home-board-behind-the-reply.md`](027-home-board-behind-the-reply.md) | Home's right rail is the board behind Orb's reply, not a copy of the Feed | Accepted |
| [`028-expressive-orb-and-design-profile.md`](028-expressive-orb-and-design-profile.md) | The Orb gets a face, materials and gestures from a design profile that the user and Orb itself can change | Accepted |
| [`029-goal-branch-session-isolation.md`](029-goal-branch-session-isolation.md) | Isolate goal branch sessions | Accepted |
| [`030-worker-model-selection.md`](030-worker-model-selection.md) | Select a model per worker | Accepted |
| [`031-plugins-everything-orb-can-change.md`](031-plugins-everything-orb-can-change.md) | Plugins are everything Orb can change about itself: one spec, hot swap, micro-frontends, self-improvement | Accepted |
| [`032-local-voice-protection.md`](032-local-voice-protection.md) | Verify trusted voices and wake phrases on the microphone host | Accepted |
| [`033-goal-boards-and-editorial-reader.md`](033-goal-boards-and-editorial-reader.md) | Current work, owner decisions and independent illustrated reading | Accepted |
| [`034-feed-preferences.md`](034-feed-preferences.md) | Personal instructions for scheduled Feed editions | Accepted (amended by 045) |
| [`035-front-window-control.md`](035-front-window-control.md) | Review computer input on the Mac | Proposed |
| [`036-window-ink.md`](036-window-ink.md) | Separate freehand drawing and foreground pictures from reviewed input | Proposed |
| [`037-display-ink.md`](037-display-ink.md) | Draw standalone sketches on the primary display and scope visual reads | Proposed |
| [`038-display-targets.md`](038-display-targets.md) | Locate named screen targets locally for passive circles | Proposed |
| [`039-model-visual-context.md`](039-model-visual-context.md) | Resolve visual intent before acquiring a picture | Proposed |
| [`040-progressive-display-ink.md`](040-progressive-display-ink.md) | Stream freehand strokes and play unshown geometry on the primary display | Proposed |
| [`041-drawing-repair.md`](041-drawing-repair.md) | Track pending and committed artwork independently of speech | Proposed |
| [`042-canvas-targets.md`](042-canvas-targets.md) | Select canvas layers and ground spoken feedback | Proposed |
| [`043-computer-targets.md`](043-computer-targets.md) | Separate Orb page state, desktop evidence and reviewed app launch | Proposed |
| [`044-computer-continuation.md`](044-computer-continuation.md) | Resume requests blocked before computer control and trace local outcomes | Proposed |
| [`045-proactive-feed-seeding.md`](045-proactive-feed-seeding.md) | Proactive Feed seeding from a curated catalog | Accepted |
| [`046-desktop-recovery.md`](046-desktop-recovery.md) | Refresh skipped desktop commands without replaying input | Proposed |
| [`047-setup-navigation.md`](047-setup-navigation.md) | Open the relevant Orb settings group for blocked requests | Proposed |
| [`048-desktop-task-approval.md`](048-desktop-task-approval.md) | Reuse browser approval within one request and recover from skipped input | Proposed |
| [`049-desktop-dialogue.md`](049-desktop-dialogue.md) | Bind corrections and confirmations to a verified app and recheck navigation | Proposed |
| [`050-turn-authority.md`](050-turn-authority.md) | Separate semantic selection from tool enforcement | Proposed |
| [`051-layered-ink.md`](051-layered-ink.md) | Place new ink relative to a confirmed layer | Proposed |
| [`052-live-continuity.md`](052-live-continuity.md) | Keep desktop work across interruptions and side conversations | Proposed |
| [`053-object-edits.md`](053-object-edits.md) | Edit a member of a confirmed drawing | Proposed |
| [`054-drawing-commands.md`](054-drawing-commands.md) | Bind a drawing to one submission and one result | Proposed |
| [`055-retained-shapes.md`](055-retained-shapes.md) | Retain geometric shapes and their coordinate frames | Proposed |
| [`056-layer-paint.md`](056-layer-paint.md) | Edit paint on a confirmed layer | Proposed |
| [`057-confirmed-motion.md`](057-confirmed-motion.md) | Correct drawing operations from confirmed changes | Proposed |
| [`058-task-evidence.md`](058-task-evidence.md) | Carry attempts alongside confirmed changes | Proposed |
| [`059-movement-history.md`](059-movement-history.md) | Retain a movement outcome across restarts | Proposed |
| [`060-collection-edits.md`](060-collection-edits.md) | Edit a set of members in one confirmed drawing | Proposed |
| [`061-scene-activity.md`](061-scene-activity.md) | Separate compositing from activity rules | Proposed |
| [`062-spatial-observation.md`](062-spatial-observation.md) | Preserve the authored frame during observation and repair | Proposed |
| [`063-desktop-input-evidence.md`](063-desktop-input-evidence.md) | Separate desktop input delivery from its effects | Proposed |
| [`064-rust-daemon.md`](064-rust-daemon.md) | Build the resident daemon in Rust | Proposed |

Use [`adr-template.md`](adr-template.md) when adding the next sequential ADR. Never reuse a number.
