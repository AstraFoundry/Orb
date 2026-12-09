// Package skill is Orb's self-evolving skill library.
//
// It follows Hermes progressive disclosure and Orb's borrow flow (ADR 020).
// Skills are SKILL.md files with frontmatter, grouped by category:
//
//	<root>/<category>/<name>/SKILL.md
//
// List returns names only. View returns one skill. ViewFile returns one file
// inside a skill. Manage creates, patches, and deletes a skill and its files.
// The first start tells the agent to load the self-evolving skill. Later
// starts pin skills.auto_load, or only this skill when that list is absent.
// The skill body is not copied into later turns.
//
// Deliberate differences from Hermes, recorded in ADR 020:
//   - learn-harnesses uses the inherit offer and borrow. It does not scan
//     other agents again and does not copy their skill directories.
//   - A skill changes only through Manage. There is no background review.
//   - The session pin names the skill. The agent views the body on demand.
//   - Frontmatter is a line-oriented subset (name and description), the same
//     shape Orb already reads from borrowed SKILL.md files. Nested YAML maps
//     are not accepted.
package skill
