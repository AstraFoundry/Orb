package settingsnav

import (
	"slices"
	"strings"
	"testing"

	"orb.local/desktop/ui/shared/copy"
)

func TestSearchRankingTiers(t *testing.T) {
	// Section title exact match (900) outranks entry title exact match (700).
	voiceHits := Search("Voice", copy.English)
	if len(voiceHits) == 0 {
		t.Fatal("expected hits for Voice")
	}
	if voiceHits[0].Section.ID != "voice" || voiceHits[0].MatchedField != MatchSection || voiceHits[0].Score != sectionTitleTier.exact {
		t.Errorf("top Voice hit = (%s, %s, %d), want (voice, section, %d)",
			voiceHits[0].Entry.ID, voiceHits[0].MatchedField, voiceHits[0].Score, sectionTitleTier.exact)
	}
	// The Status > Voice entry must still appear below the Voice section entries.
	statusVoiceIdx := slices.IndexFunc(voiceHits, func(r Result) bool { return r.Entry.ID == "status.voice" })
	if statusVoiceIdx < 0 {
		t.Fatalf("expected status.voice in Voice search hits")
	}
	if voiceHits[statusVoiceIdx].MatchedField != MatchTitle || voiceHits[statusVoiceIdx].Score != entryTitleTier.exact {
		t.Errorf("status.voice hit = (%s, %d), want (title, %d)",
			voiceHits[statusVoiceIdx].MatchedField, voiceHits[statusVoiceIdx].Score, entryTitleTier.exact)
	}
	if statusVoiceIdx == 0 {
		t.Errorf("status.voice should rank below voice section title matches")
	}
}

func TestSearchEmptyAndTooLarge(t *testing.T) {
	if got := Search("", copy.English); len(got) != 0 {
		t.Errorf("empty query returned %d hits", len(got))
	}
	if got := Search("   \t\n  ", copy.Chinese); len(got) != 0 {
		t.Errorf("whitespace query returned %d hits", len(got))
	}
	if got := Search(strings.Repeat("a", maxQueryBytes+1), copy.English); len(got) != 0 {
		t.Errorf("oversized query returned %d hits", len(got))
	}
}

func TestSearchCrossLocaleAndCJK(t *testing.T) {
	// Chinese query while active UI language is English.
	zhInEN := Search("语言", copy.English)
	if len(zhInEN) == 0 || zhInEN[0].Entry.ID != "general.language" {
		t.Fatalf("expected general.language for '语言' in EN, got %+v", firstIDs(zhInEN, 3))
	}
	if zhInEN[0].MatchedField != MatchKeyword {
		t.Errorf("cross-locale match field = %s, want %s", zhInEN[0].MatchedField, MatchKeyword)
	}

	// English query while active UI language is Chinese.
	enInZH := Search("voiceprints", copy.Chinese)
	if len(enInZH) == 0 || enInZH[0].Entry.ID != "voice.voiceprints" {
		t.Fatalf("expected voice.voiceprints for 'voiceprints' in zh-Hans, got %+v", firstIDs(enInZH, 3))
	}

	// Mixed Latin + CJK unsegmented run split ("mcp服务").
	mixed := Search("mcp服务", copy.Chinese)
	if len(mixed) == 0 || mixed[0].Entry.ID != "plugins.connectors" {
		t.Fatalf("expected plugins.connectors for 'mcp服务', got %+v", firstIDs(mixed, 3))
	}
	if mixed[0].MatchedField != MatchAllWords {
		t.Errorf("mixed CJK/Latin fallback field = %s, want %s", mixed[0].MatchedField, MatchAllWords)
	}
}

