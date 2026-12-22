package application

import (
	"strings"
	"testing"
	"time"
)

func TestSplitClauses(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"Hello. World!", []string{"Hello.", " World!"}},
		{"你好。世界", []string{"你好。", "世界"}},
		{"Wait，stop", []string{"Wait，", "stop"}},
		{"Go; then stop", []string{"Go;", " then stop"}},
		{"version 1.2 is out.", []string{"version 1.2 is out."}},
		{"Hello, world. Next sentence here.", []string{"Hello,", " world.", " Next sentence here."}},
		{"Costs 1,234 dollars.", []string{"Costs 1,234 dollars."}},
		{"Created `dod/ctetelow.txt`.", []string{"Created `dod/ctetelow.txt`."}},
		{"See https://example.com/a/b.txt today.", []string{"See https://example.com/a/b.txt", " today."}},
		{strings.Repeat("a", 30), []string{strings.Repeat("a", 24), strings.Repeat("a", 6)}},
		{strings.Repeat("a", 94), []string{strings.Repeat("a", 24), strings.Repeat("a", 60), strings.Repeat("a", 10)}},
	}
	for _, tc := range cases {
		got := SplitClauses(tc.in)
		if strings.Join(got, "|") != strings.Join(tc.want, "|") {
			t.Errorf("SplitClauses(%q) = %#v, want %#v", tc.in, got, tc.want)
		}
	}
}

func TestClauseSplitterStreams(t *testing.T) {
	var s clauseSplitter
	if got := s.Push("Hel"); len(got) != 0 {
		t.Fatalf("early clause %#v", got)
	}
	got := s.Push("lo. Wor")
	if len(got) != 1 || got[0] != "Hello." {
		t.Fatalf("first clause %#v", got)
	}
	got = s.Push("ld!")
	if len(got) != 1 || got[0] != " World!" {
		t.Fatalf("second clause %#v", got)
	}
	if tail := s.Flush(); tail != "" {
		t.Fatalf("tail %q", tail)
	}
}

func TestNormalizeSpoken(t *testing.T) {
	cases := []struct {
		in, lang, want string
	}{
		{"Created `dod/ctetelow.txt`.", "en", "Created ctetelow dot txt."},
		{"Cursor: Created `dod/x.txt` now.", "en", "Cursor: Created x dot txt now."},
		{"dod/ctetelow.txt", "zh-Hans", "ctetelow 点 txt"},
		{"See [the docs](https://example.com/a) now", "en", "See the docs now"},
		{"Go to https://example.com/foo/bar today", "en", "Go to example.com today"},
		{"# Title\n- one\n* two", "en", "Title one two"},
		{"**bold** and *em* and _it_", "en", "bold and em and it"},
		{"a  b\n\nc", "en", "a b c"},
		{"version 1.2 is out.", "en", "version 1.2 is out."},
		{"目录/文件.txt", "zh-Hans", "文件 点 txt"},
		{"open 24/7 and/or src/main", "en", "open 24/7 and/or src/main"},
	}
	for _, tc := range cases {
		lang := English
		if tc.lang == "zh-Hans" {
			lang = SimplifiedChinese
		}
		if got := normalizeSpoken(tc.in, lang); got != tc.want {
			t.Errorf("normalizeSpoken(%q, %s) = %q, want %q", tc.in, tc.lang, got, tc.want)
		}
	}
}

func TestSpokenIndexFollowsOriginal(t *testing.T) {
	text := "Created `dod/ctetelow.txt`."
	parts := SplitClauses(text)
	n := 0
	for _, p := range parts {
		if n+len(p) > len(text) || text[n:n+len(p)] != p {
			t.Fatalf("clause %q is not a slice at %d of %q", p, n, text)
		}
		n += len(p)
		if strings.Contains(normalizeSpoken(p, English), "`") || strings.Contains(normalizeSpoken(p, English), "/") {
			t.Fatalf("spoken form of %q still has markup: %q", p, normalizeSpoken(p, English))
		}
	}
	if n != len(text) {
		t.Fatalf("covered %d of %d", n, len(text))
	}
}

func TestSegmentSep(t *testing.T) {
	if got := segmentSep("I'll hand that to an agent now.", "I handed it to Cursor"); got != " " {
		t.Fatalf("english sep %q", got)
	}
	joined := "I'll hand that to an agent now." + segmentSep("I'll hand that to an agent now.", "I handed it to Cursor") + "I handed it to Cursor"
	if joined != "I'll hand that to an agent now. I handed it to Cursor" {
		t.Fatalf("joined %q", joined)
	}
	if segmentSep("你好", "世界") != "" || segmentSep("好", "。") != "" || segmentSep("现在", "有") != "" {
		t.Fatal("cjk should not take a space")
	}
	if segmentSep("On it. ", "Next") != "" {
		t.Fatal("existing space should stay single")
	}
	if segmentSep("hello", ".") != "" {
		t.Fatal("no space before punctuation")
	}
}

