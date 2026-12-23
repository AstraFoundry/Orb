package realtime

import (
	"strings"
	"unicode/utf8"
)

// DesktopConstraints carries the selector's current-turn restrictions and
// evidence. Like Qwen Live Harness's scoped tools, operation selection is
// separate from host review. A span never grants permission or carries
// forward an approval. Empty evidence leaves the associated action unrequested.
type DesktopConstraints struct {
	GuidanceOnly   bool   `json:"guidance_only,omitempty"`
	InspectionOnly bool   `json:"inspection_only,omitempty"`
	NoTextEntry    bool   `json:"no_text_entry,omitempty"`
	KeyboardOnly   bool   `json:"keyboard_only,omitempty"`
	Save           string `json:"save,omitempty"`
	Snapshot       string `json:"snapshot,omitempty"`
	Recording      string `json:"recording,omitempty"`
}

func (d DesktopConstraints) Empty() bool { return d == (DesktopConstraints{}) }

// Valid checks structural consistency and provenance without interpreting
// the current words. Never accept earlier dialogue or a tool result as proof.
func (d DesktopConstraints) Valid(text string) bool {
	if (d.GuidanceOnly || d.InspectionOnly) && (d.Save != "" || d.Snapshot != "" || d.Recording != "") ||
		d.KeyboardOnly && (d.Snapshot != "" || d.Recording != "") {
		return false
	}
	for _, span := range []string{d.Save, d.Snapshot, d.Recording} {
		if span != "" && !validSpan(text, span) {
			return false
		}
	}
	return true
}

func validSpan(text, span string) bool {
	return strings.TrimSpace(span) != "" && utf8.ValidString(span) && utf8.RuneCountInString(span) <= 256 && strings.Contains(text, span)
}

func (d DesktopConstraints) Capture() CaptureRequest {
	return CaptureRequest{snapshot: d.Snapshot != "", recording: d.Recording != ""}
}

// GuidanceOperation is shared by the cascade schema and the tool handler.
// The handler enforces it even when the provider ignores the schema.
func GuidanceOperation(op string) bool {
	switch op {
	case "observe", "prime", "ink", "highlight", "circle", "arrow", "note", "clear", "stop":
		return true
	}
	return false
}

// CaptureRequest filters file-creating operations before local review.
// Only current user evidence may set it. A matching span never approves a
// capture, and an ordinary observation never requires a file.
type CaptureRequest struct {
	snapshot, recording bool
}

func (c CaptureRequest) Matches(op string) bool {
	switch op {
	case "snapshot":
		return c.snapshot
	case "record":
		return c.recording
	}
	return true
}

// EntersText is the protocol boundary for text insertion and replacement.
// Navigation and marking have separate permissions.
func EntersText(op string) bool { return op == "type" || op == "replace" }

func KeyboardOperation(op string) bool {
	switch op {
	case "observe", "prime", "key", "stop":
		return true
	}
	return false
}