func TestSearchShortTokenGuardAndAllWordsFallback(t *testing.T) {
	// Short Latin tokens (< 3 runes) require whole-word match, not prefix/substring.
	if got := Search("on us", copy.English); len(got) != 0 {
		t.Errorf("expected no hits for 'on us', got %+v", firstIDs(got, 5))
	}

	// Latin keyword substring matches must start at a word boundary ("mic" must not hit "ceramic").
	micHits := Search("mic", copy.English)
	if !slices.ContainsFunc(micHits, func(r Result) bool { return r.Entry.ID == "status.microphone" }) {
		t.Fatalf("expected status.microphone for 'mic', got %+v", firstIDs(micHits, 5))
	}
	if slices.ContainsFunc(micHits, func(r Result) bool { return r.Entry.ID == "appearance.material" }) {
		t.Errorf("did not expect appearance.material for 'mic', got %+v", firstIDs(micHits, 10))
	}

	// Multi-word query spanning section and entry title uses all-words fallback.
	got := Search("general shortcuts", copy.English)
	if len(got) == 0 || got[0].Entry.ID != "general.shortcuts" {
		t.Fatalf("expected general.shortcuts for 'general shortcuts', got %+v", firstIDs(got, 3))
	}
	if got[0].MatchedField != MatchAllWords || got[0].Score != allWordsScore {
		t.Errorf("all-words hit = (%s, %d), want (%s, %d)", got[0].MatchedField, got[0].Score, MatchAllWords, allWordsScore)
	}
}

func TestSearchFindsRequiredControls(t *testing.T) {
	cases := []struct {
		query string
		want  string
	}{
		{"Language", "general.language"},
		{"Default folder", "general.workspace"},
		{"Keyboard shortcuts", "general.shortcuts"},
		{"Color", "appearance.color"},
		{"Theme", "appearance.theme"},
		{"Material", "appearance.material"},
		{"Eyes", "appearance.eyes"},
		{"Resting mood", "appearance.mood"},
		{"Liveliness", "appearance.liveliness"},
		{"Speaking up", "behavior.proactivity"},
		{"Self-improvement", "behavior.self_improve"},
		{"Starter prompts", "behavior.suggestions"},
		{"Wake phrase", "voice.wake_phrase"},
		{"Trusted voices", "voice.trusted_voices"},
		{"Voiceprints", "voice.voiceprints"},
		{"LLM", "models.llm"},
		{"ASR", "models.asr"},
		{"TTS", "models.tts"},
		{"Realtime voice model", "models.realtime"},
		{"Screen Recording", "computer.screen_recording"},
		{"Accessibility", "computer.accessibility"},
		{"Computer control", "computer.control"},
		{"auto-approve navigation", "computer.auto_approve_nav"},
		{"Share active window frames", "computer.share_frames"},
		{"Screen viewing", "computer.screen_viewing"},
		{"Action speed", "computer.action_speed"},
		{"auto-scroll", "computer.auto_scroll"},
		{"Agent permissions", "permissions.approval"},
		{"Plugins", "plugins.list"},
		{"Skills", "plugins.skills"},
		{"MCP", "plugins.connectors"},
		{"external hands", "agents.hands"},
		{"Microphone", "status.microphone"},
		{"Hearing", "status.hearing"},
		{"Thinking", "status.thinking"},
	}
	for _, tc := range cases {
		hits := Search(tc.query, copy.English)
		if !slices.ContainsFunc(hits, func(r Result) bool { return r.Entry.ID == tc.want }) {
			t.Errorf("Search(%q) did not include %q (got %v)", tc.query, tc.want, firstIDs(hits, 5))
		}
	}
}

func TestSearchOrderDeterministic(t *testing.T) {
	hits := Search("appearance", copy.English)
	for i := 1; i < len(hits); i++ {
		if hits[i].Score > hits[i-1].Score {
			t.Errorf("results not sorted descending: [%d]=%d > [%d]=%d", i, hits[i].Score, i-1, hits[i-1].Score)
		}
	}
}

func TestSplitWords(t *testing.T) {
	got := splitWords("ai额度 mcp服务 hello-world")
	want := []string{"ai", "额度", "mcp", "服务", "hello", "world"}
	if !slices.Equal(got, want) {
		t.Errorf("splitWords = %v, want %v", got, want)
	}
}

func firstIDs(hits []Result, n int) []string {
	if len(hits) < n {
		n = len(hits)
	}
	out := make([]string, n)
	for i := 0; i < n; i++ {
		out[i] = hits[i].Entry.ID
	}
	return out
}
