package surface

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"orb.local/core/editorial"
	"orb.local/core/llm"
	"orb.local/orbd/infrastructure/store"
)

func seedFixture(t *testing.T, dir string) *Store {
	t.Helper()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return testStore(t, filepath.Join(dir, "surfaces"), StoreOptions{Journal: db})
}

func seedResearch(t *testing.T, s *Store, prefs func() string, fetched *[]string) Research {
	t.Helper()
	return Research{
		Store: s, PreferencesText: prefs, Language: func() string { return "en" },
		Fetch: func(_ context.Context, url string) (string, error) {
			if !slices.ContainsFunc(editorial.Catalog(), func(c editorial.CatalogSource) bool { return c.URL == url }) {
				t.Fatalf("unexpected network destination %q", url)
			}
			*fetched = append(*fetched, url)
			e, _, _ := sample(len(*fetched))
			return e.Text, nil
		},
		Model: modelFunc(func(_ context.Context, req llm.Request) (<-chan llm.Delta, error) {
			if len(req.Tools) > 0 || strings.Contains(req.Messages[1].Content, "private-sentinel") {
				t.Fatal("private input or tools reached the research model")
			}
			_, d, a := sample(len(*fetched))
			d.Relation, d.Alt = a.Relation, a.Alt
			data, err := json.Marshal(d)
			if err != nil {
				t.Fatal(err)
			}
			out := make(chan llm.Delta, 1)
			out <- llm.Delta{Text: string(data), Done: true}
			close(out)
			return out, nil
		}),
	}
}

