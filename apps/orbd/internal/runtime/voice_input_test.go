package runtime

import "testing"

func TestDraftInterruptPrecedesImmediateCorrection(t *testing.T) {
	e := &engine{input: make(chan voiceInput, 16)}
	for range cap(e.input) {
		e.Say("stale")
	}
	e.Interrupt()
	e.Say("first revision")
	e.Interrupt()
	e.Interrupt()
	e.Say("final revision")
	e.Say("follow up")
	for _, want := range []voiceInput{{interrupt: true}, {text: "final revision"}, {text: "follow up"}} {
		select {
		case got := <-e.input:
			if got != want {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		default:
			t.Fatal("lost input")
		}
	}
	if len(e.input) != 0 {
		t.Fatal("late interrupt or stale text")
	}
}
