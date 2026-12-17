//go:build linux && orbqta && orbbench

package runtime

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/llm"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
	"orb.local/desktop/infrastructure/computer"
	"orb.local/orbd/infrastructure/asr"
	"orb.local/orbd/infrastructure/hearing"
	models "orb.local/orbd/infrastructure/llm"
	"orb.local/orbd/infrastructure/realtime/cascade"
	"orb.local/orbd/infrastructure/speech"
	"orb.local/orbd/infrastructure/speechmodel"
)

// This driver has no app selectors, task templates or private application APIs.
type nativeTrial struct {
	*exercise
	decisions chan bool
	target    string
	discarded chan struct{}
	overlay   *rpc
}

// Count inference calls separately from the reviewed inputs. Never log
// model arguments or the contents of a proposed plan here.
func (n *nativeTrial) Stream(ctx context.Context, req llm.Request) (<-chan llm.Delta, error) {
	for _, tool := range req.Tools {
		if tool.Name == "check_draft" {
			fmt.Println("PLANNER check_draft")
		}
		props, _ := tool.Parameters["properties"].(map[string]any)
		if tool.Name == "computer_step" && props["changes"] != nil {
			fmt.Println("PLANNER multiline")
			break
		}
	}
	in, err := n.exercise.Stream(ctx, req)
	if err != nil || os.Getenv("ORB_BENCH_INK") != "1" {
		return in, err
	}
	out := make(chan llm.Delta, 16)
	go func() {
		defer close(out)
		chunks := 0
		for d := range in {
			if f := d.ArgumentFragment; f != nil {
				if chunks == 0 {
					fmt.Println("ARGUMENT_BEGIN", f.ID != "", f.Name == "computer_step")
				}
				chunks++
			}
			if d.Done || len(d.ToolCalls) > 0 {
				fmt.Println("MODEL_RESULT", len(d.ToolCalls), "fragments", chunks)
				for _, call := range d.ToolCalls {
					if call.Name != "computer_step" {
						continue
					}
					keys := []string{}
					dec := json.NewDecoder(strings.NewReader(call.Arguments))
					for {
						v, e := dec.Token()
						if e != nil {
							break
						}
						switch v {
						case "op", "seq", "phase", "width", "id", "tool", "color", "path", "anchor", "replace", "finish":
							keys = append(keys, v.(string))
						}
					}
					fmt.Println("ARGUMENT_FIELDS", strings.Join(keys, ","))
				}
			}
			select {
			case <-ctx.Done():
				return
			case out <- d:
			}
		}
	}()
	return out, nil
}

