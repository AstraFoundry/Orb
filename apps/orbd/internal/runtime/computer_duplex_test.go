package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/llm"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
	"orb.local/desktop/infrastructure/computer"
	"orb.local/orbd/infrastructure/realtime/cascade"
)

// Exercise the actual voice cascade, runtime, tool dispatcher and desktop
// session. Only the model, audio endpoints and disposable window are scripted.
type redirectTrial struct {
	playing                     bool
	desktop                     computer.Session
	hearing                     chan application.HearingEvent
	review, cancelled, redirect chan struct{}
	input                       chan string
}

func (d *redirectTrial) Action(ctx context.Context, name string, args any) (json.RawMessage, error) {
	if name != protocol.ActionComputer {
		return nil, errors.New("wrong host action")
	}
	return json.Marshal(d.desktop.Step(ctx, args.(protocol.ComputerStep)))
}

func (*redirectTrial) Read(context.Context) (computer.Window, error) {
	return computer.Window{App: "Mail", ID: 1, Items: []computer.Item{{ID: 1, Role: "AXButton", Label: "Send"}}}, nil
}

func (d *redirectTrial) Invoke(_ context.Context, _ computer.Window, p protocol.ComputerStep) error {
	d.input <- p.Op
	return nil
}

func (d *redirectTrial) Open(context.Context, application.Language) (application.HearingStream, error) {
	return d, nil
}

func (d *redirectTrial) Events() <-chan application.HearingEvent { return d.hearing }

func (*redirectTrial) Close() error { return nil }

func (d *redirectTrial) Feed(pcm []float32) {
	if len(pcm) == 0 {
		return
	}
	// A final can arrive before the runtime has handled onset. Keep Feed
	// busy until the replacement starts. This must not block the runtime.
	d.hearing <- application.HearingEvent{Kind: application.SpeechFinal, Text: "Only show me where Send is."}
	select {
	case <-d.redirect:
	case <-time.After(2 * time.Second):
	}
}

func (*redirectTrial) Speak(context.Context, string, application.Language, string) (<-chan []float32, error) {
	audio := make(chan []float32, 1)
	audio <- []float32{0.5, -0.5}
	close(audio)
	return audio, nil
}

func (d *redirectTrial) Stream(_ context.Context, req llm.Request) (<-chan llm.Delta, error) {
	mode := "control"
	if len(req.Tools) == 1 && req.Tools[0].Name == "select_context" && strings.Contains(req.Messages[1].Content, "Only show me where Send is.") {
		mode = "guide"
	}
	if decision := fixtureDecision(req, mode); decision != nil {
		return decision, nil
	}
	last := req.Messages[len(req.Messages)-1]
	call := func(id, args string) llm.Delta {
		return llm.Delta{ToolCalls: []llm.ToolCall{{ID: id, Name: computerTool, Arguments: args}}}
	}
	var delta llm.Delta
	switch {
	case last.Role == "user" && last.Content == "Click Send.":
		delta = call("before", `{"op":"observe"}`)
		if d.playing {
			delta.Text = "Checking the button."
		}
	case last.ToolCallID == "before":
		delta = call("send", `{"op":"click","target":1}`)
	case last.Role == "user" && last.Content == "Only show me where Send is.":
		close(d.redirect)
		delta = call("after", `{"op":"observe"}`)
	case last.ToolCallID == "after":
		delta = call("show", `{"op":"highlight","target":1}`)
	case last.ToolCallID == "show":
		delta = llm.Delta{Text: "Here it is.", Done: true}
	default:
		return nil, errors.New("unexpected continuation")
	}
	ch := make(chan llm.Delta, 1)
	ch <- delta
	close(ch)
	return ch, nil
}

func TestComputerDuplexRedirectDuringReview(t *testing.T) {
	t.Run("silent", func(t *testing.T) { testComputerRedirect(t, false) })
	t.Run("speaking", func(t *testing.T) { testComputerRedirect(t, true) })
}

