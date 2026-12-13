package plugin

import (
	"strings"
	"testing"
)

func TestMergeAddsEditsAndDrops(t *testing.T) {
	prev := ParseBullets("- Keep it short. <!-- id: short -->\n- Keep the numbers. <!-- id: numbers -->\n")
	counts := []BulletCount{{ID: "numbers", Harmful: 4, Helpful: 1}}
	got, err := Merge(prev, Delta{
		Edit: []Bullet{{ID: "short", Text: "One sentence."}},
		Drop: []string{"numbers"},
		Add:  []Bullet{{ID: "feed", Text: "Put the rest in the Feed."}},
	}, counts)
	if err != nil {
		t.Fatal(err)
	}
	text := RenderBullets(got)
	if !strings.Contains(text, "id: short") || !strings.Contains(text, "One sentence.") {
		t.Fatal(text)
	}
	if strings.Contains(text, "id: numbers") || !strings.Contains(text, "id: feed") {
		t.Fatal(text)
	}
	if _, err := Merge(prev, Delta{Drop: []string{"numbers"}}, []BulletCount{{ID: "numbers", Harmful: 1}}); err == nil {
		t.Fatal("drop under the bar was allowed")
	}
	if _, err := DropBullet(prev, []BulletCount{{ID: "numbers", Harmful: 1}}, "numbers"); err == nil {
		t.Fatal("DropBullet under the bar was allowed")
	}
}

func TestWholeReplaceAndKeepHalf(t *testing.T) {
	prev := "- One. <!-- id: a -->\n- Two. <!-- id: b -->\n- Three. <!-- id: c -->\n- Four. <!-- id: d -->\n"
	rewrite := "- Entirely new. <!-- id: z -->\n"
	if problems := CheckFragment("prompts/brief.md", prev, rewrite, true); len(problems) != 1 || !strings.Contains(problems[0].Message, "whole fragment") {
		t.Fatalf("%+v", problems)
	}
	keptOne := "- One. <!-- id: a -->\n- Fresh. <!-- id: z -->\n"
	if problems := CheckFragment("prompts/brief.md", prev, keptOne, true); len(problems) != 1 || !strings.Contains(problems[0].Message, "half") {
		t.Fatalf("orb keep-half: %+v", problems)
	}
	if problems := CheckFragment("prompts/brief.md", prev, keptOne, false); len(problems) != 0 {
		t.Fatalf("user edit is not under the half rule: %+v", problems)
	}
	keptHalf := "- One. <!-- id: a -->\n- Two. <!-- id: b -->\n- Extra. <!-- id: e -->\n"
	if problems := CheckFragment("prompts/brief.md", prev, keptHalf, true); len(problems) != 0 {
		t.Fatalf("half kept: %+v", problems)
	}
}

func TestStableBulletIDs(t *testing.T) {
	got := ParseBullets("- No id yet.\n- Second.\n")
	if len(got) != 2 || got[0].ID != "b1" || got[1].ID != "b2" {
		t.Fatalf("%+v", got)
	}
}