func scanProfile(t *testing.T, r Research) editorial.Profile {
	t.Helper()
	if err := r.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	p, err := r.Store.options.Journal.Profile()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAutoSeedIdle(t *testing.T) {
	s := seedFixture(t, t.TempDir())
	var fetched []string
	for _, text := range []string{"", "hello", "set a timer", "# User\n2026-12-01\n# My Feed", "你好", "<!-- AI, Rust -->", editorial.DefaultInstructions("en"), editorial.DefaultInstructions("zh-Hans")} {
		r := seedResearch(t, s, func() string { return text }, &fetched)
		if got := scanProfile(t, r); !reflect.DeepEqual(got, editorial.Defaults()) || len(fetched) != 0 {
			t.Fatalf("idle scan changed the profile %+v", got)
		}
	}
	if key, _, err := s.options.Journal.LastCheck(seedCheck); err != nil || key != "" {
		t.Fatal("idle scan created metadata", err)
	}
	p := editorial.Defaults()
	p.Instructions = editorial.DefaultInstructions("en")
	saved, err := s.Preferences(p, false)
	if err != nil || len(saved.Sources) != 0 {
		t.Fatal("saving the unedited prompt seeded the profile", err)
	}
	r := seedResearch(t, s, func() string { return "" }, &fetched)
	if !reflect.DeepEqual(scanProfile(t, r), saved) || len(fetched) != 0 {
		t.Fatal("saved default started research")
	}
}

func TestAutoSeedFirstEdition(t *testing.T) {
	for _, tc := range []struct{ language, text, topic string }{
		{"en", "# User\n- Follow machine learning and LLMs", "AI"},
		{"zh-Hans", "# User\n- 我长期关注语音识别和语音合成。", "Speech"},
	} {
		t.Run(tc.language, func(t *testing.T) {
			s := seedFixture(t, t.TempDir())
			updates, cancel := s.subscribe()
			defer cancel()
			var fetched []string
			text := tc.text + "\nprivate-sentinel https://private.invalid/"
			r := seedResearch(t, s, func() string { return text }, &fetched)
			first := scanProfile(t, r)
			if first.Revision != 1 || !first.Valid() || !slices.Equal(first.Interests, []string{tc.topic}) || len(fetched) == 0 || !slices.Equal(fetched, first.Sources) {
				t.Fatalf("incomplete first edition %+v, fetched %v", first, fetched)
			}
			select {
			case u := <-updates:
				if u.Type != "feed.updated" || u.ID != "preferences" || u.Revision != first.Revision {
					t.Fatalf("unexpected first update %+v", u)
				}
			default:
				t.Fatal("missing reader update")
			}
			page, err := s.Stories("for-you", "")
			if err != nil || len(page.Stories) != len(fetched) || page.Edition.Outcome != "published" || !slices.Equal(page.Profile.Interests, first.Interests) {
				t.Fatal("first scan did not publish the seeded edition", err)
			}
			key, at, err := s.options.Journal.LastCheck(seedCheck)
			if err != nil || key != seedDigest(first, text) || at.IsZero() {
				t.Fatal("missing local digest", err)
			}
			if again := scanProfile(t, r); !reflect.DeepEqual(first, again) || !slices.Equal(fetched, first.Sources) {
				t.Fatal("unchanged tick rewrote profile or polled early")
			}
			// Even after the grants are cleared, the same preference digest
			// cannot immediately recreate them.
			first.Sources = nil
			cleared, err := s.Preferences(first, false)
			if err != nil || !reflect.DeepEqual(scanProfile(t, r), cleared) {
				t.Fatal("unchanged preferences restored removed sources", err)
			}
		})
	}
}

func TestAutoSeedSaveWakesResearch(t *testing.T) {
	s := seedFixture(t, t.TempDir())
	p := editorial.Defaults()
	p.Instructions = "Keep me updated on Rust."
	p.Interests = []string{"memory safety"}
	p.Action = "refresh"
	next, err := s.Preferences(p, false)
	if err != nil || next.Revision != 1 || next.Instructions != p.Instructions || !slices.Equal(next.Interests, []string{"memory safety", "Rust"}) || len(next.Sources) == 0 {
		t.Fatalf("instruction edit was not seeded in one revision: %+v %v", next, err)
	}
	select {
	case <-s.research:
	default:
		t.Fatal("no immediate wakeup")
	}
	var fetched []string
	r := seedResearch(t, s, nil, &fetched)
	if !reflect.DeepEqual(scanProfile(t, r), next) || !slices.Equal(fetched, next.Sources) {
		t.Fatal("first wake did not check the selected sources")
	}
}

func TestAutoSeedDraftContext(t *testing.T) {
	s := seedFixture(t, t.TempDir())
	p := editorial.Defaults()
	p.Interests = []string{"memory safety"}
	p.Instructions = "Follow Rust"
	p, err := s.Preferences(p, false)
	if err != nil || len(p.Sources) == 0 {
		t.Fatal("missing seeded source", err)
	}
	const instructions = "Explain tradeoffs.\n- style: brief\n- language: zh-Hans"
	mutes := []string{"rumors"}
	check := func(instructions string, muted []string) {
		t.Helper()
		p.Instructions, p.MutedTopics = instructions, muted
		p, err = s.Preferences(p, false)
		if err != nil {
			t.Fatal(err)
		}
		snap, err := s.options.Journal.ReaderSnapshot()
		if err != nil {
			t.Fatal(err)
		}
		data, err := s.draftContext(snap, p.Sources[0], "en", "public evidence")
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			Instructions           []editorial.Rule
			Interests, MutedTopics []string
		}
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got.Instructions, snap.Plan.Rules) || !slices.Equal(got.Interests, p.Interests) || !slices.Equal(got.MutedTopics, muted) {
			t.Fatalf("draft lost explicit preferences: %+v", got)
		}
	}
	check(instructions, mutes)
	check(instructions, nil)
	check("", mutes)
	p.Action = "forget"
	p, err = s.Preferences(p, false)
	if err != nil {
		t.Fatal(err)
	}
	// Forget retains grants. Editing those preferences leaves passive seeding off.
	check("", nil)
	check(instructions, mutes)
}

func TestAutoSeedExplicitControls(t *testing.T) {
	for _, name := range []string{"paused", "manual", "muted sources", "muted topic", "nil callback"} {
		t.Run(name, func(t *testing.T) {
			s := seedFixture(t, t.TempDir())
			p := editorial.Defaults()
			p.Instructions = "Follow AI"
			prefs := func() string { return "machine learning" }
			switch name {
			case "paused":
				p.Paused = true
			case "manual":
				p.Sources = []string{source}
			case "muted sources":
				for _, url := range editorial.PlanAutoSeed(p, "", false).Sources {
					p.MutedSources = append(p.MutedSources, strings.ToUpper(url))
				}
			case "muted topic":
				p.MutedTopics = []string{"aI"}
			case "nil callback":
				prefs = nil
				p.Instructions = ""
				p.Interests = []string{"AI"}
			}
			saved, err := s.Preferences(p, false)
			if err != nil || !slices.Equal(p.Sources, saved.Sources) || !slices.Equal(p.Interests, saved.Interests) {
				t.Fatal("save overrode explicit settings", err)
			}
			var fetched []string
			r := seedResearch(t, s, prefs, &fetched)
			if name == "manual" {
				r.Fetch = func(_ context.Context, url string) (string, error) {
					fetched = append(fetched, url)
					return "", nil
				}
			}
			if after := scanProfile(t, r); !reflect.DeepEqual(after, saved) || !slices.Equal(fetched, saved.Sources) {
				t.Fatalf("unexpected scan %+v, fetched %v", after, fetched)
			}
		})
	}
}

