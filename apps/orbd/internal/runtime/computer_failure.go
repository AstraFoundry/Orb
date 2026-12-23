package runtime

import (
	"strings"

	"orb.local/core/protocol"
)

// Keep error for older clients. New consumers use the closed tuple, never
// extract a diagnosis or decide whether to retry by parsing the explanation.
func rejectedStep(code, detail string) map[string]any {
	f := protocol.FailureFor(code)
	if !f.Valid() {
		f = protocol.FailureFor("unconfirmed")
	}
	return map[string]any{"failure": f, "error": detail}
}

func hostRejection(status string, stop bool) map[string]any {
	code, _, _ := strings.Cut(status, ":")
	r := rejectedStep(code, status)
	f := r["failure"].(protocol.ComputerFailure)
	if stop {
		f.Recovery = "stop"
		r["failure"] = f
	} else if f.Recovery == "verify" {
		r["recovery"] = "verify"
	}
	return r
}

func stoppedRejection(code, detail string) map[string]any {
	r := rejectedStep(code, detail)
	f := r["failure"].(protocol.ComputerFailure)
	f.Recovery = "stop"
	r["failure"] = f
	return r
}
