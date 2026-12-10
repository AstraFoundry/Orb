//go:build darwin

package audio

import (
	"testing"

	"orb.local/core/application"
)

func TestDuplexIdle(t *testing.T) {
	d := New()
	if d.Problem() != "" {
		t.Fatal(d.Problem())
	}
	if d.Playing() {
		t.Fatal("playing before start")
	}
	d.Play(nil)
	d.Flush()
	d.SetPlaybackGain(0.25)
	d.SetPlaybackGain(1)
	lv := d.Levels()
	if lv.Mic.Level != 0 || lv.Speaker.Level != 0 {
		t.Fatalf("levels %+v", lv)
	}
	_ = Status()
	var _ application.AudioDuplex = d
}