func TestAutoSeedOptOutSurvivesReopen(t *testing.T) {
	for _, action := range []string{"reset", "forget"} {
		t.Run(action, func(t *testing.T) {
			dir := t.TempDir()
			s := seedFixture(t, dir)
			p := editorial.Defaults()
			p.Instructions = "Follow AI"
			p, err := s.Preferences(p, false)
			if err != nil || len(p.Sources) == 0 {
				t.Fatal("missing initial grants", err)
			}
			if action == "forget" {
				p.Action = "forget"
			}
			p, err = s.Preferences(p, action == "reset")
			if err != nil || p.Instructions != "" {
				t.Fatal("clear failed", err)
			}
			// Forget clears text and history only. Remove retained grants
			// explicitly before testing whether a new seed can replace them.
			if action == "forget" {
				if len(p.Sources) == 0 {
					t.Fatal("forget revoked existing grants")
				}
				p.Sources = nil
				p, err = s.Preferences(p, false)
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := s.options.Journal.Close(); err != nil {
				t.Fatal(err)
			}
			s = seedFixture(t, dir)
			var fetched []string
			r := seedResearch(t, s, func() string {
				t.Fatal("read USER.md after opt-out")
				return "Follow Rust"
			}, &fetched)
			if got := scanProfile(t, r); len(got.Sources) != 0 || !reflect.DeepEqual(got, p) || len(fetched) != 0 {
				t.Fatal("automatic scan ignored opt-out")
			}
			p.Instructions = "Follow hardware"
			want := editorial.PlanAutoSeed(p, "", false)
			saved, err := s.Preferences(p, false)
			if err != nil || !want.Seeded || !slices.Equal(saved.Sources, want.Sources) || !slices.Contains(saved.Interests, "Hardware") {
				t.Fatalf("explicit edit did not restore matching sources: %+v %v", saved, err)
			}
			if key, _, err := s.options.Journal.LastCheck(seedCheck); err != nil || key != seedDigest(saved, "") {
				t.Fatal("explicit edit did not replace opt-out", err)
			}
			select {
			case <-s.research:
			default:
				t.Fatal("opt-in did not wake research")
			}
			if !reflect.DeepEqual(scanProfile(t, r), saved) || !slices.Equal(fetched, saved.Sources) {
				t.Fatal("research did not fetch the restored sources")
			}
		})
	}
}

func TestAutoSeedOptInBeforeTopic(t *testing.T) {
	s := seedFixture(t, t.TempDir())
	p, err := s.Preferences(editorial.Defaults(), true)
	if err != nil {
		t.Fatal(err)
	}
	var fetched []string
	r := seedResearch(t, s, func() string { return "Follow Rust\nprivate-sentinel" }, &fetched)
	p.Instructions = editorial.DefaultInstructions("en")
	p, err = s.Preferences(p, false)
	if err != nil || !reflect.DeepEqual(scanProfile(t, r), p) || len(fetched) != 0 {
		t.Fatal("default instructions lifted opt-out", err)
	}
	p.Instructions = "- style: brief"
	p, err = s.Preferences(p, false)
	if err != nil || len(p.Sources) != 0 {
		t.Fatal("style alone granted a source", err)
	}
	if got := scanProfile(t, r); !slices.Equal(got.Interests, []string{"Rust"}) || len(fetched) == 0 {
		t.Fatal("explicit edit did not re-enable background seeding")
	}
}

func TestAutoSeedStaleRevision(t *testing.T) {
	s := seedFixture(t, t.TempDir())
	var fetched []string
	var edited editorial.Profile
	r := seedResearch(t, s, func() string {
		// Interleave a real user save between the scan read and its CAS.
		p := editorial.Defaults()
		p.Sources = []string{source}
		var err error
		edited, err = s.Preferences(p, false)
		if err != nil {
			t.Fatal(err)
		}
		return "Follow AI"
	}, &fetched)
	if got := scanProfile(t, r); !reflect.DeepEqual(got, edited) || len(fetched) != 0 {
		t.Fatal("stale scan changed the user's grants")
	}
	if _, err := s.Preferences(editorial.Defaults(), true); !errors.Is(err, editorial.ErrConflict) {
		t.Fatal("stale reset succeeded", err)
	}
	if key, _, err := s.options.Journal.LastCheck(seedCheck); err != nil || key != "" {
		t.Fatal("stale operation recorded metadata", err)
	}
}