func (n *nativeTrial) Read(ctx context.Context) (computer.Window, error) {
	v, err := n.web.call(object{"op": "read"})
	return v.Window, err
}
func (n *nativeTrial) Invoke(ctx context.Context, w computer.Window, p protocol.ComputerStep) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	fmt.Println("INPUT_BEGIN", p.Op)
	defer fmt.Println("INPUT_END", p.Op)
	var it computer.Item
	if p.Target > 0 {
		it = w.Items[p.Target-1]
		n.target = it.Label
	}
	var to computer.Item
	if p.To > 0 {
		to = w.Items[p.To-1]
	}
	if p.Op == "click" && it.Role == "toggle button" && it.Value != "" {
		selected := ""
		for _, field := range w.Items {
			if field.Focused && field.SelectedText != "" {
				selected = field.SelectedText
			}
		}
		_, err := n.web.call(object{"op": "toggle", "id": w.ID, "label": it.Label, "state": it.Value, "selected": selected, "rect": []int{it.X, it.Y, it.W, it.H}})
		return err
	}
	text := p.Text
	if field, span := computer.TextSpan(w, p); span {
		if p.Op == "replace" {
			fmt.Println("RANGE_BYTES", len(p.Old), len(p.Text))
		}
		_, err := n.web.call(object{"op": "select_span", "id": w.ID, "before": field.Value, "old": p.Old, "rect": []int{field.X, field.Y, field.W, field.H}})
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if p.Op == "select_text" {
			return nil
		}
		p.Op = "type"
	} else if p.Op == "replace" {
		for _, f := range w.Items {
			if f.Focused && f.Role != "AXSpinButton" && (p.Target == 0 || f.ID == p.Target) && strings.Count(f.Value, p.Old) == 1 {
				text = strings.Replace(f.Value, p.Old, p.Text, 1)
			}
		}
	}
	_, err := n.web.call(object{"op": p.Op, "navigation": p.Op == "key" && protocol.NavigationKey(p.Key), "dy": computer.ScrollDistance(w, p), "reset": p.Reset, "id": w.ID, "rect": []int{it.X, it.Y, it.W, it.H}, "to": []int{to.X + to.W/2, to.Y + to.H/2}, "text": text, "color": p.Color, "background": p.Background, "key": p.Key})
	return err
}
func (n *nativeTrial) Action(ctx context.Context, name string, a any) (json.RawMessage, error) {
	if name == protocol.ActionDiscardInk {
		n.desktop.DiscardInk(ctx, a.(protocol.WindowPreview).Frame)
		if n.discarded != nil {
			select {
			case n.discarded <- struct{}{}:
			case <-ctx.Done():
			}
		}
		return json.RawMessage("{}"), nil
	}
	if name == protocol.ActionWindowPreview {
		var data []byte
		if os.Getenv("ORB_BENCH_PIXELS") == "1" {
			start := time.Now()
			data = n.desktop.Preview(ctx, a.(protocol.WindowPreview).Frame, computer.WindowJPEG)
			fmt.Println("WINDOW_JPEG", len(data), time.Since(start).Milliseconds())
		}
		return json.Marshal(protocol.ScreenSnapshot{Image: data})
	}
	p := a.(protocol.ComputerStep)
	fmt.Println("STEP_BEGIN", p.Op)
	n.target = ""
	r := n.desktop.Step(ctx, p)
	if n.overlay != nil && (r.Status == "stopped" || r.Status == "cleared" || r.Status == "highlighted" && p.Reset) {
		if _, err := n.overlay.call(object{"clear": true}); err != nil {
			return nil, err
		}
		fmt.Println("LAYER CLEARED")
	}
	if r.Frame != "" {
		fmt.Println("DIALOG", r.Dialog)
	}
	fmt.Println("STEP", p.Op, p.Target, r.App, r.Status, "reset", p.Reset, "target", n.target)
	if p.Op == "note" || p.Op == "arrow" || p.Op == "circle" || p.Op == "highlight" {
		fmt.Printf("INK color=%q background=%q text=%q to=%d\n", p.Color, p.Background, p.Text, p.To)
	}
	return json.Marshal(r)
}
func TestNativeDesktop(t *testing.T) {
	if os.Getenv("ORB_TEST_DISPLAY") == "" || os.Getenv("ORB_TEST_DISPLAY") != os.Getenv("DISPLAY") {
		t.Skip("requires disposable desktop")
	}
	in := bufio.NewScanner(os.Stdin)
	if !in.Scan() {
		t.Fatal("key required")
	}
	key := strings.TrimSpace(in.Text())
	reg, err := models.NewRegistry([]llm.Profile{{ID: "deepseek", Kind: llm.OpenAICompatible, BaseURL: "https://api.deepseek.com", Model: "deepseek-flash", KeyRef: "brain/deepseek"}}, benchCredential(key), nil)
	if err != nil {
		t.Fatal("registry")
	}
	m, err := reg.Model("deepseek")
	if err != nil {
		t.Fatal("model")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	l := &lane{web: helper(ctx, "desktop.py"), model: m, clips: map[string][]float32{}}
	defer l.web.close()
	l.setupAudio(t, ctx, key)
	n := &nativeTrial{exercise: &exercise{lane: l, track: &track{data: object{}, start: time.Now()}, events: make(chan application.HearingEvent, 128)}, decisions: make(chan bool)}
	language := "en"
	if os.Getenv("ORB_NATIVE_SPEAKER") == "zh" {
		language = string(application.SimplifiedChinese)
	}
	if os.Getenv("ORB_NATIVE_SPEAKER") == "en" {
		l.english = true
	}
	n.desktop.Driver = n
	if os.Getenv("ORB_BENCH_PIXELS") == "1" {
		n.desktop.Sharing = func() uint64 { return 1 }
		if os.Getenv("ORB_BENCH_INK") == "1" {
			overlay := helper(ctx, "ink_linux.py")
			defer overlay.close()
			n.overlay = overlay
			bindNativeInk(ctx, &n.desktop, overlay)
		}
	}
	n.desktop.Front = func(ctx context.Context, w computer.Window) bool {
		id, err := exec.CommandContext(ctx, "xdotool", "getactivewindow").Output()
		return err == nil && strings.TrimSpace(string(id)) == fmt.Sprint(w.ID)
	}
	n.desktop.Capture = computer.GuardedCapture(n, n.desktop.Front)
	n.desktop.Review = func(c context.Context, r computer.Review) bool {
		fmt.Println("REVIEW", r.Op, r.Detail)
		select {
		case <-c.Done():
			fmt.Println("REVIEW_END cancelled")
			return false
		case ok := <-n.decisions:
			if ok {
				n.desktop.ApproveInput()
			}
			fmt.Println("REVIEW_END", ok)
			return ok
		}
	}
	mode := "on-demand"
	if os.Getenv("ORB_LIVE") == "1" {
		mode = "live"
	}
	n.desktop.Start(mode == "live")
	defer n.desktop.Stop()
	provider := cascade.NewCustom(n, n.recognizer(), n)
	defer provider.Close()
	tool := computerSteps(n)
	run := tool.Run
	tool.Run = func(ctx context.Context, raw json.RawMessage) (any, error) {
		result, err := run(ctx, raw)
		if item, ok := proposalProblem(raw, result); ok {
			fmt.Println("PROPOSAL_ISSUE", item.Op, item.Reason)
		}
		return result, err
	}
	r, err := realtime.OpenRuntime(ctx, provider, realtime.Config{Language: language, TextOnly: os.Getenv("ORB_SPEECH") != "1", Instructions: "The shared desktop is an isolated Linux test session."}, nil, realtime.RuntimeOptions{Arbitration: realtime.DefaultArbitrationPolicy(), Profile: realtime.Profile{Language: language, Screen: mode, Model: "deepseek-flash"}, OptionalTools: map[string]realtime.ToolHandler{computerTool: tool}})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	go func() {
		playing := ""
		probe := os.Getenv("ORB_BENCH_SIGNAL") == "1"
		var clock playoutClock
		// The cloud can synthesize faster than the speaker plays. A
		// generation receipt must not dismiss a still interruptible reply.
		var drain, overlap <-chan time.Time
		for {
			var e realtime.Event
			select {
			case <-ctx.Done():
				return
			case <-overlap:
				overlap = nil
				fmt.Println("OVERLAP_READY")
			case <-drain:
				drain, overlap = nil, nil
				clock.report()
				_ = r.PlaybackCompleted(playing)
				playing = ""
				fmt.Println(" DONE false")
				continue
			case ev, ok := <-r.Events():
				if !ok {
					return
				}
				e = ev
			}
			switch e.Kind {
			case realtime.SpeechStarted:
				fmt.Println("ONSET")
			case realtime.PlaybackDuck:
				fmt.Println("DUCK")
			case realtime.PlaybackUnduck:
				fmt.Println("RESUME", e.Outcome)
			case realtime.ResponseAudio:
				if playing != e.ResponseID {
					drain, overlap = nil, nil
					if probe {
						clock.report()
					}
					playing = e.ResponseID
					fmt.Println("AUDIO")
					_ = r.PlaybackStarted(playing)
				}
				if probe {
					signal, trigger := clock.add(time.Now(), e.Audio)
					if signal >= 0 {
						fmt.Println("SIGNAL_MS", signal.Milliseconds())
					}
					if !trigger.IsZero() {
						overlap = time.After(time.Until(trigger))
					}
				}
			case realtime.TranscriptPartial:
				fmt.Println("PARTIAL", e.Text)
			case realtime.TranscriptFinal:
				fmt.Println("HEARD", e.Text)
			case realtime.ResponseProgress:
				fmt.Println("PROGRESS", e.Text)
			case realtime.ResponseText:
				fmt.Print(e.Text)
			case realtime.ResponseDone:
				if probe && playing == e.ResponseID && !e.Interrupted {
					fmt.Println("GENERATED")
					drain = time.After(max(0, time.Until(clock.until)))
					continue
				}
				if playing == e.ResponseID && !e.Interrupted {
					_ = r.PlaybackCompleted(playing)
				}
				fmt.Println(" DONE", e.Interrupted)
			case realtime.PlaybackFlush:
				fmt.Println("FLUSH")
				if probe && playing == e.ResponseID {
					drain, overlap = nil, nil
					playing = ""
					clock.report()
				}
			case realtime.Error:
				fmt.Println("ERROR", e.Text)
			}
		}
	}()
	var stopAudio context.CancelFunc
	defer func() {
		if stopAudio != nil {
			stopAudio()
		}
	}()
	fmt.Println("READY")
	for in.Scan() {
		line := in.Text()
		switch line {
		case "quit":
			return
		case "yes", "no":
			select {
			case n.decisions <- line == "yes":
			case <-time.After(time.Second):
				fmt.Println("expired")
			}
		case "stop":
			r.Interrupt()
		case "view":
			w, err := n.Read(ctx)
			fmt.Println(w.Name, err)
			for _, it := range w.Items {
				fmt.Printf("%d %s | ", it.ID, it.Label)
			}
			fmt.Println()
		default:
			if strings.HasPrefix(line, "prepare ") {
				nativeClip(l, line[8:])
				fmt.Println("CLIP READY")
				continue
			}
			if strings.HasPrefix(line, "voice ") {
				clip := nativeClip(l, line[6:])
				fmt.Println("CLIP_MS", len(clip)/16)
				if stopAudio != nil {
					stopAudio()
				}
				audioCtx, cancelAudio := context.WithCancel(ctx)
				stopAudio = cancelAudio
				go feed(audioCtx, r, clip, time.Now())
			} else if err := r.SendText(line); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// Use the catalog digest, the production speech.cpp client and a resident
// worker. This path never sends the microphone recording to the chat model.
func nativeWorkerEar(t *testing.T, ctx context.Context, path string) *hearing.Ear {
	t.Helper()
	verifyBenchWeights(t, path, "ASR", speechmodel.IDQwenASR06B, speechmodel.IDQwenASR17B)
	worker, err := asr.Start(ctx, os.Getenv("ORB_SPEECH_WORKER"), path)
	if err != nil {
		t.Fatal(err)
	}
	return hearing.QTAWorkerEar(worker, func() hearing.QTAActivity {
		v := &nativeActivity{rpc: helper(ctx, "audio.py", "vad")}
		v.Reset()
		return v
	})
}

type nativeActivity struct {
	*rpc
	speech bool
}

func (v *nativeActivity) Accept(samples []float32) {
	res, err := v.call(object{"audio": protocol.PCMFrame(protocol.AudioIn, samples)[1:]})
	if err != nil {
		panic(err)
	}
	v.speech = res.Speech
}
func (v *nativeActivity) Speech() bool { return v.speech }
func (v *nativeActivity) Reset() {
	if _, err := v.call(object{"reset": true}); err != nil {
		panic(err)
	}
	v.speech = false
}
func (v *nativeActivity) Close() { v.close() }

// A vertical bar inserts a 640 ms pause within one paced PCM stream.
// Both sides use the same speaker. No text is sent to the runtime.
func nativeClip(l *lane, utterance string) []float32 {
	var pcm []float32
	for i, clause := range strings.Split(utterance, "|") {
		if i > 0 {
			pcm = append(pcm, make([]float32, 16000*640/1000)...)
		}
		pcm = append(pcm, l.clip(strings.TrimSpace(clause))...)
	}
	return pcm
}

func verifyBenchWeights(t *testing.T, path, kind, small, large string) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.New()
	n, err := io.Copy(h, f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}

	for _, a := range speechmodel.AllCatalogs() {
		if (a.ID == small || a.ID == large) && a.Size == n && a.SHA256 == fmt.Sprintf("%x", h.Sum(nil)) {
			fmt.Println(kind, a.Name)
			return
		}
	}
	t.Fatal(kind, "weights do not match Orb's pinned catalog")
}

// Only the assistant's voice changes. The microphone fixture and speaker
// stay fixed. No cloud fallback can mask local worker failure.
func (l *lane) setupReplyVoice(t *testing.T) {
	t.Helper()
	if path := os.Getenv("ORB_TTS_GGUF"); path != "" {
		verifyBenchWeights(t, path, "TTS", speechmodel.IDQwenTTS06B, speechmodel.IDQwenTTS17B)
		l.voice = &speech.QwenLocal{Locate: func() string { return os.Getenv("ORB_SPEECH_WORKER") }}
		l.voiceFile = path
	}
}
