package runtime

import (
	"testing"

	"orb.local/core/domain"
)

func TestReplyLinksBecomeReferences(t *testing.T) {
	e := &engine{}
	refs := e.linkedRefs("Opened [the study](orb://goal/gNEW) and wrote orb://post/p-1. Again orb://goal/gNEW")
	got := withRefs(nil, refs)
	if len(got) != 2 || got[0].Ref != "goal:gNEW" || got[1].Ref != "post:p-1" || got[0].Kind != domain.ActionReferenced {
		t.Fatalf("refs = %+v", got)
	}
	if again := withRefs(got, refs); len(again) != 2 {
		t.Fatalf("a reference was recorded twice: %+v", again)
	}
}
