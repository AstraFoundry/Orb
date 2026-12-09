package catalog

import (
	"fmt"
	"testing"
)

func TestBindSkipsACaseThatIsNotReady(t *testing.T) {
	reset()
	c := legalCase("hearing.enders")
	c.Status = Design
	Register(c)

	f := &fakeT{}
	Bind(f, "hearing.enders")
	f.finish()
	if !f.skipped {
		t.Fatal("design case was not skipped")
	}
	if f.msg != "" {
		t.Fatalf("message = %q", f.msg)
	}
}

func TestBindSkipsLiveWithoutOrbIT(t *testing.T) {
	t.Setenv("ORB_IT", "")
	reset()
	c := legalCase("hearing.enders")
	c.Tags = []Tag{Hearing, Live}
	Register(c)

	f := &fakeT{}
	Bind(f, "hearing.enders")
	f.finish()
	if !f.skipped {
		t.Fatal("live case ran without ORB_IT=1")
	}
}

func TestBindRunsLiveWhenOrbITIsSet(t *testing.T) {
	t.Setenv("ORB_IT", "1")
	reset()
	c := legalCase("hearing.enders")
	c.Tags = []Tag{Hearing, Live}
	Register(c)

	f := &fakeT{}
	Bind(f, "hearing.enders")
	f.finish()
	if f.skipped {
		t.Fatal("live case skipped with ORB_IT=1")
	}
	if f.msg == "" {
		t.Fatal("live case with no step passed")
	}
}

func TestBindFailsWhenNoStepWasTaken(t *testing.T) {
	reset()
	Register(legalCase("hearing.enders"))

	f := &fakeT{}
	Bind(f, "hearing.enders")
	f.finish()
	if f.msg != "qta case hearing.enders took no step" {
		t.Fatalf("message = %q", f.msg)
	}
}

func TestBindFatalsWhenTheCaseIsMissing(t *testing.T) {
	reset()
	f := &fakeT{}
	Bind(f, "hearing.missing")
	if f.msg != "qta case hearing.missing is not registered" {
		t.Fatalf("message = %q", f.msg)
	}
}

type fakeT struct {
	msg      string
	skipped  bool
	cleanups []func()
}

func (f *fakeT) Helper() {}

func (f *fakeT) Errorf(format string, args ...any) {
	f.msg = fmt.Sprintf(format, args...)
}

func (f *fakeT) Fatalf(format string, args ...any) {
	f.msg = fmt.Sprintf(format, args...)
}

func (f *fakeT) Skipf(string, ...any) { f.skipped = true }

func (f *fakeT) Cleanup(fn func()) { f.cleanups = append(f.cleanups, fn) }

func (f *fakeT) finish() {
	for i := len(f.cleanups) - 1; i >= 0; i-- {
		f.cleanups[i]()
	}
}
