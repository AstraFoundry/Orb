//go:build darwin

package speech

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
	"unicode"

	"orb.local/core/application"
	"orb.local/desktop/infrastructure/audio"
	"orb.local/orbd/infrastructure/hearing"
)

func TestSpeechRoundTrip(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" {
		t.Skip("set ORB_IT=1 to run")
	}
	spk := New()
	defer spk.Close()
	ear := hearing.New()
	defer ear.Close()
	if ear.Check(context.Background()).State != application.Ready {
		t.Fatal(ear.Check(context.Background()).Detail)
	}
	cases := []struct {
		text string
		lang application.Language
	}{
		{"你好，我在。", application.SimplifiedChinese},
		{"Hello, I am here.", application.English},
	}
	for _, tc := range cases {
		// Warm the synthesizer so the timed call is not the load.
		warm, err := spk.Speak(context.Background(), tc.text, tc.lang, "")
		if err != nil {
			t.Fatal(err)
		}
		drain(t, warm)
	}
	for _, tc := range cases {
		t.Run(string(tc.lang), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			t0 := time.Now()
			ch, err := spk.Speak(ctx, tc.text, tc.lang, "af_sarah")
			if err != nil {
				t.Fatal(err)
			}
			var samples []float32
			var ttfa time.Duration
			for chunk := range ch {
				if ttfa == 0 {
					ttfa = time.Since(t0)
				}
				samples = append(samples, chunk...)
			}
			if len(samples) == 0 {
				t.Fatal("no audio")
			}
			pcm := audio.Resample(samples, audio.PlaybackRate, audio.CaptureRate)
			final, _ := recognize(t, ear, tc.lang, pcm)
			score := similar(final, tc.text)
			t.Logf("B3 speech %s ttfa_ms=%.0f audio_s=%.2f final=%q similarity=%.3f",
				tc.lang, ttfa.Seconds()*1000, float64(len(samples))/audio.PlaybackRate, final, score)
			if score < 0.6 {
				t.Fatalf("round trip %q is not close to %q (%.3f)", final, tc.text, score)
			}
		})
	}
}

func drain(t *testing.T, ch <-chan []float32) {
	t.Helper()
	n := 0
	for range ch {
		n++
	}
	if n == 0 {
		t.Fatal("warmup produced no audio")
	}
}

func recognize(t *testing.T, ear *hearing.Ear, lang application.Language, pcm []float32) (string, time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	st, err := ear.Open(ctx, lang)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	type stamped struct {
		ev application.HearingEvent
		at time.Time
	}
	got := make(chan stamped, 2048)
	go func() {
		for ev := range st.Events() {
			got <- stamped{ev, time.Now()}
		}
	}()
	start := time.Now()
	fed := 0
	for fed < len(pcm) {
		n := audio.CaptureFrame
		if fed+n > len(pcm) {
			n = len(pcm) - fed
		}
		st.Feed(pcm[fed : fed+n])
		fed += n
		if d := time.Until(start.Add(time.Duration(fed) * time.Second / audio.CaptureRate)); d > 0 {
			time.Sleep(d)
		}
	}
	last := time.Now()
	silence := make([]float32, audio.CaptureFrame)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		st.Feed(silence)
		timer := time.NewTimer(20 * time.Millisecond)
		select {
		case s := <-got:
			timer.Stop()
			if s.ev.Kind == application.SpeechFinal {
				return s.ev.Text, s.at.Sub(last)
			}
			if s.ev.Kind == application.SpeechAbandoned {
				t.Fatal("speech abandoned")
			}
		case <-timer.C:
		}
	}
	t.Fatal("no final transcript")
	return "", 0
}

func similar(a, b string) float64 {
	a, b = norm(a), norm(b)
	if a == b {
		return 1
	}
	ra, rb := []rune(a), []rune(b)
	if len(ra) == 0 || len(rb) == 0 {
		return 0
	}
	d := lev(ra, rb)
	m := max(len(ra), len(rb))
	return 1 - float64(d)/float64(m)
}

func norm(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Han, r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func lev(a, b []rune) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(cur[j-1]+1, prev[j]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}
