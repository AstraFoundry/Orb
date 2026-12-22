package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/llm"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
	"orb.local/desktop/infrastructure/computer"
	"orb.local/orbd/infrastructure/keychain"
	models "orb.local/orbd/infrastructure/llm"
	"orb.local/orbd/infrastructure/realtime/cascade"
)

// The controls and the question are identical across revisions. The only
// source of the answer is a newly authorized JPEG of a disposable window.
type revisionWindow struct {
	redirectTrial
	pictures             [2][]byte
	lease                atomic.Uint64
	revision             atomic.Int32
	previews, unexpected atomic.Int32
}

func (w *revisionWindow) Read(context.Context) (computer.Window, error) {
	return computer.Window{ID: 9, App: "org.example.chart", Name: "Chart", W: 480, H: 320, Items: []computer.Item{{ID: 1, Role: "AXImage", Label: "swatch", W: 480, H: 320}}}, nil
}
func (w *revisionWindow) Invoke(context.Context, computer.Window, protocol.ComputerStep) error {
	w.unexpected.Add(1)
	return errors.New("read only")
}
func (w *revisionWindow) capture(context.Context, computer.Window) ([]byte, error) {
	return w.pictures[w.revision.Load()], nil
}
func (w *revisionWindow) Action(ctx context.Context, name string, arg any) (json.RawMessage, error) {
	switch name {
	case protocol.ActionWindowPreview:
		data, reason := w.desktop.PreviewReport(ctx, arg.(protocol.WindowPreview).Frame, w.capture)
		if len(data) > 0 {
			w.previews.Add(1)
		}
		return json.Marshal(protocol.ScreenSnapshot{Image: data, Reason: reason})
	case protocol.ActionComputer:
		p := arg.(protocol.ComputerStep)
		if p.Op == "prime" || p.Op == "observe" {
			return json.Marshal(w.desktop.Step(ctx, p))
		}
	}
	w.unexpected.Add(1)
	return nil, errors.New("outside read-only fixture")
}

func TestLiveWindowRevision(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_VISUAL_MODEL_IT") != "1" {
		t.Skip("opt-in disposable window inference")
	}
	profile := llm.Profile{ID: "deepseek", Kind: llm.OpenAICompatible, BaseURL: "https://api.deepseek.com", Model: "deepseek-flash", KeyRef: "brain/deepseek"}
	reg, err := models.NewRegistry([]llm.Profile{profile}, &keychain.Store{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	model, err := reg.Model(profile.ID)
	if err != nil {
		t.Fatal(err)
	}
	w := new(revisionWindow)
	w.hearing = make(chan application.HearingEvent, 4)
	for i, c := range []color.RGBA{{R: 255, A: 255}, {B: 255, A: 255}} {
		img := image.NewRGBA(image.Rect(0, 0, 480, 320))
		draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
		draw.Draw(img, image.Rect(80, 40, 400, 280), image.NewUniform(c), image.Point{}, draw.Src)
		var b bytes.Buffer
		if err := jpeg.Encode(&b, img, nil); err != nil {
			t.Fatal(err)
		}
		w.pictures[i] = b.Bytes()
	}
	w.desktop.Driver = w
	w.desktop.Sharing = w.lease.Load
	w.desktop.LiveCapture = w.capture
	w.desktop.Front = func(context.Context, computer.Window) bool { return true }
	w.desktop.Start(true)
	defer w.desktop.Stop()
	p := cascade.NewCustom(model, w, w)
	defer p.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	question := "Inspect the active window only. What color is the big rectangle in the center right now? Reply with only the color in English."
	verify := func(i int, want string) {
		t.Helper()
		w.revision.Store(int32(i))
		w.lease.Add(1)
		w.desktop.WarmWindow()
		before := w.previews.Load()
		r, err := realtime.OpenRuntime(ctx, p, realtime.Config{TextOnly: i == 0, Language: "en"}, nil, realtime.RuntimeOptions{Profile: realtime.Profile{Screen: "live", Language: "en"}, OptionalTools: map[string]realtime.ToolHandler{computerTool: computerSteps(w)}})
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		started := time.Now()
		if i == 0 {
			if err := r.SendText(question); err != nil {
				t.Fatal(err)
			}
		} else {
			w.hearing <- application.HearingEvent{Kind: application.SpeechStarted}
			w.hearing <- application.HearingEvent{Kind: application.SpeechFinal, Text: question}
		}
		var answer strings.Builder
	turn:
		for {
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case ev, ok := <-r.Events():
				if !ok || ev.Kind == realtime.Error || ev.Interrupted {
					t.Fatal("failed at", ev.FailureStage)
				}
				switch ev.Kind {
				case realtime.ResponseText:
					answer.WriteString(ev.Text)
				case realtime.ResponseDone:
					break turn
				}
			}
		}
		got := strings.ToLower(strings.Trim(answer.String(), " .!\n\t"))
		t.Logf("typed=%t previews=%d answer=%q elapsed=%s", i == 0, w.previews.Load()-before, got, time.Since(started))
		if got != want || w.previews.Load() <= before || w.unexpected.Load() != 0 {
			t.Errorf("expected %s from the current frame without input", want)
		}
	}
	verify(0, "red")
	w.lease.Add(1)
	w.desktop.ForgetPicture()
	verify(1, "blue")
}
