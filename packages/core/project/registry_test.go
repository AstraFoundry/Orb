package project

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"orb.local/core/domain"
)

var t0 = time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)

func TestEnsureSourceKeepsOneProjectAcrossRepositories(t *testing.T) {
	r := New()
	orb, err := r.EnsureSource(domain.ProjectSource{Kind: domain.SourceRepo, Ref: "/code/orb"}, "orb", "/code/orb/icon.png", t0)
	if err != nil {
		t.Fatal(err)
	}
	// The superagent files Arion's repository under the same product.
	same, err := r.EnsureSource(domain.ProjectSource{Kind: domain.SourceRepo, Ref: "/code/Arion"}, "ORB ", "", t0)
	if err != nil {
		t.Fatal(err)
	}
	if same.ID != orb.ID || len(same.Sources) != 2 || len(r.Projects) != 1 {
		t.Fatalf("projects = %+v", r.Projects)
	}
	again, _ := r.EnsureSource(domain.ProjectSource{Kind: domain.SourceRepo, Ref: "/code/Arion"}, "Other", "", t0)
	if again.ID != orb.ID {
		t.Fatal("a known source moved to another project")
	}
}

func TestAutomaticFilingNeverMovesAManualOne(t *testing.T) {
	r := New()
	trip, _ := r.Ensure("Tokyo trip", "", t0)
	orb, _ := r.Ensure("Orb", "", t0)
	if !r.File("g1", trip.ID, true) {
		t.Fatal("manual filing refused")
	}
	if r.File("g1", orb.ID, false) {
		t.Fatal("automatic filing moved a manual one")
	}
	if !r.File("g1", orb.ID, true) {
		t.Fatal("a manual move was refused")
	}
	g := domain.Goal{ID: "g1"}
	r.Apply(&g)
	if g.Project != "Orb" || g.ProjectID != orb.ID {
		t.Fatalf("goal = %+v", g)
	}
}

func TestNormalizeTag(t *testing.T) {
	cases := map[string]string{
		"Voice":          "voice",
		"#UI polish":     "ui-polish",
		"Area: Voice UI": "area:voice-ui",
		"area:语音":        "area:语音",
	}
	for raw, want := range cases {
		got, err := NormalizeTag(raw)
		if err != nil || got != want {
			t.Errorf("NormalizeTag(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
	for _, bad := range []string{"", "  ", ":voice", "area:", "!!!"} {
		if _, err := NormalizeTag(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("NormalizeTag(%q) accepted", bad)
		}
	}
}

func TestTagVocabularyIsCappedAndAliasesResolve(t *testing.T) {
	r := New()
	for i := range MaxTags {
		if _, err := r.Tag(domain.GoalID(fmt.Sprint("g", i)), []string{fmt.Sprint("t", i)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.Tag("gx", []string{"brand-new"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a tag past the cap was accepted: %v", err)
	}
	// Reusing a tag in use is always fine.
	if tags, err := r.Tag("gx", []string{"T3"}); err != nil || !slices.Equal(tags, []string{"t3"}) {
		t.Fatalf("reuse = %v, %v", tags, err)
	}
	if err := r.MergeTag("t1", "t2"); err != nil {
		t.Fatal(err)
	}
	if got := r.Goals["g1"].Tags; !slices.Equal(got, []string{"t2"}) {
		t.Fatalf("merged goal tags = %v", got)
	}
	// The old spelling now means the tag it merged into.
	if tags, _ := r.Tag("gy", []string{"t1"}); !slices.Equal(tags, []string{"t2"}) {
		t.Fatalf("alias resolved to %v", tags)
	}
	if _, err := r.Tag("gz", []string{"a", "b", "c", "d", "e"}); !errors.Is(err, ErrInvalid) {
		t.Fatal("a goal took more than MaxGoalTags")
	}
}

func TestPruneKeepsProjectsWithSources(t *testing.T) {
	r := New()
	repo, _ := r.EnsureSource(domain.ProjectSource{Kind: domain.SourceRepo, Ref: "/code/x"}, "x", "", t0)
	loose, _ := r.Ensure("loose", "", t0)
	r.File("g1", loose.ID, true)
	r.Forget("g1")
	r.Prune()
	if _, ok := r.Project(repo.ID); !ok {
		t.Fatal("a project with a source was pruned")
	}
	if _, ok := r.Project(loose.ID); ok {
		t.Fatal("an empty project without sources stayed")
	}
}

func TestIconExt(t *testing.T) {
	for name, want := range map[string]bool{"/a/icon.PNG": true, "/a/mark.svg": true, "/a/readme.md": false, "/a/icon": false} {
		if IconExt(name) != want {
			t.Errorf("IconExt(%q) != %v", name, want)
		}
	}
}

func TestGlyphComesFromTheLibrary(t *testing.T) {
	r := New()
	trip, _ := r.Ensure("Trip", "", t0)
	if err := r.SetGlyph(trip.ID, "plane", "#3a7bd5", t0); err != nil {
		t.Fatal(err)
	}
	if p, _ := r.Project(trip.ID); p.Glyph != "plane" || p.Color != "#3A7BD5" {
		t.Fatalf("project = %+v", p)
	}
	if err := r.SetGlyph(trip.ID, "unicorn", "#FFFFFF", t0); !errors.Is(err, ErrInvalid) {
		t.Fatal("a glyph outside the library was accepted")
	}
	if err := r.SetGlyph(trip.ID, "plane", "blue", t0); !errors.Is(err, ErrInvalid) {
		t.Fatal("a named color was accepted")
	}
}
