package protocol

// ComputerFailure is a public observation about one attempted action. It
// conveys no authority. The desktop host remains responsible for approval,
// frame ownership and verifying the effect of any dispatched input.
type ComputerFailure struct {
	Code     string `json:"code"`
	Delivery string `json:"delivery"`
	Recovery string `json:"recovery"`
}

// FailureFor describes only protocol facts. In particular, an earlier click
// cannot supply delivery evidence for a later edit. Unknown host diagnostics
// are never copied into telemetry, the reply reviewer or subsequent turns.
func FailureFor(code string) ComputerFailure {
	f := ComputerFailure{Code: code, Delivery: "not_sent", Recovery: "stop"}
	switch code {
	case "read_only", "focus_required", "selection_active", "insert_only", "replacement_required", "invalid_span", "invalid_key", "target_mismatch", "picture_required", "dialog_active", "repeat_blocked", "missing_operation", "invalid_target":
		f.Recovery = "replan"
	case "observation_required", "stale_context", "invalid_step", "no_match":
		f.Recovery = "observe"
	case "delivery_unknown", "edit_not_verified", "toggle_unverified", "selection_unverified", "pane_unverified", "window_changed_after_input":
		f.Delivery, f.Recovery = "unknown", "verify"
	case "capture_failed", "undo_unverified", "interrupted", "unconfirmed":
		f.Delivery = "unknown"
	case "submission_unverified", "declined_or_expired", "no_accessible_window", "own_window", "off", "invalid_step_limit", "repeated_input_limit", "button_unverified", "scope_restricted", "capture_not_requested", "save_not_requested", "capture_unavailable", "user_takeover_or_screen_changed", "manual_input", "target_unverified", "window_not_ready", "view_changed", "unexpected_app", "screen_changed", "app_unverified", "app_not_found", "unrequested_app", "stopped", "unsupported", "already_submitted", "restored":
	default:
		return ComputerFailure{}
	}
	return f
}

func (f ComputerFailure) Valid() bool {
	if f.Code == "" {
		return false
	}
	want := FailureFor(f.Code)
	// Loss of the original binding can always narrow recovery to a stop.
	if f.Recovery == "stop" {
		want.Recovery = "stop"
	}
	return f == want
}
