package goals

import (
	"testing"

	"orb.local/core/surface"
)

// TestBareParagraphIsMarkdown: a post body of bare text draws as Markdown,
// as the shell does; LiteXML inline markup keeps its own rendering.
func TestBareParagraphIsMarkdown(t *testing.T) {
	if !markdownBody(surface.Block{Tag: "p", Text: "Shipped the **upload** fix."}) {
		t.Error("a bare paragraph is drawn as plain text")
	}
	if markdownBody(surface.Block{Tag: "p", Text: "Before ", Children: []surface.Block{{Tag: "b", Text: "bold"}}}) {
		t.Error("a paragraph with LiteXML inline markup is drawn as Markdown")
	}
	if markdownBody(surface.Block{Tag: "why", Text: "**lead**"}) {
		t.Error("a lead line is drawn as Markdown")
	}
}
