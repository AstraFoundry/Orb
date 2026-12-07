package proactive

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"orb.local/core/domain"
)

type lookoutSourceFunc func(context.Context) ([]LookoutObservation, error)

func (f lookoutSourceFunc) Inspect(ctx context.Context) ([]LookoutObservation, error) {
	return f(ctx)
}

func lookoutObservation() LookoutObservation {
	return LookoutObservation{
		TopicKey: "task:checks", GoalID: "release", Title: "Review the failed checks",
		Summary: "Release checks failed.", Why: "The release is still active.",
		Evidence: []domain.EvidenceRef{{SessionID: "session", EntryStart: 4, EntryEnd: 5}},
	}
}

func TestLookoutDisabledSkipsInspection(t *testing.T) {
	lookout, err := NewLookout(LookoutConfig{
		Enabled: func() bool { return false },
		Source: lookoutSourceFunc(func(context.Context) ([]LookoutObservation, error) {
			t.Fatal("disabled lookout inspected its source")
			return nil, nil
		}),
		Emit: func(context.Context, LookoutIdea) error {
			t.Fatal("disabled lookout emitted an idea")
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := lookout.RunOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestLookoutValidatesEveryEvidenceRef(t *testing.T) {
	invalid := []func(*LookoutObservation){
		func(o *LookoutObservation) { o.TopicKey = "" },
		func(o *LookoutObservation) { o.Title = "" },
		func(o *LookoutObservation) { o.Summary = "" },
		func(o *LookoutObservation) { o.Why = " " },
		func(o *LookoutObservation) { o.Evidence = nil },
		func(o *LookoutObservation) { o.Evidence = append(o.Evidence, domain.EvidenceRef{}) },
		func(o *LookoutObservation) { o.Evidence[0].SessionID = "session " },
		func(o *LookoutObservation) { o.Evidence[0].EntryStart = -1 },
		func(o *LookoutObservation) { o.Evidence[0].EntryEnd = 3 },
	}
	var observations []LookoutObservation
	for _, invalidate := range invalid {
		observation := lookoutObservation()
		invalidate(&observation)
		observations = append(observations, observation)
	}
	valid := lookoutObservation()
	valid.Evidence[0].EntryStart, valid.Evidence[0].EntryEnd = 0, 0
	observations = append(observations, valid)
	var ideas []LookoutIdea
	var reported []error
	lookout, err := NewLookout(LookoutConfig{
		Source: lookoutSourceFunc(func(context.Context) ([]LookoutObservation, error) { return observations, nil }),
		Emit: func(_ context.Context, idea LookoutIdea) error {
			ideas = append(ideas, idea)
			return nil
		},
		OnError: func(err error) { reported = append(reported, err) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := lookout.RunOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(reported) != len(invalid) || len(ideas) != 1 || ideas[0].Evidence[0].EntryEnd != 0 {
		t.Fatalf("validation reported %d errors and emitted %+v", len(reported), ideas)
	}
}

func TestLookoutCooldownAndStableID(t *testing.T) {
	initial := time.Date(2026, time.December, 7, 9, 0, 0, 0, time.UTC)
	now := initial
	observation := lookoutObservation()
	var ideas []LookoutIdea
	lookout, err := NewLookout(LookoutConfig{
		Source: lookoutSourceFunc(func(context.Context) ([]LookoutObservation, error) {
			return []LookoutObservation{observation, observation}, nil
		}),
		Emit: func(_ context.Context, idea LookoutIdea) error {
			ideas = append(ideas, idea)
			return nil
		},
		Now: func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	run := func(expected int) {
		t.Helper()
		if err := lookout.RunOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
		if len(ideas) != expected {
			t.Fatalf("emitted %d ideas, want %d", len(ideas), expected)
		}
	}
	run(1)
	now = initial.Add(2*time.Hour - time.Nanosecond)
	run(1)
	observation.Fingerprint = "changed"
	run(2)
	observation.Fingerprint = ""
	now = initial.Add(2 * time.Hour)
	run(3)
	if ideas[0].ID == "" || ideas[0].ID != ideas[2].ID || ideas[0].ID == ideas[1].ID {
		t.Fatalf("unexpected idea IDs: %q, %q, %q", ideas[0].ID, ideas[1].ID, ideas[2].ID)
	}
	if first := ideas[0]; first.Kind != domain.PostIdea || first.Rank != domain.FeedQuiet || !first.ObservedAt.Equal(initial) ||
		first.GoalID != observation.GoalID || first.Title != observation.Title || first.Summary != observation.Summary || first.Why != observation.Why {
		t.Fatalf("unexpected idea: %+v", first)
	}
}

func TestLookoutRetriesFailedEmission(t *testing.T) {
	failed := errors.New("composer unavailable")
	observation := lookoutObservation()
	var ids []string
	lookout, err := NewLookout(LookoutConfig{
		Source: lookoutSourceFunc(func(context.Context) ([]LookoutObservation, error) {
			return []LookoutObservation{observation}, nil
		}),
		Emit: func(_ context.Context, idea LookoutIdea) error {
			ids = append(ids, idea.ID)
			if len(ids) == 1 {
				return failed
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := lookout.RunOnce(t.Context()); !errors.Is(err, failed) {
		t.Fatalf("RunOnce error = %v, want %v", err, failed)
	}
	for range 2 {
		if err := lookout.RunOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if len(ids) != 2 || ids[0] != ids[1] {
		t.Fatalf("expected one retry with the original ID, got %v", ids)
	}
}

func TestLookoutEmitterReceivesCopyOfEvidence(t *testing.T) {
	observation := lookoutObservation()
	observation.Evidence[0].FilePaths = []string{"checks.log"}
	lookout, err := NewLookout(LookoutConfig{
		Source: lookoutSourceFunc(func(context.Context) ([]LookoutObservation, error) {
			return []LookoutObservation{observation}, nil
		}),
		Emit: func(_ context.Context, idea LookoutIdea) error {
			idea.Evidence[0].SessionID = "other"
			idea.Evidence[0].FilePaths[0] = "other.log"
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := lookout.RunOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if ref := observation.Evidence[0]; ref.SessionID != "session" || ref.FilePaths[0] != "checks.log" {
		t.Fatalf("emitter changed the source evidence: %+v", ref)
	}
}

func TestLookoutRunTicksUntilCanceled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var inspected int
		lookout, err := NewLookout(LookoutConfig{
			Source: lookoutSourceFunc(func(context.Context) ([]LookoutObservation, error) {
				inspected++
				return nil, nil
			}),
			Emit: func(context.Context, LookoutIdea) error { return nil },
		})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 31*time.Minute)
		defer cancel()
		lookout.Run(ctx)
		if inspected != 2 {
			t.Fatalf("inspected %d times in 31 minutes, want 2", inspected)
		}
	})
}
