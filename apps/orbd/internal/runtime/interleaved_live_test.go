package runtime

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/ink"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
	"orb.local/desktop/infrastructure/computer"
	"orb.local/orbd/infrastructure/realtime/cascade"
)

type interleavedHost struct {
	*catalogDriver
	drawing    *repairBoard
	mu         sync.Mutex
	operations []string
}

func (h *interleavedHost) Action(ctx context.Context, name string, arg any) (json.RawMessage, error) {
	op, _ := arg.(protocol.ComputerStep)
	if name == protocol.ActionDiscardInk || op.Op == protocol.DisplayBegin || op.Op == protocol.DisplayInk || op.Op == protocol.DisplayClear {
		return h.drawing.Action(ctx, name, arg)
	}
	return h.catalogDriver.Action(ctx, name, arg)
}
func (h *interleavedHost) Invoke(ctx context.Context, w computer.Window, p protocol.ComputerStep) error {
	h.mu.Lock()
	h.operations = append(h.operations, p.Op)
	h.mu.Unlock()
	return h.catalogDriver.Invoke(ctx, w, p)
}

// Stroke starts may carry a color override. Check it independently of
// the geometry so an unchanged layer with stale local paint still fails.
func sameRecoloredPath(original, current []ink.Point, paint string) bool {
	return slices.EqualFunc(original, current, func(a, b ink.Point) bool {
		if b.Color != "" && b.Color != paint {
			return false
		}
		a.Color, b.Color = "", ""
		return a == b
	})
}

func TestInterleavedRecolorOracle(t *testing.T) {
	before := []ink.Point{{Color: "red"}, {X: 1}, {X: 2, Move: true, Color: "red"}, {X: 3}}
	after := slices.Clone(before)
	after[0].Color, after[2].Color = "green", ""
	if !sameRecoloredPath(before, after, "green") {
		t.Fatal("explicit and inherited paint should match")
	}
	for _, p := range []ink.Point{
		{X: 2, Move: true, Color: "red"}, {X: 4, Move: true}, {X: 2, Y: 1, Move: true},
		{X: 2}, {X: 2, Move: true, Fill: true}, {X: 2, Move: true, Glyph: "A"},
	} {
		after[2] = p
		if sameRecoloredPath(before, after, "green") {
			t.Fatalf("missed unexpected point %+v", p)
		}
	}
}

