package runtime

import "testing"

func TestAnnotationOutcome(t *testing.T) {
	for _, tc := range []struct{ args, receipt, op, status string }{
		{`{"op":"ink"}`, `{"status":"ink_delta"}`, "", ""},
		{`{"op":"ink"}`, `{"status":"ink_ready","id":"private"}`, "ink", "ink_ready"},
		{`{"op":"clear"}`, `{"status":"cleared"}`, "clear", "cleared"},
		{`{"op":"object","subject":"private"}`, `{"status":"highlighted"}`, "object", "highlighted"},
		{`{"op":"text"}`, `{"status":"private"}`, "text", "unconfirmed"},
		{`{"op":"private"}`, `{"status":"highlighted"}`, "unknown", "unconfirmed"},
		{`{"op":"window"}`, `{"status":"highlighted"`, "window", "unconfirmed"},
	} {
		if op, status := annotationOutcome(tc.args, tc.receipt, true); op != tc.op || status != tc.status {
			t.Errorf("unexpected outcome %q %q", op, status)
		}
	}
}
