package editorial

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestDefaultInstructions(t *testing.T) {
	en, zh := DefaultInstructions("en"), DefaultInstructions("zh-Hans")
	if en == "" || zh == "" || en == zh || DefaultInstructions("fr") != en || DefaultInstructions("zh") != zh {
		t.Fatal("missing localized defaults")
	}
	for _, prompt := range []string{en, zh} {
		if !IsDefaultInstructions("\n "+prompt+" ") || IsDefaultInstructions(prompt+" AI") || IsDefaultInstructions("") {
			t.Fatal("edited prompt treated as default")
		}
		p := Defaults()
		p.Instructions = prompt
		if !p.Valid() || PlanAutoSeed(p, "", false).Seeded || !PlanAutoSeed(p, "LLMs", false).Seeded {
			t.Fatal("default changed topical matching")
		}
	}
}

func TestNoTopicalSignal(t *testing.T) {
	for _, text := range []string{
		"", "# User\n## My Feed\n2026-12-21", "hello, set a timer", "你好，定个闹钟", "go set a timer",
		"Good morning, go set a timer", "mail me the details of the painting", "<!-- imported\nRust AI -->\nHello", "https://example.org/security",
		"I prefer warm voice replies", "Keep the UI clean", "Please give low latency answers", "Help me focus on my product",
		"Use audio replies", "Review my performance", "编程语言",
		DefaultInstructions("en"), DefaultInstructions("zh-Hans"), "# My Feed\n" + DefaultInstructions("en"),
	} {
		if topics := ExtractTopics(text); len(topics) != 0 || !reflect.DeepEqual(PlanAutoSeed(Defaults(), text, false), SeedPlan{}) {
			t.Errorf("unexpected topics for %q: %v", text, topics)
		}
	}
	p := Defaults()
	p.Instructions = "- exclude: AI\n- less: Rust\n- style: voice\n- source: https://example.org/security\n- focus: hardware | until=2001-01-01T00:00:00Z"
	if PlanAutoSeed(p, "", false).Seeded {
		t.Fatal("negative, expired or non-coverage rule granted a source")
	}
}

func TestBilingualTopics(t *testing.T) {
	for text, want := range map[string][]string{
		"I follow LLMs, Linux and Rust":           {"AI", "Systems", "Rust"},
		"我喜欢语音识别、机器学习和芯片":                         {"Speech", "AI", "Hardware"},
		"关注Go语言和开发工具，尤其是GitHub":                   {"Go", "DevTools"},
		"中文科技和用户体验":                               {"Chinese Tech", "Design"},
		"voice synthesis and audio processing":    {"Speech"},
		"network latency and systems performance": {"Systems"},
		"product management and UI design":        {"Design"},
		"我关注rust语言和编译器":                           {"Rust"},
	} {
		got := ExtractTopics(text)
		for _, topic := range want {
			if !slices.Contains(got, topic) {
				t.Errorf("%q: missing %s in %v", text, topic, got)
			}
		}
	}
}

func TestSeedPlanDiversityAndOrder(t *testing.T) {
	p := Defaults()
	p.Instructions = "- focus: Rust\n- only: security"
	p.Interests = []string{"hardware"}
	text := "AI LLMs machine learning, speech recognition, design, physics, Linux"
	plan := PlanAutoSeed(p, text, false)
	if !plan.Seeded || len(plan.Interests) != 6 || len(plan.Sources) != 4 || len(plan.MatchedTopics) != 8 {
		t.Fatalf("wrong caps or missing signals %+v", plan)
	}
	if plan.Sources[0] != Catalog()[0].URL || !slices.Equal(plan.Interests, plan.MatchedTopics[:6]) {
		t.Fatalf("score or stable tie break lost %+v", plan)
	}
	covered := map[string]bool{}
	for _, src := range Catalog() {
		if slices.Contains(plan.Sources, src.URL) {
			covered[src.Topics[0]] = true
		}
	}
	if len(covered) != 4 {
		t.Fatalf("repeated topic before covering alternatives %v", covered)
	}
	for range 25 {
		if got := PlanAutoSeed(p, text, false); !reflect.DeepEqual(got, plan) {
			t.Fatalf("unstable plan %+v", got)
		}
	}
	p.Interests, p.Sources = plan.Interests, plan.Sources
	if !p.Valid() {
		t.Fatal("invalid seeded profile")
	}
}

func TestSeedPlanGuards(t *testing.T) {
	p := Defaults()
	p.Instructions = "Follow machine learning"
	checkIdle := func(p Profile, disabled bool) {
		t.Helper()
		if plan := PlanAutoSeed(p, "AI", disabled); !reflect.DeepEqual(plan, SeedPlan{}) {
			t.Fatalf("unexpected seed %+v", plan)
		}
	}
	checkIdle(p, true)
	p.Paused = true
	checkIdle(p, false)
	p.Paused = false
	p.Sources = []string{"https://example.com/"}
	checkIdle(p, false)
	p.Sources = nil
	p.MutedTopics = []string{"aI"}
	checkIdle(p, false)
	p.MutedTopics = nil
	both := PlanAutoSeed(p, "", false)
	if !both.Seeded || len(both.Sources) < 2 {
		t.Fatal("missing alternate source")
	}
	p.MutedSources = []string{strings.ToUpper(both.Sources[0])}
	if got := PlanAutoSeed(p, "", false); !slices.Equal(got.Sources, both.Sources[1:]) {
		t.Fatalf("source mute ignored %+v", got)
	}
	p.MutedSources = both.Sources
	checkIdle(p, false)
	p.Interests = []string{"Rust"}
	if plan := PlanAutoSeed(p, "", false); !slices.Equal(plan.Interests, []string{"Rust"}) {
		t.Fatalf("existing interest ignored %+v", plan)
	}
}
