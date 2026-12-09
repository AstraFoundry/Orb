package qt

import (
	"errors"
	"fmt"
	"testing"
)

func TestEqualReportsTheSentenceAndTheStep(t *testing.T) {
	f := &capture{}
	Step(f, "silence under 500 ms")
	Equal(f, "no SpeechFinal before 500 ms", 1, 0)
	const want = "no SpeechFinal before 500 ms: step silence under 500 ms: got 1, want 0"
	if f.msg != want {
		t.Fatalf("message = %q", f.msg)
	}
}

func TestEqualPassesSilently(t *testing.T) {
	f := &capture{}
	Step(f, "publish")
	Equal(f, "mode is private", 0o600, 0o600)
	if f.msg != "" {
		t.Fatalf("message = %q", f.msg)
	}
}

func TestNoErrorAndErrorIsNameTheFailure(t *testing.T) {
	f := &capture{}
	Step(f, "second lock")
	NoError(f, "first lock", errors.New("busy"))
	if f.msg != "first lock: step second lock: got busy" {
		t.Fatalf("NoError message = %q", f.msg)
	}

	f = &capture{}
	Step(f, "second lock")
	ErrorIs(f, "second lock waits", errors.New("other"), errWouldBlock)
	if f.msg != "second lock waits: step second lock: got other" {
		t.Fatalf("ErrorIs message = %q", f.msg)
	}
}

func TestNoErrorAndErrorIsPassSilently(t *testing.T) {
	f := &capture{}
	Step(f, "first lock")
	NoError(f, "first lock", nil)
	ErrorIs(f, "second lock waits", errWouldBlock, errWouldBlock)
	if f.msg != "" {
		t.Fatalf("message = %q", f.msg)
	}
}

func TestTrueNamesTheFailure(t *testing.T) {
	f := &capture{}
	Step(f, "final")
	True(f, "SpeechFinal is set", false)
	const want = "SpeechFinal is set: step final"
	if f.msg != want {
		t.Fatalf("message = %q", f.msg)
	}
}

var errWouldBlock = errors.New("would block")

type capture struct{ msg string }

func (c *capture) Helper() {}

func (c *capture) Errorf(format string, args ...any) {
	c.msg = fmt.Sprintf(format, args...)
}
