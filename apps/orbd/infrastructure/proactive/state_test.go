package proactive

import (
	"os"
	"path/filepath"
	"testing"

	"orb.local/core/domain"
	"orb.local/core/proactive"
)

type legacyTriggers struct{ calls int }

func (l *legacyTriggers) Triggers() ([]domain.Trigger, error) {
	l.calls++
	return []domain.Trigger{{ID: "old", Kind: domain.TriggerWatchPath, Spec: "/tmp/example", Enabled: true}}, nil
}

func TestStateFileMigratesLegacyTriggersOnce(t *testing.T) {
	dir := t.TempDir()
	legacy := &legacyTriggers{}
	file := StateFile{Dir: dir, Legacy: legacy}
	first, err := file.Load(t.Context())
	if err != nil || legacy.calls != 1 || first.Rules["old"].Trigger.Spec != "/tmp/example" {
		t.Fatalf("migration: %#v, %v, calls %d", first, err, legacy.calls)
	}
	delete(first.Rules, domain.TriggerID("old"))
	first.Feed = []domain.FeedItem{{ID: "notice", Body: "Example"}}
	if err := file.Save(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	second, err := file.Load(t.Context())
	if err != nil || legacy.calls != 1 || len(second.Rules) != 0 || len(second.Feed) != 1 {
		t.Fatalf("migration repeated: %#v, %v, calls %d", second, err, legacy.calls)
	}
	info, err := os.Stat(filepath.Join(dir, "proactive.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("state file permissions: %v, %v", info, err)
	}
}

var _ proactive.Store = StateFile{}
