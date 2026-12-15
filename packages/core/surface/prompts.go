package surface

import "fmt"

func Layer0RoutingPrompt() string {
	return "Choose useful visuals. Assign one worker per view. Use tables for comparisons, charts for measurements, Mermaid for flows, diffs for changes, interactive HTML for exploring scenarios. Keep evolving work and deliverables on the owning Goal. Reply to one-off requests in the conversation. Verify saved results. Keep simple answers and routine progress out of the Feed."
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
Use headline, why, takeaways containing li, section title, p, ul/ol containing li, table containing tr and th/td, codeblock lang, mermaid, chart, diff, img, dynamic, widget plugin and name, alert type, details summary/open, steps containing step title, ask containing option, and evidence or ref. Inline tags are b, i, u, s, code, a href (HTTP/HTTPS or fragment), and br. Escape XML text and quote attributes.
Choose the simplest useful view without waiting for a request. Compare alternatives in a table, show dependencies with Mermaid, plot measured trends, and use dynamic HTML when changing inputs helps a decision. Keep labels in the user's language. Do not add decorative widgets.
Table example: <table><tr><th>Plan</th><th>Price</th></tr><tr><td>Basic</td><td>$5</td></tr></table>
Chart example: <chart>{"version":1,"type":"line","x":"run","series":[{"key":"ms"}],"data":[{"run":"A","ms":24},{"run":"B","ms":17}]}</chart>
Interaction example for workers with orb_surface_asset: on an existing document send block_id and title to publish directly. Otherwise stage HTML such as <label>Units <input type="range" min="1" max="10" value="2" oninput="this.nextElementSibling.value=this.value*5"><output>10</output></label> then use <dynamic id="cost" src="assets/RETURNED.html" title="Cost by quantity"/> with the returned src. Use actual inputs and units. Fit the main controls and result in a responsive 360px-high frame. Label controls, show defaults and update on input. Use system fonts, support dark mode and keyboard use. Keep HTML compact. Never copy example data into results.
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

// WidgetLine is one plugin widget that is on, for the writing spec.
type WidgetLine struct {
	Plugin string
	Name   string
	Title  string
}

// WritingSpecWithWidgets appends one line per widget that is on, so a
// worker knows it can place that widget (ui-contract §4). An empty list
// leaves the spec unchanged.
func WritingSpecWithWidgets(spec string, widgets []WidgetLine) string {
	if len(widgets) == 0 {
		return spec
	}
	b := spec + "\nWidgets that are on. Place one with <widget plugin=\"…\" name=\"…\">{…}</widget> when it helps:\n"
	for _, widget := range widgets {
		title := widget.Title
		if title == "" {
			title = widget.Name
		}
		b += fmt.Sprintf("- %s (%s/%s)\n", title, widget.Plugin, widget.Name)
	}
	return b
}

func Layer2MCPInstructions() string {
	return "Choose useful visuals proactively. Use orb_goal_read to read Goal context. Open the owning Goal with orb_surface_open before writing. Posts are reader articles and cannot receive work results. Missing content returns the LiteXML writing spec and a target ID. For existing content pass writing_spec=true for examples. Existing content returns block IDs, revisions, and unread comment threads. Create missing content with orb_surface_patch using xml. Update existing content with patches using their block IDs and current revisions. To add a view, pass append as an array of XML block strings with unique stable ids. For an existing document publish a new interactive view directly with orb_surface_asset (kind, id, block_id, title, html). Otherwise omit block_id to stage HTML and reference the returned src in dynamic. Reopen after a conflict and preserve human edits. Run orb_surface_check on complete new drafts, use real evidence and local assets, and repair the reported issues before saving. Use orb_post_comment with kind=goal and optional card_id for execution or watch discussions. Agent comments stay at depth one. Follow another agent's comment only after an explicit user request. The server owns interaction state."
}
