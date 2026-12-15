package goals

import (
	"testing"

	"orb.local/desktop/ui/shared/runtime"
)

// TestDraftsStayWhereWritten checks that an unsent draft stays with its post
// or goal and thread instead of following the composer elsewhere.
func TestDraftsStayWhereWritten(t *testing.T) {
	a, b := runtime.PostTarget("a"), runtime.GoalTarget("b")
	var st State
	st.syncDraft(a)
	st.Draft = "new comment on a"

	st.ReplyTo = "t1"
	st.syncDraft(a)
	if st.Draft != "" {
		t.Fatalf("reply to t1 starts with %q", st.Draft)
	}
	st.Draft = "reply on t1"

	st.ReplyTo = "t2"
	st.syncDraft(a)
	if st.Draft != "" || !st.drafted(a, "t1") || !st.drafted(a, "") {
		t.Fatalf("t2 has %q; t1 drafted %v; new drafted %v", st.Draft, st.drafted(a, "t1"), st.drafted(a, ""))
	}

	st.ReplyTo = "t1"
	st.syncDraft(a)
	if st.Draft != "reply on t1" {
		t.Fatalf("back on t1: %q", st.Draft)
	}

	st.syncDraft(b)
	if st.Draft != "" || st.ReplyTo != "" || !st.hasDrafts(a) || st.hasDrafts(b) {
		t.Fatalf("on b: draft %q reply %q", st.Draft, st.ReplyTo)
	}

	st.syncDraft(a)
	if st.ReplyTo != "t1" || st.Draft != "reply on t1" {
		t.Fatalf("back on a: reply %q draft %q", st.ReplyTo, st.Draft)
	}

	// Sending clears the thread's draft and leaves the others.
	st.Draft, st.ReplyTo = "", ""
	st.syncDraft(a)
	if st.Draft != "new comment on a" || st.drafted(a, "t1") {
		t.Fatalf("after send: draft %q, t1 drafted %v", st.Draft, st.drafted(a, "t1"))
	}
}
