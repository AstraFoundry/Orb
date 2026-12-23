package computer

import (
	"context"
	"strings"
	"unicode/utf8"

	"orb.local/core/protocol"
)

// AUV has no trustworthy per-keystroke receipt. Like Skydive's LiveTyping,
// keep progress separate from authority to resume. Count only the UTF-8
// prefix actually visible in the same field after one reviewed invocation.
// A selection replacement must also preserve both sides of the range.
func observedPrefix(before, after Window, p protocol.ComputerStep) int {
	if before.ID == 0 || before.NoPreview || !sameSurface(before, after) || before.X != after.X || before.Y != after.Y || before.W != after.W || before.H != after.H {
		return 0
	}
	if keyboardEcho(before, after, p) {
		return len(p.Text)
	}
	old, now := focusedField(before), focusedField(after)
	if !old.Focused || !now.Focused || now.ReadOnly || now.Value == old.Value || !utf8.ValidString(now.Value) || !verifiedEdit(before, after, p.Target, now.Value) {
		return 0
	}
	review, ok := proposal(before, p)
	if !ok || (p.Op != "type" && p.Op != "replace") {
		return 0
	}
	expected, value := review.Detail, now.Value
	if field, span := TextSpan(before, p); span {
		left, right, _ := strings.Cut(field.Value, p.Old)
		if len(value) < len(left)+len(right) || !strings.HasPrefix(value, left) || !strings.HasSuffix(value, right) {
			return 0
		}
		expected, value = p.Text, value[len(left):len(value)-len(right)]
	}
	if value == "" || !strings.HasPrefix(expected, value) {
		return 0
	}
	return len(value)
}

// A missing receipt never grants a new frame. Cancellation, takeover and
// changes to the lease end this check without a compensating write.
func (s *Session) editFailure(ctx context.Context, session context.Context, before, after Window, p protocol.ComputerStep, epoch, lease uint64, status string) Result {
	result := Result{Status: status}
	current := func() bool {
		if session.Err() != nil || ctx.Err() != nil || s.InputChanged() || s.revision() != epoch || before.NoPreview {
			return false
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.ctx == session && s.sharingLease() == lease
	}
	if !current() {
		return result
	}
	if after.ID == 0 {
		var err error
		after, err = s.Driver.Read(ctx)
		if err != nil {
			return result
		}
	}
	if !current() || s.Front != nil && !s.Front(ctx, after) || !current() {
		return result
	}
	if n := observedPrefix(before, after, p); n > 0 {
		result.ObservedBytes = n
		result.Surface, result.App = after.ID, after.App
		result.Diagnostic = "partial_edit"
		review, _ := proposal(before, p)
		if review.Detail == focusedField(after).Value || keyboardEcho(before, after, p) {
			result.Diagnostic = "value_observed"
		}
	}
	return result
}

// Report the failed protocol condition without disclosing any field value or
// prescribing a particular recovery. The frame has already been consumed.
func invalidEdit(w Window, p protocol.ComputerStep) Result {
	field := focusedField(w)
	switch {
	case !field.Focused || p.Target < 0 || p.Target > len(w.Items) || p.Target > 0 && !w.Items[p.Target-1].Focused:
		return Result{Status: "invalid_step: the target is not the focused field. No text entered."}
	case p.Op == "type" && field.keyboardReady(w) && protocol.TextUnits(field.keyboardLine+p.Text) > 1024:
		return Result{Status: "invalid_step: the resulting line exceeds the visible text limit. No text entered."}
	case field.ReadOnly:
		return Result{Status: "invalid_step: the focused control is read-only for this operation. No text entered."}
	case field.Truncated:
		return Result{Status: "invalid_step: the complete field value is unavailable. No text entered."}
	case p.Op == "replace" && field.InsertOnly:
		return Result{Status: "invalid_step: the field supports insertion only. No text entered."}
	case p.Op == "replace" && !uniqueMatch(field.Value, p.Old):
		return Result{Status: "invalid_step: the old text does not identify exactly one range. No text entered."}
	case p.Op == "type" && field.Value != "":
		return Result{Status: "invalid_step: the focused field already contains text. No text entered."}
	default:
		return Result{Status: "invalid_step: this edit is incompatible with the focused control. No text entered."}
	}
}
