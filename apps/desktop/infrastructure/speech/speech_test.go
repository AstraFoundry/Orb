package speech

import (
	"context"
	"testing"
	"time"

	"orb.local/core/application"
)

func TestDetectLanguage(t *testing.T) {
	if got := DetectLanguage("Hello", application.English); got != application.English {
		t.Fatalf("en = %s", got)
	}
	if got := DetectLanguage("你好", application.English); got != application.SimplifiedChinese {
		t.Fatalf("zh = %s", got)
	}
	if got := DetectLanguage("See 你好", application.English); got != application.SimplifiedChinese {
		t.Fatalf("mixed = %s", got)
	}
	if got := DetectLanguage("Hello", ""); got != application.English {
		t.Fatalf("hint empty = %s", got)
	}
}

func TestSpeakerID(t *testing.T) {
	if speakerID("af_sarah", application.English) != 0 {
		t.Fatal("af_sarah should map to af_maple")
	}
	if speakerID("", application.SimplifiedChinese) != 3 {
		t.Fatal("chinese default")
	}
	if speakerID("af_sarah", application.SimplifiedChinese) != 3 {
		t.Fatal("chinese should not keep the english default name")
	}
	if speakerID("zf_001", application.English) != 3 {
		t.Fatal("explicit zf_001")
	}
	if speakerID("7", application.English) != 7 {
		t.Fatal("numeric sid")
	}
}

func TestEmitChunks(t *testing.T) {
	samples := make([]float32, playbackRate) // 1 s
	for i := range samples {
		samples[i] = 0.1
	}
	ctx := context.Background()
	ch := make(chan []float32, 16)
	go func() {
		emitChunks(ctx, samples, ch)
		close(ch)
	}()
	n := 0
	var total int
	for c := range ch {
		if len(c) == 0 || len(c) > chunkSamples {
			t.Fatalf("chunk len %d", len(c))
		}
		n++
		total += len(c)
	}
	if n != 10 || total != len(samples) {
		t.Fatalf("chunks %d samples %d", n, total)
	}
}

func TestEmitChunksHonorsCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ch := make(chan []float32)
	done := make(chan struct{})
	go func() {
		emitChunks(ctx, make([]float32, playbackRate), ch)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("emit did not return")
	}
}
