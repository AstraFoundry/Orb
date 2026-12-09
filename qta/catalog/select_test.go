package catalog

import (
	"reflect"
	"testing"
	"time"
)

func TestSelectReadyHermeticWhenNoTags(t *testing.T) {
	ready := legalCase("hearing.enders")
	design := legalCase("hearing.draft")
	design.Status = Design
	live := legalCase("speech.barge")
	live.Tags = []Tag{Speech, Live}
	models := legalCase("models.kokoro")
	models.Tags = []Tag{Models, Hermetic}

	got := Select([]Case{ready, design, live, models}, nil)
	want := []string{"hearing.enders", "models.kokoro"}
	if ids(got) == nil || !reflect.DeepEqual(ids(got), want) {
		t.Fatalf("selected %v, want %v", ids(got), want)
	}
}

func TestSelectRequiresEveryTag(t *testing.T) {
	hearing := legalCase("hearing.enders")
	liveHearing := legalCase("hearing.live")
	liveHearing.Tags = []Tag{Hearing, Live}
	models := legalCase("models.kokoro")
	models.Tags = []Tag{Models, Hermetic}

	got := Select([]Case{hearing, liveHearing, models}, []Tag{Hearing, Live})
	want := []string{"hearing.live"}
	if !reflect.DeepEqual(ids(got), want) {
		t.Fatalf("selected %v, want %v", ids(got), want)
	}
}

func TestTestCommandUsesOrbqtaAndTheSumOfMinutes(t *testing.T) {
	a := legalCase("hearing.enders")
	b := legalCase("hearing.onset")
	b.Test = "TestHypothesisBeforeOnset"
	b.TimeoutMin = 2

	cmds := TestCommands([]Case{a, b})
	if len(cmds) != 1 {
		t.Fatalf("commands = %d, want 1", len(cmds))
	}
	got := cmds[0].Args
	want := []string{
		"go", "test", "-tags", "orbqta", "-count=1", "-timeout", "3m0s",
		"-run", "^(TestChineseSentenceEnders|TestHypothesisBeforeOnset)$",
		"./cases/hearing/",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("args = %#v, want %#v", got, want)
	}
	if cmds[0].Timeout != 3*time.Minute {
		t.Fatalf("timeout = %s", cmds[0].Timeout)
	}
}

func TestTestCommandTimeoutIsAtLeastOneMinute(t *testing.T) {
	c := legalCase("hearing.enders")
	c.TimeoutMin = 0
	// A selected case still gets a one-minute floor even if its own minutes are empty.
	// Selection normally rejects this shape; the command floor is independent.
	cmds := TestCommands([]Case{c})
	if cmds[0].Args[6] != "1m0s" {
		t.Fatalf("timeout arg = %s", cmds[0].Args[6])
	}
}

func ids(cases []Case) []string {
	if len(cases) == 0 {
		return nil
	}
	out := make([]string, len(cases))
	for i, c := range cases {
		out[i] = c.ID
	}
	return out
}
