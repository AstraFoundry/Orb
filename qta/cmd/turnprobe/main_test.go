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
