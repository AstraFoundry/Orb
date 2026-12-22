package control

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/runtime/preview"
	"orb.local/desktop/ui/shared/typography"
)

type voiceProbe struct {
	application.Orb
	toggles []bool
}

func (p *voiceProbe) Listen(on bool) { p.toggles = append(p.toggles, on) }

func TestControlSnapshot(t *testing.T) {
	typography.Register()
	for _, lang := range []application.Language{application.English, application.SimplifiedChinese} {
		probe := &voiceProbe{Orb: preview.New(lang, false)}
		store := runtime.New(probe)
		store.State.Voice = domain.Voice{}
		stopped := false
		store.ToggleComputer = func() { stopped = true }
		height := Height
		panel := Panel{Store: store, Resize: func(_ int, h int) { height = h }}
		draw := func(stage string) *ui.Tester {
			tt := ui.NewTesterWith(panel.View, Width, Height, ui.TesterOptions{Dark: lang == application.SimplifiedChinese})
			tt.Frame()
			tt.SetSize(Width, height)
			tt.Frame()
			if dir := os.Getenv("ORB_SNAPSHOT"); dir != "" {
				f, err := os.Create(filepath.Join(dir, "control-"+stage+"-"+string(lang)+".png"))
				if err != nil {
					t.Fatal(err)
				}
				if err := png.Encode(f, tt.Image()); err != nil {
					t.Fatal(err)
				}
				f.Close()
			}
			return tt
		}
		tt := draw("idle")
		stop, _ := tt.Find(store.Copy().Text(copy.ControlStop))
		if err := tt.Click(store.Copy().Text(copy.ControlVoice)); err != nil || len(probe.toggles) != 1 || !probe.toggles[0] {
			t.Fatal("Orb did not start listening", err)
		}
		store.State.Voice = domain.Voice{Phase: domain.VoiceHearing, Partial: "A live phrase"}
		hearing := draw("hearing")
		if _, ok := hearing.Find("A live phrase"); !ok {
			t.Fatal("missing live line")
		}
		if err := hearing.Click(store.Copy().Text(copy.ControlMute)); err != nil || len(probe.toggles) != 2 || probe.toggles[1] {
			t.Fatal("Orb did not stop listening", err)
		}
		store.State.Voice = domain.Voice{}
		if err := tt.Click(store.Copy().Text(copy.ControlStop)); err != nil || !stopped {
			t.Fatalf("stop: %v", err)
		}

		var submitted string
		panel.Draft = "  " + store.Copy().Text(copy.ControlPrompt) + "  "
		panel.Submit = func(v string) { submitted = v }
		tt = draw("draft")
		if err := tt.Click(store.Copy().Text(copy.ComposerSend)); err != nil || submitted != store.Copy().Text(copy.ControlPrompt) || panel.Draft != "" {
			t.Fatalf("submit: %v", err)
		}
		panel.Started = time.Now().Add(-time.Minute)
		store.State.Conversation = []domain.Turn{{Speaker: domain.SpeakerOrb, Text: strings.Repeat("A longer reply. ", 100), At: time.Now()}}
		draw("reply")
		if height <= Height || height > Height+50 {
			t.Fatalf("unbounded reply height %d", height)
		}
		store.State.Conversation = append(store.State.Conversation, domain.Turn{Speaker: domain.SpeakerUser, Text: "Next", At: time.Now()})
		draw("next")
		if height != Height {
			t.Fatal("stale reply during next turn")
		}
		panel.Op, panel.App, panel.Detail = "click", "Mail", "Send"
		if lang == application.SimplifiedChinese {
			panel.App, panel.Detail = "邮件", "发送"
		}
		approved := false
		panel.Decide = func(ok bool) { approved = ok }
		tt = draw("short")
		if r, ok := tt.Find(store.Copy().Text(copy.ControlStop)); !ok || r != stop {
			t.Fatalf("stop moved from %+v to %+v", stop, r)
		}
		if height != Height+reviewComposer {
			t.Fatal("one short decision must fit above the instruction row")
		}
		panel.Detail = "Open · Demo.mp4"
		if lang == application.SimplifiedChinese {
			panel.Detail = "打开 · Demo.mp4"
		}
		tt = draw("selection")
		if r, ok := tt.Find(store.Copy().Text(copy.ControlStop)); !ok || r != stop || height != Height+reviewComposer {
			t.Fatal("short selection did not fit on one row")
		}
		panel.Op, panel.App, panel.Detail = "select_text", "Writer", "Friday"
		if lang == application.SimplifiedChinese {
			panel.Detail = "星期五"
		}
		tt = draw("range")
		if r, ok := tt.Find(store.Copy().Text(copy.ControlStop)); !ok || r != stop || height != Height+reviewComposer {
			t.Fatal("short text selection expanded the decision")
		}
		if _, ok := tt.Find(panel.Detail); !ok {
			t.Fatal("missing selected text")
		}
		panel.Op, panel.App, panel.Detail = "focus", "ChatGPT", "Codex"
		tt = draw("focus")
		if _, ok := tt.Find(panel.Detail); !ok {
			t.Fatal("missing window title")
		}
		panel.Op = "type"
		panel.Detail = strings.Repeat("Discuss the meeting. ", 6)
		if lang == application.SimplifiedChinese {
			panel.Detail = "周日下午四点在公园见，期待见到你！"
		}
		tt = draw("review")
		if _, ok := tt.Find(store.Copy().Text(copy.ControlBrowse)); ok {
			t.Fatal("unsupported navigation approval offered")
		}
		label := store.Copy().Text(copy.ControlAllow)
		if r, ok := tt.Find(label); !ok || r.Y+r.H > float32(height) {
			t.Fatalf("approval outside panel: %+v", r)
		}
		if err := tt.Click(label); err != nil || !approved {
			t.Fatalf("approve: %v", err)
		}
		approved = false
		browsed := false
		panel.Op, panel.App, panel.Detail = "open_app", "Safari", "/Applications/Safari.app"
		panel.AllowNavigation = func() { browsed = true }
		tt = draw("browse")
		for _, key := range []copy.Key{copy.ControlBrowse, copy.ControlAllow, copy.ControlDecline, copy.ControlStop} {
			rect, ok := tt.Find(store.Copy().Text(key))
			if !ok || rect.X < 0 || rect.X+rect.W > float32(Width-inset) || rect.Y+rect.H > float32(height) {
				t.Fatalf("%s outside review: %+v", key, rect)
			}
		}
		if err := tt.Click(store.Copy().Text(copy.ControlBrowse)); err != nil || !browsed || approved {
			t.Fatalf("incorrect navigation scope: %v", err)
		}
	}
}

