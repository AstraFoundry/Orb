package protocol

import "testing"

func TestComputerFailureRejectsUntrustedOrContradictoryEvidence(t *testing.T) {
	for _, f := range []ComputerFailure{{}, {"private label", "not_sent", "stop"}, {"delivery_unknown", "not_sent", "replan"}, {"read_only", "unknown", "verify"}, {"declined_or_expired", "not_sent", "observe"}, {"manual_input", "not_sent", "replan"}} {
		if f.Valid() {
			t.Fatalf("accepted invalid evidence: %#v", f)
		}
	}
	for _, code := range []string{"read_only", "declined_or_expired", "delivery_unknown", "edit_not_verified", "stale_context", "target_mismatch", "focus_required", "unconfirmed"} {
		f := FailureFor(code)
		if !f.Valid() {
			t.Fatal(code)
		}
		f.Recovery = "stop"
		if !f.Valid() {
			t.Fatal(code)
		}
	}
}
