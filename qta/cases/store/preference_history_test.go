package store

import (
	"fmt"
	"strings"
	"testing"

	"orb.local/core/memory"
	disk "orb.local/orbd/infrastructure/memory"
	"orb.local/qta/catalog"
	"orb.local/qta/qt"
)

// Scene: A user opens a new session each day in two separate libraries.
// Goal: Corrections, omissions and deletion survive a growing preference file.
// Flow:
// 1. Reopen the library for fourteen daily entries. Expected: both consumers see the latest entry and only focused retrieval includes passive facts.
// 2. Correct the forecast unit and reject a stale write. Expected: the old value stays absent across restart.
// 3. Switch to work and back, then forget the unit. Expected: no leakage across libraries or resurrection after a restart.
// Value: A saved preference must still reach the next session after the context budget fills.
func TestPreferenceHistory(t *testing.T) {
	catalog.Bind(t, "store.preference-history")
	qt.Step(t, "Reopen the library for fourteen daily entries.")
	dir, ctx := t.TempDir(), t.Context()
	open := func() memory.Service {
		d, err := disk.Open(dir)
		qt.NoError(t, "reopen memory", err)
		if err != nil {
			t.FailNow()
		}
		return memory.Service{Store: d}
	}
	s := open()
	qt.NoError(t, "create work library", s.Store.Create(ctx, memory.Library{ID: "work", Name: "Work"}))
	qt.NoError(t, "record passive observation", s.Apply(ctx, "", memory.Change{Scope: memory.Facts, Append: "Observatory code is Zephyr."}))
	check := func(want, avoid string) {
		t.Helper()
		s := open()
		voice, err := s.Preferences(ctx, "")
		qt.NoError(t, "read speech context", err)
		main, err := s.Retrieve(ctx, "forecast")
		qt.NoError(t, "read main context", err)
		for name, got := range map[string]string{"voice": voice, "main": main} {
			qt.True(t, name+" contains "+want, strings.Contains(got, want))
			qt.True(t, name+" omits stale or unrelated content", !strings.Contains(got, avoid) && !strings.Contains(got, "Zephyr"))
		}
	}
	for day := 1; day <= 14; day++ {
		key := fmt.Sprintf("Day %02d", day)
		entry := key + " report: Include the station name, collection time, estimated accuracy, sensor model, calibration date, quality checks, anomaly count, and an explanation for every missing observation."
		qt.NoError(t, "save "+key, open().Apply(ctx, "", memory.Change{Scope: memory.User, Append: entry}))
		check(key, "absent")
	}
	main, err := open().Retrieve(ctx, "observatory")
	qt.NoError(t, "retrieve matching fact", err)
	qt.True(t, "focused recall", strings.Contains(main, "Zephyr"))
	qt.Step(t, "Correct the forecast unit and reject a stale write.")
	const old = "Use Celsius for forecasts."
	const next = "Use Fahrenheit for forecasts."
	qt.NoError(t, "set forecast unit", open().Apply(ctx, "", memory.Change{Scope: memory.User, Append: old}))
	before, err := open().Read(ctx, "")
	qt.NoError(t, "load revision", err)
	if len(before) == 0 {
		t.FailNow()
	}
	edit := func(from, to string) memory.Change {
		return memory.Change{Scope: memory.User, Edits: []memory.Edit{{Old: from, New: to}}}
	}
	qt.NoError(t, "correct unit", open().Apply(ctx, "", edit(old, next)))
	qt.ErrorIs(t, "reject stale append", open().Apply(ctx, "", memory.Change{Scope: memory.User, Append: old, Revision: before[0].Revision}), memory.ErrStale)
	check(next, old)
	qt.Step(t, "Switch to work and back, then forget the unit.")
	qt.NoError(t, "select work", open().Store.Select(ctx, "work"))
	qt.NoError(t, "write work preference", open().Apply(ctx, "", memory.Change{Scope: memory.User, Append: "Work only"}))
	check("Work only", next)
	qt.NoError(t, "restore personal library", open().Store.Select(ctx, memory.DefaultLibrary))
	check(next, "Work only")
	qt.NoError(t, "remove forecast preference", open().Apply(ctx, "", edit(next, "")))
	check("Day 14", "forecasts.")
}