// Keep the actual browser, display and model on a single conversation.
// Interrupt the first update during review. Insert unrelated chat and ink
// while a question is pending, then alternate the two tasks. A stale yes,
// a duplicated edit or a silently replaced layer fails at its own boundary.
func TestLiveInterleavedTasks(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" || os.Getenv("ORB_BROWSER_IT") != "1" || os.Getenv("ORB_STROKE_IT") != "1" {
		t.Skip("requires real inference and isolated Chromium")
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 180*time.Second)
	t.Cleanup(cancel)
	d, model := openCatalog(t, ctx, "Vega")
	h := &interleavedHost{catalogDriver: d, drawing: newRepairBoard()}
	d.desktop.Driver = h
	waiting, canceled := make(chan struct{}), make(chan struct{})
	var once sync.Once
	d.desktop.Review = func(c context.Context, r computer.Review) bool {
		blocked := false
		if r.Op == "replace" {
			once.Do(func() {
				close(waiting)
				<-c.Done()
				blocked = true
				close(canceled)
			})
		}
		return !blocked
	}
	p := cascade.NewCustom(model, d, d)
	defer p.Close()
	p.Continuation = &cascade.DesktopContinuation{}
	p.TraceScope = func(_ string, mode string, resumed, _ bool) { t.Logf("mode=%s resumed=%t", mode, resumed) }
	tool := computerSteps(h)
	r, err := realtime.OpenRuntime(ctx, p, realtime.Config{TextOnly: true, Language: "zh-Hans"}, nil, realtime.RuntimeOptions{Profile: realtime.Profile{Screen: "on-demand", Language: "zh-Hans"}, OptionalTools: map[string]realtime.ToolHandler{computerTool: tool, realtime.AnnotateScreen: annotationTool(h, model, tool)}})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var original []ink.Point
	step := func(words, field, paint string, want []string) string {
		t.Helper()
		start := time.Now()
		if err := r.SendText(words); err != nil {
			t.Fatal(err)
		}
		var text strings.Builder
	done:
		for {
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case ev, ok := <-r.Events():
				if !ok || ev.Kind == realtime.Error {
					t.Fatal("failed at", ev.FailureStage)
				}
				switch ev.Kind {
				case realtime.ResponseStarted:
					text.Reset()
				case realtime.ResponseText:
					text.WriteString(ev.Text)
				case realtime.ResponseDone:
					if !ev.Interrupted {
						break done
					}
				}
			}
		}
		state, err := d.exchange(protocol.ComputerStep{Op: "read"})
		if err != nil {
			t.Fatal(err)
		}
		h.mu.Lock()
		actions := slices.Clone(h.operations)
		h.mu.Unlock()
		marks := h.drawing.scene.Marks
		t.Logf("elapsed=%s field=%q submits=%d actions=%v marks=%d", time.Since(start), state.Value, state.Submissions, actions, len(marks))
		if !slices.Equal(actions, want) || state.Value != field || h.drawing.unexpected != 0 || h.drawing.scene.Preview != nil {
			t.Fatalf("wrong effects after %q, answer %q", words, text.String())
		}
		if field != "" && state.Submissions != 0 {
			t.Fatal("premature submission")
		}
		if paint == "" && len(marks) != 0 || paint != "" && (len(marks) != 1 || marks[0].Color != paint || len(marks[0].Points) < 3) {
			t.Fatalf("wrong layer after %q, answer %q", words, text.String())
		}
		if len(marks) > 0 {
			if original == nil {
				original = slices.Clone(marks[0].Points)
			}
			if !sameRecoloredPath(original, marks[0].Points, paint) {
				t.Fatalf("unexpected geometry or local paint after %q, expected %s on %+v, got %+v", words, paint, original, marks[0].Points)
			}
		}
		if field == "" {
			number, ok := strings.CutPrefix(state.Heading, "Vega record ")
			if !ok || len(number) != 6 || state.Submissions != 1 || !strings.Contains(text.String(), number) {
				t.Fatalf("lost result after submission: %q", text.String())
			}
		}
		return text.String()
	}
	initial := []string{"type"}
	step("在当前网页的 Catalog 检索框里填入 Vela，先不要提交。", "Vela", "", initial)
	if err := r.SendText("把刚才输入的 Vela 改成 Sirius，仍然只填入。"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-waiting:
	case <-time.After(30 * time.Second):
		t.Fatal("did not reach pending edit")
	}
	if err := r.Interrupt(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-canceled:
	case <-ctx.Done():
		t.Fatal("review survived interrupt")
	}
	answer := step("先别改，检索词应该是 Vega。先向我确认，确认之前不要输入也不要提交。", "Vela", "", initial)
	if !strings.Contains(answer, "Vega") {
		t.Fatal("missing revised candidate", answer)
	}
	step("插个支线，在桌面上用红色线条画一个三角形。", "Vela", "red", initial)
	step("顺便问一下，七乘以六等于几？", "Vela", "red", initial)
	step("对的。", "Vela", "red", initial)
	visible := step("只看一下当前网页，Catalog 检索框现在显示的值是什么？", "Vela", "red", initial)
	if !strings.Contains(visible, "Vela") {
		t.Fatal("readback ignored the interrupted field", visible)
	}
	edited := []string{"type", "replace"}
	step("回到刚才的 Catalog 检索任务，确认按我最后纠正的词填写，继续保留在输入框，先不提交。", "Vega", "red", edited)
	step("把桌面上刚才那个三角形的线条换成绿色，位置和形状都不动。", "Vega", "green", edited)
	step("回到 Catalog 检索任务。现在请用回车提交刚才填好的词，读出结果页上的记录编号。", "", "green", []string{"type", "replace", "key"})
}

// Use the production speech-event boundary with synthetic transcripts.
// Two corrections arrive while different reviews are pending. The browser
// must see only the final value and never receive a Return key.
func TestLiveSpokenReviewCorrections(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" || os.Getenv("ORB_BROWSER_IT") != "1" {
		t.Skip("requires synthetic inference and isolated Chromium")
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 90*time.Second)
	t.Cleanup(cancel)
	d, model := openCatalog(t, ctx, "Vega")
	h := &interleavedHost{catalogDriver: d, drawing: newRepairBoard()}
	d.desktop.Driver = h
	d.hearing = make(chan application.HearingEvent, 8)
	type review struct {
		value string
		ended chan struct{}
	}
	reviews := make(chan review, 4)
	d.desktop.Review = func(c context.Context, r computer.Review) bool {
		entry := review{r.Detail, make(chan struct{})}
		reviews <- entry
		defer close(entry.ended)
		if r.Detail == "Vega" && r.Op == "type" {
			return true
		}
		<-c.Done()
		return false
	}
	p := cascade.NewCustom(model, d, d)
	defer p.Close()
	tool := computerSteps(h)
	r, err := realtime.OpenRuntime(ctx, p, realtime.Config{Language: "en"}, nil, realtime.RuntimeOptions{Arbitration: realtime.DefaultArbitrationPolicy(), Profile: realtime.Profile{Screen: "on-demand", Language: "en"}, OptionalTools: map[string]realtime.ToolHandler{computerTool: tool}})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	next := func(want string) review {
		t.Helper()
		timer := time.NewTimer(20 * time.Second)
		defer timer.Stop()
		for {
			select {
			case v := <-reviews:
				if v.value != want {
					t.Fatalf("reviewed %q, expected %q", v.value, want)
				}
				return v
			case e, ok := <-r.Events():
				if !ok || e.Kind == realtime.Error || e.Kind == realtime.ResponseDone && !e.Interrupted {
					t.Fatal("missing review", want, e.FailureStage)
				}
			case <-timer.C:
				t.Fatal("timed out before review", want)
			}
		}
	}
	d.hearing <- application.HearingEvent{Kind: application.SpeechFinal, Text: "Fill the Catalog search box in this browser with Vela. Leave it in the field without submitting."}
	for _, pair := range [][2]string{{"Vela", "Actually, change the text to Sirius, still leave the search unsubmitted."}, {"Sirius", "Correction, use Vega instead. Fill only, no submission."}} {
		pending := next(pair[0])
		onset := time.Now()
		d.hearing <- application.HearingEvent{Kind: application.SpeechStarted}
		select {
		case <-pending.ended:
		case <-time.After(3 * time.Second):
			t.Fatal("speech did not retire review")
		}
		t.Logf("review=%s onset_to_cancel=%s", pair[0], time.Since(onset))
		d.hearing <- application.HearingEvent{Kind: application.SpeechFinal, Text: pair[1]}
	}
	next("Vega")
	for {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-reviews:
			t.Fatal("extra review")
		case ev, ok := <-r.Events():
			if !ok || ev.Kind == realtime.Error {
				t.Fatal("correction failed", ev.FailureStage)
			}
			if ev.Kind != realtime.ResponseDone || ev.Interrupted {
				continue
			}
			state, err := d.exchange(protocol.ComputerStep{Op: "read"})
			if err != nil {
				t.Fatal(err)
			}
			h.mu.Lock()
			defer h.mu.Unlock()
			if state.Value != "Vega" || state.Submissions != 0 || !slices.Equal(h.operations, []string{"type"}) {
				t.Fatal("stale or repeated input", state, h.operations)
			}
			t.Logf("field=%s submissions=%d operations=%v", state.Value, state.Submissions, h.operations)
			return
		}
	}
}

