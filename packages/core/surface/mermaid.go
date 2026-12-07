package surface

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

var mermaidDirective = regexp.MustCompile(`(?mi)^\s*(?:%%\{|---\s*$|click\s|link\s)`)
var unfinishedEdge = regexp.MustCompile(`(?:--[-.>]*|==[=>]*|\.-?[.>]+)$`)

// Validate only the portable diagram subset rendered by the surface. Check
// headers, balanced groups and quoted/bracketed labels before rendering.
func validateMermaid(value string) error {
	lines := strings.Split(strings.TrimSpace(value), "\n")
	header := strings.Fields(lines[0])
	if len(header) == 0 || !slices.Contains(strings.Fields("flowchart graph sequenceDiagram classDiagram stateDiagram stateDiagram-v2 erDiagram gantt pie journey gitGraph mindmap timeline"), header[0]) ||
		mermaidDirective.MatchString(value) {
		return fmt.Errorf("Use a supported Mermaid diagram without configuration or click directives.")
	}
	flowchart := header[0] == "flowchart" || header[0] == "graph"
	if flowchart {
		if len(header) != 2 || !slices.Contains(strings.Fields("TB TD BT RL LR"), header[1]) {
			return fmt.Errorf("Declare a valid Mermaid flowchart direction.")
		}
	}
	var depth int
	hasContent := false
	for _, line := range lines[1:] {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		hasContent = true
		fields := strings.Fields(line)
		switch {
		case flowchart && fields[0] == "subgraph":
			depth++
		case header[0] == "sequenceDiagram" && slices.Contains(strings.Fields("loop alt opt par critical break rect"), fields[0]):
			depth++
		case line == "end":
			depth--
		}
		if depth < 0 || !balancedMermaidLabels(line) {
			return fmt.Errorf("Close unmatched Mermaid groups and labels.")
		}
		if flowchart && unfinishedEdge.MatchString(line) {
			return fmt.Errorf("Finish each Mermaid flowchart edge with a target node.")
		}
	}
	if !hasContent || depth != 0 {
		return fmt.Errorf("Include a Mermaid diagram body and close all groups.")
	}
	return nil
}

func balancedMermaidLabels(line string) bool {
	var stack []rune
	quoted, escaped := false, false
	for _, r := range line {
		switch {
		case escaped:
			escaped = false
		case quoted && r == '\\':
			escaped = true
		case r == '"':
			quoted = !quoted
		case quoted:
		case r == '[' || r == '(':
			stack = append(stack, r)
		case r == ']' || r == ')':
			if len(stack) == 0 || (r == ']' && stack[len(stack)-1] != '[') || (r == ')' && stack[len(stack)-1] != '(') {
				return false
			}
			stack = stack[:len(stack)-1]
		}
	}
	return !quoted && len(stack) == 0
}
