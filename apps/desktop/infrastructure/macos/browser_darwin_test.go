package macos

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDecodePrivateLinkDestination(t *testing.T) {
	const input = `{"App":"com.apple.Safari","Title":"Results","ID":42,"Items":[
		{"id":1,"role":"AXTextField","search_field":true,"focused":true,"W":80,"H":20},
		{"id":2,"role":"AXLink","label":"Project","destination":"https://example.org/owner/project"},
		{"id":3,"role":"AXLink","label":"Account","destination":"https://example.org/account?private=1"}
	]}`
	w, err := decodeFrontControls([]byte(input))
	if err != nil || w.ID != 42 || len(w.Items) != 3 || w.Title != "Results" || !w.Items[0].SearchField || !w.Items[0].Focused || w.Items[0].W != 80 || !w.Items[1].BrowsableLink() || w.Items[2].BrowsableLink() {
		t.Fatal("native window or navigation evidence lost", err)
	}
	raw, err := json.Marshal(w.Items)
	if err != nil || strings.Contains(string(raw), "example.org") || strings.Contains(string(raw), "destination") {
		t.Fatal("URL escaped native boundary")
	}
}
