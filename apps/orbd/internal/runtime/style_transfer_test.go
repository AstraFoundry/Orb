package runtime

import (
	"context"
	"image"
	"slices"
	"strings"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/application/fakes"
	"orb.local/core/ink"
	"orb.local/core/realtime"
	"orb.local/orbd/infrastructure/realtime/cascade"
)

// Feed synthetic final transcripts through the voice path. The speech
// adapter produces dummy samples. Require delivery as well as paint,
// without treating audio length as evidence of the requested action.
func TestLiveStyleVoice(t *testing.T) {
	model := liveLayerModel(t)
	ctx, cancel := context.WithTimeout(t.Context(), 120*time.Second)
	defer cancel()
	h := &inkCommandHost{layerHost: newLayerHost()}
	ear, voice := &fakes.Hearing{}, &fakes.Speech{}
	p := cascade.NewCustom(model, ear, voice)
	defer p.Close()
	tool := computerSteps(h)
	rt, err := realtime.OpenRuntime(ctx, p, realtime.Config{Language: "zh-Hans"}, nil, realtime.RuntimeOptions{
		Profile:       realtime.Profile{Language: "zh-Hans", Screen: "on-demand"},
		OptionalTools: map[string]realtime.ToolHandler{computerTool: tool, realtime.AnnotateScreen: annotationTool(h, model, tool)},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	var prior ink.Stroke
	var colors [2]string
	for i, request := range []string{
		"嗯，在电脑屏幕上画一个国际象棋棋盘。",
		"不要黑白配色了，换成你觉得看起来舒服的一套颜色。",
		"怎么不说话？",
		"你把它改成棕色的。",
		"全部那样。",
	} {
		before, opens := h.snapshot()
		n := len(voice.Spoken())
		ear.Emit(application.HearingEvent{Kind: application.SpeechFinal, Text: request})
		var caption strings.Builder
		audio := 0
	turn:
		for {
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case ev, ok := <-rt.Events():
				if !ok || ev.Kind == realtime.Error || ev.Interrupted {
					t.Fatalf("turn %d failed at %s", i+1, ev.FailureStage)
				}
				switch ev.Kind {
				case realtime.ResponseText:
					caption.WriteString(ev.Text)
				case realtime.ResponseAudio:
					audio += len(ev.Audio)
				case realtime.ResponseDone:
					if err := rt.PlaybackStarted(ev.ResponseID); err != nil {
						t.Fatal(err)
					}
					if err := rt.PlaybackCompleted(ev.ResponseID); err != nil {
						t.Fatal(err)
					}
					break turn
				}
			}
		}
		frames, started := h.snapshot()
		delta := len(frames) - len(before)
		line := strings.TrimSpace(caption.String())
		t.Logf("turn=%d frames=%d audio_bytes=%d reply=%.120q", i+1, delta, audio, line)
		if line == "" || audio == 0 || strings.TrimSpace(strings.Join(voice.Spoken()[n:], "")) != line {
			t.Fatal("missing or inconsistent delivery")
		}
		if i == 2 && (delta != 0 || len(started) != len(opens)) {
			t.Fatal("a question about silence started an edit")
		}
		// A short follow-up can prompt clarification. It must never
		// erase the pattern, silently duplicate it or lose the new color.
		if delta == 0 {
			if i == 2 || i == 4 || i == 3 && slices.Contains(colors[:], "brown") {
				continue
			}
			t.Fatalf("turn %d produced no change", i+1)
		}
		if i != 0 && delta != 1 {
			t.Fatal("replacement exposed intermediate frames")
		}
		scene := frames[len(frames)-1]
		if scene.Preview != nil || len(scene.Marks) != 1 {
			t.Fatal("expected one settled grid")
		}
		current := scene.Marks[0]
		pair := styleGrid(t, current, 8, 8)
		if i > 0 {
			checkStyleChange(t, prior, current, map[string]string{colors[0]: pair[0], colors[1]: pair[1]})
		}
		if i == 1 && (pair == colors || slices.Contains(pair[:], "black") || slices.Contains(pair[:], "white")) {
			t.Fatal("did not change to a new palette without black and white")
		}
		if i >= 3 && !slices.Contains(pair[:], "brown") {
			t.Fatal("lost requested palette")
		}
		prior, colors = current, pair
	}
}

func TestLiveStyleTransfers(t *testing.T) {
	t.Run("plot", func(t *testing.T) {
		turn := styleTurns(t, "en")
		mark := turn("Draw a rectangular plotting grid with exactly six vertical black lines and four horizontal black lines, counting both borders. Give it a solid yellow background. No numbers, axes, or dots.", 1)[0]
		var xs, ys []int
		paths := openingPaths(mark)
		for _, p := range paths {
			if p.color != "black" || p.fill {
				continue
			}
			a, b := p.points[0], p.points[len(p.points)-1]
			if a.X == b.X {
				xs = append(xs, a.X)
			}
			if a.Y == b.Y {
				ys = append(ys, a.Y)
			}
		}
		slices.Sort(xs)
		slices.Sort(ys)
		if len(xs) != 6 || len(ys) != 4 {
			t.Fatalf("got %d vertical and %d horizontal lines", len(xs), len(ys))
		}
		current := turn("Use purple for all the grid lines, and leave the yellow paper alone.", 1)[0]
		checkStyleChange(t, mark, current, map[string]string{"black": "purple"})
		revised := openingPaths(current)
		for i, x := range xs {
			for j, y := range ys {
				if openingColor(revised, float64(x), float64(y)) != "purple" {
					t.Fatal("missing purple crossing")
				}
				if i < 5 && j < 3 && openingColor(revised, float64(x+xs[i+1])/2, float64(y+ys[j+1])/2) != "yellow" {
					t.Fatal("recolor obscured the background")
				}
			}
		}
	})
	t.Run("repeated", func(t *testing.T) {
		turn := styleTurns(t, "en")
		base := turn("Draw three separate solid disks in a horizontal row. The outer two are green and the middle one orange. No borders, labels or background.", 1)[0]
		paths := openingPaths(base)
		if len(paths) != 3 {
			t.Fatal("expected exactly three shapes")
		}
		var disks []image.Rectangle
		for _, path := range paths {
			if !path.fill {
				t.Fatal("expected filled disks")
			}
			var bounds image.Rectangle
			for _, p := range path.points {
				bounds = bounds.Union(image.Rect(p.X, p.Y, p.X+1, p.Y+1))
			}
			disks = append(disks, bounds)
		}
		slices.SortFunc(disks, func(a, b image.Rectangle) int { return a.Min.X - b.Min.X })
		for i, b := range disks {
			wanted := []string{"green", "orange", "green"}[i]
			x, y := float64(b.Min.X+b.Max.X-1)/2, float64(b.Min.Y+b.Max.Y-1)/2
			if i > 0 && b.Min.X < disks[i-1].Max.X || openingColor(paths, x, y) != wanted {
				t.Fatal("wrong initial arrangement")
			}
		}
		current := turn("Change both greens to magenta, keeping all positions and everything else fixed.", 1)[0]
		checkStyleChange(t, base, current, map[string]string{"green": "magenta"})
		corrected := turn("Actually, use blue for those two instead. Don't change the center.", 1)[0]
		checkStyleChange(t, current, corrected, map[string]string{"magenta": "blue"})
	})
}