func TestCaptureBacklogFeedsInOrder(t *testing.T) {
	var b captureBuf
	b.limit = 4
	b.write([]float32{1, 2, 3})
	b.write([]float32{4, 5})
	s := &memStream{}
	b.attach(s)
	b.write([]float32{6})
	want := []float32{2, 3, 4, 5, 6}
	if len(s.pcm) != len(want) {
		t.Fatalf("fed %#v", s.pcm)
	}
	for i := range want {
		if s.pcm[i] != want[i] {
			t.Fatalf("fed %#v", s.pcm)
		}
	}
}

type memStream struct {
	pcm []float32
}

func (m *memStream) Feed(p []float32)            { m.pcm = append(m.pcm, p...) }
func (m *memStream) Events() <-chan HearingEvent { return nil }
func (m *memStream) Close() error                { return nil }

func TestListenerSignalPreservesLiveTurn(t *testing.T) {
	for _, text := range []string{"嗯", "ah", "mm", "uh-huh", "ok", "对", "sí"} {
		vl := voiceLoop{mode: vTurn, barge: &armedTimer{}}
		vl.onEvent(HearingEvent{Kind: SpeechFinal, Text: text, ListenerSignal: true})
		if vl.mode != vTurn || vl.barge != nil {
			t.Fatalf("lost an explicit listener signal %q", text)
		}
	}
}

func TestNextCron(t *testing.T) {
	utc := time.UTC
	monday := time.Date(2026, 1, 5, 9, 0, 30, 0, utc) // Monday
	next, err := nextCron("0 9 * * 1-5", monday)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 1, 6, 9, 0, 0, 0, utc)
	if !next.Equal(want) {
		t.Fatalf("weekday next = %s, want %s", next, want)
	}

	next, err = nextCron("*/15 * * * *", time.Date(2026, 1, 5, 9, 0, 0, 0, utc))
	if err != nil {
		t.Fatal(err)
	}
	if !next.Equal(time.Date(2026, 1, 5, 9, 15, 0, 0, utc)) {
		t.Fatalf("step next = %s", next)
	}

	next, err = nextCron("1-10/3 * * * *", time.Date(2026, 1, 5, 9, 2, 0, 0, utc))
	if err != nil {
		t.Fatal(err)
	}
	if !next.Equal(time.Date(2026, 1, 5, 9, 4, 0, 0, utc)) {
		t.Fatalf("range step next = %s", next)
	}

	next, err = nextCron("1,2,3 * * * *", time.Date(2026, 1, 5, 9, 3, 0, 0, utc))
	if err != nil {
		t.Fatal(err)
	}
	if !next.Equal(time.Date(2026, 1, 5, 10, 1, 0, 0, utc)) {
		t.Fatalf("list next = %s", next)
	}

	next, err = nextCron("0 0 1 * *", time.Date(2026, 1, 5, 0, 0, 0, 0, utc))
	if err != nil {
		t.Fatal(err)
	}
	if !next.Equal(time.Date(2026, 2, 1, 0, 0, 0, 0, utc)) {
		t.Fatalf("month day next = %s", next)
	}

	// Both day-of-month and weekday restricted: either may match.
	// 1 Jan 2026 is a Thursday; the next Monday-or-1st after 31 Jan is 1 Feb.
	next, err = nextCron("0 0 1 * 1", time.Date(2026, 1, 31, 12, 0, 0, 0, utc))
	if err != nil {
		t.Fatal(err)
	}
	if !next.Equal(time.Date(2026, 2, 1, 0, 0, 0, 0, utc)) {
		t.Fatalf("dom/dow next = %s", next)
	}

	if _, err := nextCron("* * *", monday); err == nil {
		t.Fatal("expected an error for three fields")
	}
	if _, err := nextCron("60 * * * *", monday); err == nil {
		t.Fatal("expected an error for minute 60")
	}
}

func TestQuietHoursWrapsMidnight(t *testing.T) {
	s := Settings{QuietFrom: "22:00", QuietUntil: "08:00"}
	if !inQuietHours(s, time.Date(2026, 1, 5, 23, 0, 0, 0, time.UTC)) {
		t.Fatal("23:00 should be quiet")
	}
	if !inQuietHours(s, time.Date(2026, 1, 5, 7, 30, 0, 0, time.UTC)) {
		t.Fatal("07:30 should be quiet")
	}
	if inQuietHours(s, time.Date(2026, 1, 5, 12, 0, 0, 0, time.UTC)) {
		t.Fatal("noon should not be quiet")
	}
	if inQuietHours(Settings{}, time.Now()) {
		t.Fatal("empty bounds are not quiet")
	}
}

func TestLanguageFromLocale(t *testing.T) {
	if languageFromLocale("en_US.UTF-8") != English {
		t.Fatal("en")
	}
	if languageFromLocale("zh_CN.UTF-8") != SimplifiedChinese {
		t.Fatal("zh")
	}
	if languageFromLocale("", "zh_Hans") != SimplifiedChinese {
		t.Fatal("second value")
	}
	if languageFromLocale() != English {
		t.Fatal("default")
	}
}