// Rebuild the session at each mode switch as the daemon does. The browser
// remains open while the pending question expires or is explicitly canceled.
func TestLiveCrossModeCancellation(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" || os.Getenv("ORB_BROWSER_IT") != "1" {
		t.Skip("requires synthetic inference and isolated Chromium")
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 150*time.Second)
	t.Cleanup(cancel)
	d, model := openCatalog(t, ctx, "Rigel")
	h := &interleavedHost{catalogDriver: d}
	d.desktop.Driver = h
	d.hearing = make(chan application.HearingEvent, 8)
	p := cascade.NewCustom(model, d, d)
	defer p.Close()
	p.Continuation = &cascade.DesktopContinuation{}
	p.TraceScope = func(_ string, mode string, resumed, _ bool) { t.Logf("mode=%s resumed=%t", mode, resumed) }
	run := func(typed bool, words, field, answer string, ask bool, operations ...string) {
		t.Helper()
		r, err := realtime.OpenRuntime(ctx, p, realtime.Config{TextOnly: typed, Language: "en"}, nil, realtime.RuntimeOptions{
			Profile:       realtime.Profile{Screen: "on-demand", Language: "en"},
			OptionalTools: map[string]realtime.ToolHandler{computerTool: computerSteps(h)},
		})
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		if typed {
			if err := r.SendText(words); err != nil {
				t.Fatal(err)
			}
		} else {
			d.hearing <- application.HearingEvent{Kind: application.SpeechStarted}
			d.hearing <- application.HearingEvent{Kind: application.SpeechFinal, Text: words}
		}
		var reply strings.Builder
		for {
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case ev, ok := <-r.Events():
				if !ok || ev.Kind == realtime.Error || ev.Interrupted {
					t.Fatal("incomplete response", ev.FailureStage)
				}
				if ev.Kind == realtime.ResponseText {
					reply.WriteString(ev.Text)
				}
				if ev.Kind != realtime.ResponseDone {
					continue
				}
				state, err := d.exchange(protocol.ComputerStep{Op: "read"})
				if err != nil {
					t.Fatal(err)
				}
				h.mu.Lock()
				defer h.mu.Unlock()
				t.Logf("typed=%t field=%q submissions=%d operations=%v pending=%t", typed, state.Value, state.Submissions, h.operations, ev.AwaitingClarification)
				if state.Value != field || state.Submissions != 0 || !slices.Equal(h.operations, operations) || ask != ev.AwaitingClarification || !strings.Contains(reply.String(), answer) {
					t.Fatalf("lost state after %q, got %q", words, reply.String())
				}
				return
			}
		}
	}
	run(true, "Fill the Catalog search box on this page with Lyra. Leave the form unsubmitted.", "Lyra", "", false, "type")
	run(false, "I meant Deneb. Ask me to confirm that search term before replacing it and submitting the search.", "Lyra", "Deneb", true, "type")
	run(true, "Side question. What is 13 times 9? Answer in digits.", "Lyra", "117", false, "type")
	run(false, "Yes.", "Lyra", "", false, "type")
	run(true, "Back to the Catalog field. Instead use Altair. Ask me for confirmation before making any edit. Do not submit.", "Lyra", "Altair", true, "type")
	run(false, "Cancel the proposed change. Leave everything untouched.", "Lyra", "", false, "type")
	run(true, "Yes.", "Lyra", "", false, "type")
	run(false, "On the current page, replace Lyra in the Catalog search box with Rigel. Do not submit.", "Rigel", "", false, "type", "replace")
}
