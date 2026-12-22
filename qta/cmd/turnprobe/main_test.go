//go:build orbqta

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestProbe(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		fail       bool
	}{
		{"conversation", `{"kind":"user","text":"Hello"}
{"kind":"model","text":"{\"mode\":\"conversation\"}"}
{"kind":"model","text":"Hi."}`, false},
		{"truncated", `{"kind":"user","text":"hello"}`, true},
		{"missing desktop receipt", `{"kind":"user","text":"Open Firefox."}
{"kind":"model","call":"select_context","args":{"mode":"launch","activate_app":"Firefox"}}`, true},
		{"unrequested", `{"kind":"receipt","args":{"status":"highlighted"}}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second*3)
			defer cancel()
			var out bytes.Buffer
			err := run(ctx, strings.NewReader(tc.body), &out)
			if (err != nil) != tc.fail {
				t.Fatal(err)
			}
			if tc.fail {
				return
			}
			dec := json.NewDecoder(&out)
			for _, kind := range []string{"model", "model", "text", "done"} {
				var event input
				if dec.Decode(&event) != nil || event.Kind != kind || kind == "text" && event.Text != "Hi." {
					t.Fatal(kind, event)
				}
			}
		})
	}
}

func TestProbeDesktopBinding(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var out bytes.Buffer
	err := run(ctx, strings.NewReader(`{"kind":"user","text":"Find a route in Firefox."}
{"kind":"model","call":"select_context","args":{"mode":"control","activate_app":"Firefox"}}
{"kind":"receipt","args":{"error":"declined_or_expired"}}`), &out)
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(&out)
	var proposal struct {
		Tool         string
		RequestedApp string `json:"requested_app"`
		ContinueApp  bool   `json:"continue_app"`
		Args         struct{ Op string }
	}
	if dec.Decode(&input{}) != nil || dec.Decode(&proposal) != nil || proposal.Tool != "computer_step" ||
		proposal.Args.Op != "open_app" || proposal.RequestedApp != "Firefox" || !proposal.ContinueApp {
		t.Fatalf("lost browser binding: %+v", proposal)
	}
}
