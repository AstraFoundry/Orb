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
		{strings.Repeat("a", 70), []string{strings.Repeat("a", 60), strings.Repeat("a", 10)}},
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

func TestBackchannel(t *testing.T) {
	for _, s := range []string{"嗯", "啊", "mm", "uh-huh", "ok", "对", " OK ", "uh huh"} {
		if !backchannel(s) {
			t.Errorf("%q should be a backchannel", s)
		}
	}
	for _, s := range []string{"", "stop", "okay stop", "hello"} {
		if backchannel(s) {
			t.Errorf("%q should not be a backchannel", s)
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