func TestCompactReviewAndSharing(t *testing.T) {
	typography.Register()
	store := runtime.New(preview.New(application.English, false))
	store.ShareFrames = true
	width, height := Width, Height
	panel := Panel{Store: store, Resize: func(w, h int) { width, height = w, h }}
	draw := func(stage string) *ui.Tester {
		tt := ui.NewTester(panel.View, width, height)
		tt.Frame()
		tt.SetSize(width, height)
		tt.Frame()
		if dir := os.Getenv("ORB_SNAPSHOT"); dir != "" {
			f, err := os.Create(filepath.Join(dir, "computer-"+stage+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
		}
		return tt
	}
	tt := draw("open")
	if err := tt.Click(store.Copy().Text(copy.ControlCollapse)); err != nil {
		t.Fatal(err)
	}
	tt = draw("compact")
	if width >= Width || !panel.Compact {
		t.Fatal(width)
	}
	panel.Decide = func(bool) {}
	panel.App = "Mail"
	panel.Op = "click"
	panel.Detail = "Send"
	draw("decision")
	if width != Width {
		t.Fatal("decision truncated")
	}
	panel.Decide = nil
	tt = draw("compact")
	if err := tt.Click(store.Copy().Text(copy.ControlExpand)); err != nil || panel.Compact {
		t.Fatal(err)
	}
}

func TestDraftCanWithdrawPendingReview(t *testing.T) {
	typography.Register()
	store := runtime.New(preview.New(application.English, false))
	panel := Panel{Store: store, Op: "click", App: "Mail", Detail: "Send"}
	panel.Decide = func(bool) { t.Fatal("typing must not approve a step") }
	var state []bool
	panel.Compose = func(active bool) {
		state = append(state, active)
		if active {
			panel.Decide = nil
		}
	}
	panel.Submit = func(value string) {
		if value != "change" || len(state) != 2 || !state[0] || state[1] {
			t.Fatalf("wrong submit state %v", state)
		}
	}
	h := Height
	panel.Resize = func(_, height int) { h = height }
	tt := ui.NewTester(panel.View, Width, h)
	tt.Frame()
	tt.SetSize(Width, h)
	tt.Frame()
	tt.ClickAt(140, float32(h-inset-20))
	tt.Type("change")
	tt.Frame()
	if panel.Decide != nil || panel.Draft != "change" {
		t.Fatalf("did not withdraw review: %v", state)
	}
	if err := tt.Click(store.Copy().Text(copy.ComposerSend)); err != nil || panel.Draft != "" {
		t.Fatal("submit", err)
	}
}
