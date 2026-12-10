package surface

func Layer0RoutingPrompt() string {
	return "Open a Goal when work spans sessions, agents, or milestones. Write a Post for a meaningful delivery, decision, or external change. Append a Comment to an existing Post when an executor, watcher, or requested reviewer adds new evidence on the same topic. Keep one-off answers and routine progress out of the Feed. Ask the user only when their decision is needed."
}

func Layer1WritingSpec(kind Kind) string {
	example := "<goal><headline>Keep the checkout ready for review</headline><section title=\"Milestone\"><p>Verify the isolated worktree.</p></section></goal>"
	if kind == Post {
		example = "<post topic=\"worktree\" kind=\"deliverable\" rank=\"quiet\"><headline>Worktree checks passed</headline><takeaways><li>Parallel runs use separate checkouts.</li></takeaways></post>"
	}
	brief := ""
	if kind == Post {
		brief = briefContract
	}
	return "Orb LiteXML v1. Use one " + string(kind) + " root and one nonempty headline. " + writingVocabulary + brief +
		"\nMinimal example:\n" + example
}

const writingVocabulary = `
Root attributes: version="1", id (optional). A goal can set status (active, needs-you, waiting-external, completed, archived) and status-detail. A post can set topic, goal, kind (deliverable, brief, watch, idea), and rank (blocking, speak, quiet).
Use headline, why, takeaways containing li, section title, p, ul/ol containing li, table containing tr and th/td, codeblock lang, mermaid, chart, diff, img, dynamic, alert type, details summary/open, steps containing step title, ask containing option, and evidence or ref. Inline tags are b, i, u, s, code, a href (HTTP/HTTPS or fragment), and br. Escape XML text and quote attributes.
Visual anchors must come from actual results: diff branch/added/removed/files/worktree with optional src, img src/alt for real screenshots, chart for measured values, or a table or source quote. Skip visuals when evidence is unavailable. Chart JSON uses version:1, type (bar, line, area, scatter, pie), x (data key), series (objects with key and optional label), and data (rows with an x value and numbers for each series key). Use a standard Mermaid diagram without directives or clickable links.
Use evidence session/seq/files (optional comma-separated file paths) and optional goal; seq is an entry number or inclusive start-end. An evidence group can contain ref elements with the same attributes. Cite real timeline entries and files only.
Give ask a unique kebab-case id, option children with distinct value attributes and readable text, and an optional recommend matching a value. Use dynamic src/title for a single HTML file with inline scripts/styles. Asset src paths start with assets/. Dynamic HTML must avoid external URLs, external scripts, frames, cookies, and browser storage.
Keep existing block IDs when editing. Patch only the blocks you need using their current revisions. Add comments and submit or settle decisions through the server.
`

// briefContract is how a post reads at a glance (ADR 023): the conclusion
// first, a few checkable facts, what the user must do only when they must,
// then the evidence and the next step.
const briefContract = `
A post is read at a glance. The headline states the conclusion, not the topic ("Barge-in now stops speech within 240 ms", not "Barge-in work"). Takeaways hold at most three facts, each with a number, a file or a name. Add an alert only when the user must act, saying what to do. Put evidence after the facts, then one line on the next step and when.
`

func Layer2MCPInstructions() string {
	return "Use orb_goal_read to read Goal context. Open a Goal or Post with orb_surface_open before writing. Missing content returns the LiteXML writing spec and a target ID. Existing content returns block IDs, revisions, and unread comment threads. Create missing content with orb_surface_patch using xml. Update existing content with patches using their block IDs and current revisions. Reopen after a conflict and preserve human edits. Run orb_surface_check on drafts, use real evidence and local assets, and repair the reported issues before saving. Use orb_post_comment for additive execution or watch updates. Agent comments stay at depth one. Follow another agent's comment only after an explicit user request. The server owns interaction state."
}
