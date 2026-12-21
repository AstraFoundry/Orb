package computer

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestBrowseEvidence(t *testing.T) {
	const scope = "task"
	terms := "deepseek harness"
	field := Item{ID: 1, Role: "AXTextField", Focused: true, SearchField: true, Label: "Find"}
	p := step{Op: "type", ReviewScope: scope, UserTextMatched: true, Text: terms}
	for _, tc := range []struct {
		name string
		want bool
	}{
		{"search", true}, {"address", true}, {"homepage", true}, {"shortcut", true}, {"verified return", true},
		{"other task", false}, {"no attestation", false}, {"no scope", false}, {"pre-existing value", false},
		{"dialog", false}, {"protected", false}, {"non-browser", false}, {"ordinary text", false},
		{"ambiguous focus", false}, {"only label", false}, {"read only", false}, {"scheme", false}, {"button", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := Window{App: "com.apple.Safari", Items: []Item{field}}
			q, text, ready := p, terms, ""
			it := &w.Items[0]
			switch tc.name {
			case "address":
				it.SearchField, it.AddressBar = false, true
			case "homepage":
				it.SearchField, it.AddressBar = false, true
				q.Text, text, q.UserTextMatched = "example.org", "example.org", false
			case "shortcut":
				q = step{Op: "key", Key: "address_bar", ReviewScope: scope}
			case "verified return", "other task":
				it.Value, ready = terms, scope
				q = step{Op: "key", Key: "return", ReviewScope: scope}
				if tc.name == "other task" {
					q.ReviewScope = "other"
				}
			case "no attestation":
				q.UserTextMatched = false
			case "no scope":
				q.ReviewScope = ""
			case "pre-existing value":
				q.Op, q.Old, text = "replace", "query", terms+" extra"
			case "dialog":
				w.Dialog = true
			case "protected":
				w.NoPreview = true
			case "non-browser":
				w.App = "other"
			case "ordinary text":
				it.SearchField = false
			case "ambiguous focus":
				w.Items = append(w.Items, field)
			case "only label":
				it.SearchField, it.Label = false, "Search"
				q = step{Op: "click", Target: 1, ReviewScope: scope}
			case "read only":
				it.ReadOnly = true
			case "scheme":
				text, q.Text = "javascript:alert(0)", "javascript:alert(0)"
			case "button":
				it.Role, it.Label = "AXButton", "Search"
				q = step{Op: "click", Target: 1, ReviewScope: scope}
			}
			standing := navigationReview(w, q, Item{}, text, ready != "" && ready == q.ReviewScope)
			if standing != (tc.name == "homepage" || tc.name == "shortcut") {
				t.Fatal("changed standing policy")
			}
			if got := browserReview(w, w, q, text, ready, standing); got != tc.want {
				t.Fatalf("eligible=%v", got)
			}
		})
	}
}

func TestBrowserLinkEvidence(t *testing.T) {
	it := Item{Role: "AXLink", Label: "Project", LinkURL: "https://example.org/org/project"}
	if !it.BrowsableLink() {
		t.Fatal("ordinary document link rejected")
	}
	data, err := json.Marshal(it)
	if err != nil || strings.Contains(string(data), "example.org") {
		t.Fatal("shared private URL")
	}
	for _, raw := range []string{"", "javascript:alert(0)", "file:///tmp/a", "https://a@b.com/", "https://localhost/a", "https://example.org:22/", "https://example.org/redirect?next=/foo", "https://example.org/#action", "https://example.org/logout", "https://example.org/repo/star", "https://example.org/unsubscribe", "https://example.org/%73tar", "https://example.org/file.zip"} {
		it.LinkURL = raw
		if it.BrowsableLink() {
			t.Errorf("unverified link eligible %q", raw)
		}
	}
}

func TestBrowserLinkUsesBoundPress(t *testing.T) {
	presses := 0
	d := AUV{PressButton: func(_ context.Context, _ Window, it Item) error {
		presses++
		if it.LinkURL != "https://example.org/docs" {
			t.Fatal("link URL lost before hit test")
		}
		return errors.New("target changed")
	}}
	w := Window{App: "com.apple.Safari", ID: 1, Items: []Item{{ID: 1, Role: "AXLink", Label: "Docs", LinkURL: "https://example.org/docs"}}}
	if err := d.Invoke(t.Context(), w, step{Op: "click", Target: 1}); err == nil || err.Error() != "target changed" || presses != 1 {
		t.Fatalf("presses=%d error=%v", presses, err)
	}
}

func TestBrowserSearchFocusNeverFallsBackToCoordinates(t *testing.T) {
	field := Item{ID: 1, Role: "AXTextField", SearchField: true, Label: "Search"}
	w := Window{App: "com.apple.Safari", ID: 1, Items: []Item{field}}
	calls := 0
	d := AUV{PressButton: func(_ context.Context, _ Window, it Item) error {
		calls++
		if it != field {
			t.Fatal(it)
		}
		return ErrTargetChanged
	}}
	if err := d.Invoke(t.Context(), w, step{Op: "click", Target: 1}); !errors.Is(err, ErrTargetChanged) || calls != 1 {
		t.Fatal(err, calls)
	}
	d.PressButton = nil
	if err := d.Invoke(t.Context(), w, step{Op: "click", Target: 1}); err == nil || err.Error() != "native selection unavailable" {
		t.Fatal(err)
	}
}
