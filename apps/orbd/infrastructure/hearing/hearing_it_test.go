//go:build darwin

package hearing

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
	"unicode"

	"orb.local/core/application"
	"orb.local/desktop/infrastructure/audio"
)

func TestHearingSayClips(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" {
		t.Skip("set ORB_IT=1 to run")
	}
	ear := New()
	defer ear.Close()
	if ear.Check(context.Background()).State != application.Ready {
		t.Fatal(ear.Check(context.Background()).Detail)
	}
	cases := []struct {
		voice string
		text  string
		lang  application.Language
	}{
		{"Tingting", "你好，这是一段三秒的中文测试语音。", application.SimplifiedChinese},
		{"Samantha", "Hello, this is a three second English test clip.", application.English},
	}
	for _, tc := range cases {
		t.Run(string(tc.lang), func(t *testing.T) {
			pcm := sayPCM(t, tc.voice, tc.text)
			final, latency := recognize(t, ear, tc.lang, pcm)
			score := similar(final, tc.text)
			t.Logf("B3 hearing %s final=%q similarity=%.3f latency_ms=%.0f", tc.lang, final, score, latency.Seconds()*1000)
			if score < 0.75 {
				t.Fatalf("final %q is not close to %q (%.3f)", final, tc.text, score)
			}
		})
	}
}

func sayPCM(t *testing.T, voice, text string) []float32 {
	t.Helper()
	f, err := os.CreateTemp("", "orb-hear-*.aiff")
	if err != nil {
		t.Fatal(err)
	}
	path := f.Name()
	_ = f.Close()
	defer os.Remove(path)
	out, err := exec.Command("say", "-v", voice, "-o", path, text).CombinedOutput()
	if err != nil {
		t.Fatalf("say: %v %s", err, out)
	}
	samples, rate, err := audio.Decode(path)
	if err != nil {
		t.Fatal(err)
	}
	pcm := audio.Resample(samples, rate, audio.CaptureRate)
	return trimSilence(pcm, audio.CaptureRate)
}

func recognize(t *testing.T, ear *Ear, lang application.Language, pcm []float32) (string, time.Duration) {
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
	// Large enough that partials from a few seconds of audio cannot stall Feed.
	got := make(chan stamped, 2048)
	go func() {
		for ev := range st.Events() {
			got <- stamped{ev, time.Now()}
		}
	}()
	last := feedRealtime(st, pcm)
	silence := make([]float32, audio.CaptureFrame)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		st.Feed(silence)
		timer := time.NewTimer(20 * time.Millisecond)
		select {
		case s := <-got:
			timer.Stop()
			switch s.ev.Kind {
			case application.SpeechFinal:
				return s.ev.Text, s.at.Sub(last)
			case application.SpeechAbandoned:
				t.Fatal("speech abandoned")
			}
		case <-timer.C:
		}
	}
	t.Fatal("no final transcript")
	return "", 0
}

func feedRealtime(st application.HearingStream, pcm []float32) time.Time {
	start := time.Now()
	fed := 0
	frame := audio.CaptureFrame
	for fed < len(pcm) {
		n := frame
		if fed+n > len(pcm) {
			n = len(pcm) - fed
		}
		st.Feed(pcm[fed : fed+n])
		fed += n
		if d := time.Until(start.Add(time.Duration(fed) * time.Second / audio.CaptureRate)); d > 0 {
			time.Sleep(d)
		}
	}
	return time.Now()
}

func trimSilence(x []float32, rate int) []float32 {
	const thr = float32(0.02)
	if len(x) == 0 {
		return x
	}
	first, last := 0, len(x)-1
	for first < len(x) && abs32(x[first]) < thr {
		first++
	}
	for last > first && abs32(x[last]) < thr {
		last--
	}
	pad := rate / 20
	if first > pad {
		first -= pad
	} else {
		first = 0
	}
	if last+pad < len(x)-1 {
		last += pad
	}
	return x[first : last+1]
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func similar(a, b string) float64 {
	a, b = normalize(a), normalize(b)
	if a == b {
		return 1
	}
	ra, rb := []rune(a), []rune(b)
	if len(ra) == 0 || len(rb) == 0 {
		return 0
	}
	d := levenshtein(ra, rb)
	m := len(ra)
	if len(rb) > m {
		m = len(rb)
	}
	return 1 - float64(d)/float64(m)
}

func normalize(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Han, r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func levenshtein(a, b []rune) int {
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

// Exercise real Silero onset with an attenuated second voice between two
// foreground utterances. No microphone, cloud decoder or speaker required.
func TestForegroundSayClips(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" {
		t.Skip("set ORB_IT=1 to run")
	}
	ear := New()
	defer ear.Close()
	if err := ear.ensureVADOnly(); err != nil {
		t.Fatal(err)
	}
	vad, err := ear.platformVAD()
	if err != nil {
		t.Fatal(err)
	}
	defer vad.Close()
	s := &stream{vad: vad}
	for _, clip := range []struct {
		voice, text string
		gain        float32
		want        bool
	}{
		{"Tingting", "我想问一下今天的工作进展。", 1, true},
		{"Samantha", "The meeting is just around the corner.", 0.025, false},
		{"Tingting", "等一下。", 1, true},
		{"Samantha", "Stop please.", 1, true},
	} {
		pcm := sayPCM(t, clip.voice, clip.text)
		for i := range pcm {
			pcm[i] *= clip.gain
		}
		pcm = append(pcm, make([]float32, sampleRate)...)
		started := false
		rawRun, longest := 0, 0
		for len(pcm) > 0 {
			n := min(len(pcm), sampleRate/50)
			ev, _, done := s.consume(pcm[:n])
			pcm = pcm[n:]
			if vad.Speech() {
				rawRun += n
				longest = max(longest, rawRun)
			} else {
				rawRun = 0
			}
			if hasKind(ev, application.SpeechStarted) {
				started = true
			}
			if done {
				vad.Reset()
				s = &stream{vad: vad, levels: s.levels}
			}
		}
		t.Logf("%s gain %.3f onset %t longest raw VAD %d ms", clip.voice, clip.gain, started, longest*1000/sampleRate)
		if !clip.want && longest < onsetSamples {
			t.Fatal("quiet control did not exercise false activation")
		}
		if started != clip.want {
			t.Errorf("want onset %v", clip.want)
		}
	}
}