func testComputerRedirect(t *testing.T, playing bool) {
	d := &redirectTrial{
		playing: playing, hearing: make(chan application.HearingEvent, 1),
		review: make(chan struct{}), cancelled: make(chan struct{}),
		redirect: make(chan struct{}), input: make(chan string, 4),
	}
	d.desktop.Driver = d
	d.desktop.Review = func(ctx context.Context, _ computer.Review) bool {
		close(d.review)
		<-ctx.Done()
		close(d.cancelled)
		return false
	}
	d.desktop.Start(false)
	defer d.desktop.Stop()
	provider := cascade.NewCustom(d, d, d)
	defer provider.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	r, err := realtime.OpenRuntime(ctx, provider, realtime.Config{Language: "en"}, nil, realtime.RuntimeOptions{
		Arbitration: realtime.DefaultArbitrationPolicy(), Profile: realtime.Profile{Screen: "on-demand", Language: "en"},
		OptionalTools: map[string]realtime.ToolHandler{computerTool: computerSteps(d)},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.SendText("Click Send."); err != nil {
		t.Fatal(err)
	}
	select {
	case <-d.review:
	case <-ctx.Done():
		t.Fatal("no local decision")
	}
	if playing {
		for {
			select {
			case e, ok := <-r.Events():
				if !ok {
					t.Fatal("missing initial playback")
				}
				if e.Kind != realtime.ResponseAudio {
					continue
				}
				if err := r.PlaybackStarted(e.ResponseID); err != nil {
					t.Fatal(err)
				}
			case <-ctx.Done():
				t.Fatal("missing initial playback")
			}
			break
		}
	}
	if err := r.SendAudio([]byte{0, 64, 0, 192}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-d.redirect:
	default:
		t.Fatal("blocked microphone prevented the runtime from accepting speech")
	}
	select {
	case <-d.cancelled:
	case <-ctx.Done():
		t.Fatal("stale click still waiting")
	}
	for {
		select {
		case ev, ok := <-r.Events():
			if !ok || ev.Kind == realtime.Error {
				t.Fatal("replacement reply dropped", ev.Text)
			}
			if ev.Kind == realtime.ResponseAudio && len(ev.Audio) > 0 {
				if len(d.input) != 1 || <-d.input != "highlight" {
					t.Fatal("expected only a highlight")
				}
				return
			}
		case <-ctx.Done():
			t.Fatal("interruption also cancelled the replacement reply")
		}
	}
}

// The selected name must survive the real cascade and runtime without
// granting a foreground read, even when the profile allows priming.
type launchTrial struct{ redirectTrial }

func (*launchTrial) Stream(_ context.Context, req llm.Request) (<-chan llm.Delta, error) {
	if len(req.Tools) != 1 || req.Tools[0].Name != "select_context" {
		return nil, errors.New("unexpected planning call")
	}
	ch := make(chan llm.Delta, 1)
	ch <- llm.Delta{Done: true, ToolCalls: []llm.ToolCall{{Name: "select_context", Arguments: `{"mode":"launch","activate_app":"系统设置"}`}}}
	close(ch)
	return ch, nil
}

func TestComputerLaunchFromOrb(t *testing.T) {
	d := &launchTrial{}
	approved := make(chan computer.Review, 1)
	opened := make(chan computer.AppTarget, 1)
	target := computer.AppTarget{Front: 42, Name: "System Settings", Path: "/System/Applications/System Settings.app", Bundle: "com.apple.systempreferences"}
	d.desktop.ResolveApp = func(_ context.Context, name string) computer.AppTarget {
		if name == "系统设置" {
			return target
		}
		return computer.AppTarget{}
	}
	d.desktop.Review = func(_ context.Context, r computer.Review) bool { approved <- r; return true }
	d.desktop.OpenApp = func(_ context.Context, a computer.AppTarget, _ uint64) bool { opened <- a; return true }
	d.desktop.Start(false)
	defer d.desktop.Stop()
	p := cascade.NewCustom(d, d, d)
	defer p.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	tool := computerSteps(d)
	r, err := realtime.OpenRuntime(ctx, p, realtime.Config{Language: "zh-Hans", TextOnly: true}, nil, realtime.RuntimeOptions{
		Profile:       realtime.Profile{Screen: "live", Language: "zh-Hans"},
		OptionalTools: map[string]realtime.ToolHandler{computerTool: tool, realtime.AnnotateScreen: annotationTool(d, d, tool)},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err = r.SendText("打开系统设置。"); err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case ev, ok := <-r.Events():
			if !ok || ev.Kind == realtime.Error {
				t.Fatal("failed launch", ev)
			}
			if ev.Kind == realtime.ResponseText {
				if ev.Text != "已切到这个应用。" || len(approved) != 1 || len(opened) != 1 {
					t.Fatalf("unexpected result %q, reviews %d, opens %d", ev.Text, len(approved), len(opened))
				}
				if review := <-approved; review.Op != "open_app" || review.App != target.Name || review.Detail != target.Path || <-opened != target {
					t.Fatal(review)
				}
				return
			}
		case <-ctx.Done():
			t.Fatal("no verified launch")
		}
	}
}

func TestBlockedLaunchRequestsComputerSettings(t *testing.T) {
	for _, mode := range []string{"enabled route", "closed", "declined", "missing route", "navigation failed"} {
		t.Run(mode, func(t *testing.T) {
			page := setupPage()
			if mode == "missing route" {
				page = samplePage(7)
			}
			tools, host := openPageTools(t, page)
			host.connected = mode != "closed"
			host.result.OK = mode != "navigation failed"
			d := &launchTrial{}
			if mode == "declined" {
				d.desktop.ResolveApp = func(context.Context, string) computer.AppTarget {
					return computer.AppTarget{Front: 42, Name: "System Settings", Path: "/System/Applications/System Settings.app", Bundle: "com.apple.systempreferences"}
				}
				d.desktop.OpenApp = func(context.Context, computer.AppTarget, uint64) bool {
					t.Error("launched after refusal")
					return false
				}
				d.desktop.Review = func(context.Context, computer.Review) bool { return false }
				d.desktop.Start(false)
				defer d.desktop.Stop()
			}
			p := cascade.NewCustom(d, d, d)
			defer p.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			tools[computerTool] = computerSteps(d)
			tools[realtime.AnnotateScreen] = annotationTool(d, d, tools[computerTool])
			r, err := realtime.OpenRuntime(ctx, p, realtime.Config{Language: "zh-Hans", TextOnly: true}, nil, realtime.RuntimeOptions{
				Profile: realtime.Profile{Screen: "live", Language: "zh-Hans", Page: true}, OptionalTools: tools,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			if err = r.SendText("打开系统设置。"); err != nil {
				t.Fatal(err)
			}
			var line string
			for {
				select {
				case ev, ok := <-r.Events():
					if !ok || ev.Kind == realtime.Error {
						t.Fatal("incomplete", ev)
					}
					if ev.Kind == realtime.ResponseText {
						line += ev.Text
					}
					if ev.Kind == realtime.ResponseDone {
						if mode == "enabled route" || mode == "navigation failed" {
							if len(host.calls) != 1 || host.action != protocol.ActionPageTool || host.calls[0].Name != "go_to" || string(host.calls[0].Args) != `{"section":"computer_use"}` || host.calls[0].Version != 7 {
								t.Fatalf("%+v %q", host.calls, line)
							}
						} else if len(host.calls) > 0 {
							t.Fatal(host.calls)
						}
						switch mode {
						case "enabled route":
							if line != "在这里开启电脑控制后可以继续。" {
								t.Fatal(line)
							}
						case "declined":
							if line != "这一步没有获批，我已停下。" {
								t.Fatal(line)
							}
						default:
							if line != "请先开启电脑控制。" {
								t.Fatal(line)
							}
						}
						return
					}
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
			}
		})
	}
}
