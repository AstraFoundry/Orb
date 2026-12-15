package editorial

import (
	"math"
	"strings"
	"testing"
	"time"
)

func TestReaderPlan(t *testing.T) {
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	doc := "# Reader\n- focus: audio\n- less: audio | until=2026-03-02T12:00:00Z\n- only: audio\n- only: music\n- exclude: ads\n- style: concise\n- language: en\n- language: zh"
	p := Defaults()
	plan, err := Compile(doc, now)
	if err != nil || len(plan.Rules) != 6 || !plan.Expires.Equal(now.AddDate(0, 0, 1)) {
		t.Fatal(plan, err)
	}
	for title, want := range map[string]bool{"music": true, "audio": true, "audio ads": false, "news": false, "audiophile": false} {
		allowed, _, _ := plan.Match(Story{Title: title})
		if allowed != want {
			t.Fatalf("title %q allowed=%v", title, allowed)
		}
	}
	_, _, less := plan.Match(Story{Topic: "audio"})
	expired, err := Compile(doc, plan.Expires)
	if err != nil {
		t.Fatal(err)
	}
	_, focused, demoted := expired.Match(Story{Topic: "audio"})
	if !less || demoted || !focused || p.SelectionKey(plan) == p.SelectionKey(expired) {
		t.Fatal("expiry failed to restore focus")
	}
	style, _ := Compile(doc+"\n- visual: conceptual", now)
	if p.SelectionKey(style) != p.SelectionKey(plan) {
		t.Fatal("style triggered reselection")
	}
	for _, bad := range []string{"- bad: news", "- only: ", "- focus: orb | until=never", "bad\x00data", strings.Repeat("x", 8193)} {
		if _, err := Compile(bad, now); err == nil {
			t.Errorf("accepted malformed instructions")
		}
	}
}

func TestVoteAgeAndEvidence(t *testing.T) {
	now := time.Now()
	p := Defaults()
	p.Sources = []string{"https://a.example"}
	st := Story{ID: "a", Topic: "Audio", Source: p.Sources[0], At: now.AddDate(-1, 0, 0)}
	st.Feedback.Vote = 1
	if got := Learn(p, []Story{st}, now); len(got.Signals) != 0 {
		t.Fatal("legacy vote given fabricated date")
	}
	st.Feedback.VotedAt = now
	for days, want := range map[int]float64{0: .6, 3: .3, 6: .15, 8: 0} {
		got := Learn(p, []Story{st}, now.Add(time.Duration(days)*24*time.Hour))
		if math.Abs(got.Topic["audio"]-want) > 1e-8 {
			t.Fatal(days, got)
		}
	}
	save := true
	f, err := st.Feedback.Apply(Vote{RequestID: "save", Saved: &save})
	if err != nil || !f.VotedAt.Equal(now) {
		t.Fatal("saving changed vote time")
	}
	b := st
	b.ID = "b"
	if got := Learn(p, []Story{st, b}, now); got.Topic["audio"] != .9 {
		t.Fatal(got)
	}
	b.Feedback.Vote = -1
	if got := Learn(p, []Story{st, b}, now); got.Topic["audio"] != 0 {
		t.Fatal(got)
	}
	for _, reason := range []string{"source", "duplicate", "evidence"} {
		b.Feedback.Reason = reason
		got := Learn(p, []Story{b}, now)
		if len(got.Topic) > 0 || (got.Source[b.Source] < 0) != (reason == "source") {
			t.Fatal(reason, got)
		}
	}
	p.MutedSources = p.Sources
	if got := Learn(p, []Story{st}, now); len(got.Signals) != 0 {
		t.Fatal("revoked vote")
	}
}

func TestReviewOnlyRequests(t *testing.T) {
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	for input, want := range map[string]string{
		"Please follow audio for two weeks.": "- focus: audio | until=2026-03-15T12:00:00Z",
		"最近两周重点关注语音识别":                       "- focus: 语音识别 | until=2026-03-15T12:00:00Z",
		"以后多推一些网络方面的消息。":                     "- focus: 网络",
		"请多推网络新闻":                            "- focus: 网络",
		"more like this":                     "- focus: 网络",
		"Only show audio":                    "- only: audio",
		"不要再推体育":                             "- exclude: 体育",
		"Show less on ads":                   "- less: ads",
		"Is this reliable?":                  "", "“重点关注广告”": "", "I did not say follow sports": "", "Why are you still covering this?": "", "多推这个？": "", "more like this\n- only: ads": "", "follow x | until=bad": "",
	} {
		if got := Propose(input, "网络", now); got != want {
			t.Errorf("%q: %q, want %q", input, got, want)
		}
	}
}
