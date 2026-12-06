package runtime

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFileMicDropsInterruptedPlayback(t *testing.T) {
	mic := &FileMic{}
	mic.Play([]float32{0.1, -0.1, 0.2})
	wait := mic.SealPlayback()
	mic.Flush()
	if err := wait(context.Background()); err == nil {
		t.Fatal("interrupted playback was acknowledged")
	}
}

func TestFileMicWritesACompletedReply(t *testing.T) {
	dir := t.TempDir()
	mic := &FileMic{Out: dir}
	mic.Play([]float32{0.25, -0.25, 0.5, -0.5})
	if err := mic.SealPlayback()(context.Background()); err != nil {
		t.Fatal(err)
	}
	matches, err := filepath.Glob(filepath.Join(dir, "reply-*.wav"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("replies %v, %v", matches, err)
	}
	info, err := os.Stat(matches[0])
	if err != nil || info.Size() < 44 {
		t.Fatalf("wav %v, %v", info, err)
	}
}

func TestParseFileMicLead(t *testing.T) {
	t.Setenv("ORB_E2E_LEAD", "1500ms")
	mic := ParseFileMic("a.aiff,b.aiff", t.TempDir())
	if mic == nil || len(mic.Utterances) != 2 || mic.Lead != 1500*time.Millisecond || mic.Gap != 9*time.Second {
		t.Fatalf("%+v", mic)
	}
	if ParseFileMic("", "") != nil {
		t.Fatal("empty speech spec created a microphone")
	}
}
