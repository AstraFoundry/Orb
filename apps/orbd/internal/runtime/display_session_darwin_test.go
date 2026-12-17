//go:build darwin && cgo

package runtime

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/application/fakes"
	"orb.local/core/ink"
	"orb.local/core/llm"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
	"orb.local/desktop/infrastructure/computer"
	"orb.local/desktop/infrastructure/macos"
	"orb.local/desktop/infrastructure/macos/testdata/runloop"
	"orb.local/desktop/infrastructure/orbclient"
	"orb.local/orbd/infrastructure/keychain"
	models "orb.local/orbd/infrastructure/llm"
	screen "orb.local/orbd/infrastructure/perception"
	"orb.local/orbd/infrastructure/realtime/cascade"
	"orb.local/orbd/internal/server"
)

func TestMain(m *testing.M) {
	if os.Getenv("ORB_IT") == "1" && os.Getenv("ORB_DISPLAY_IT") == "1" {
		os.Exit(runloop.Run(m.Run))
	}
	os.Exit(m.Run())
}

type guideState struct{ application.Orb }

func (guideState) Snapshot() application.State {
	return application.State{Settings: application.Settings{Visual: "live"}}
}
func (guideState) Subscribe(func()) func()    { return func() {} }
func (guideState) Levels() application.Levels { return application.Levels{} }

type macGuideTrial struct {
	daemon                *server.Server
	board                 computer.DisplayBoard
	operations            []string
	statuses              []string
	args                  string
	calls                 int
	images                int
	selection             string
	box                   string
	live                  llm.Model
	preview               chan struct{}
	tail                  chan struct{}
	firstPaint, completed atomic.Int64
}

func (g *macGuideTrial) Action(ctx context.Context, name string, arg any) (json.RawMessage, error) {
	if name == screen.ScreenSnapshot {
		g.operations = append(g.operations, name)
		return g.daemon.Action(ctx, name, arg)
	}
	if name == protocol.ActionDiscardInk {
		return g.daemon.Action(ctx, name, arg)
	}
	if name != protocol.ActionComputer {
		return nil, errors.New("unexpected external host action")
	}
	step := arg.(protocol.ComputerStep)
	g.operations = append(g.operations, step.Op)
	raw, err := g.daemon.Action(ctx, name, arg)
	if err != nil {
		return nil, err
	}
	if step.Op == protocol.DisplaySnapshot {
		g.statuses = append(g.statuses, "picture")
		return raw, nil
	}
	var result computer.Result
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	g.statuses = append(g.statuses, result.Status)
	if result.Status == "ink_begin" && g.preview != nil {
		close(g.preview)
	}
	return raw, nil
}

// Use the same authenticated action channel and input gate as Orb.app.
// The test host exposes only the isolated canvas.
func (g *macGuideTrial) connect(t *testing.T, ctx context.Context) {
	t.Helper()
	dir := t.TempDir()
	var token [32]byte
	rand.Read(token[:])
	g.daemon = &server.Server{Context: ctx, Token: fmt.Sprintf("%x", token), Orb: guideState{}}
	http := httptest.NewServer(g.daemon)
	t.Cleanup(func() { http.Close(); g.daemon.Close() })
	endpoint := protocol.Endpoint{Port: http.Listener.Addr().(*net.TCPAddr).Port, PID: os.Getpid(), Token: g.daemon.Token}
	if err := endpoint.Publish(dir); err != nil {
		t.Fatal(err)
	}
	host := orbclient.New(orbclient.Options{Dir: dir, Action: func(ctx context.Context, a protocol.Action) (any, error) {
		if a.Name == screen.ScreenSnapshot {
			data, err := g.board.Locator.Capture(ctx)
			return protocol.ScreenSnapshot{Image: data}, err
		}
		if a.Name == protocol.ActionDiscardInk {
			var req protocol.WindowPreview
			if err := json.Unmarshal(a.Args, &req); err != nil {
				return nil, err
			}
			g.board.Discard(req.Frame)
			return struct{}{}, nil
		}
		var step protocol.ComputerStep
		if a.Name != protocol.ActionComputer || json.Unmarshal(a.Args, &step) != nil {
			return nil, errors.New("unexpected host action")
		}
		if step.Op == protocol.DisplaySnapshot {
			return g.board.Snapshot(ctx, step)
		}
		return g.board.Step(ctx, step), nil
	}})
	t.Cleanup(host.Disconnect)
	if err := host.WaitReady(ctx); err != nil {
		t.Fatal(err)
	}
}

// A scripted completion supplies only the label or path. Every observation,
// speech event, authorization, tool dispatch and draw receipt runs normally.
func (g *macGuideTrial) Stream(ctx context.Context, r llm.Request) (<-chan llm.Delta, error) {
	if r.WindowPreview != nil {
		return nil, errors.New("unexpected foreground preview")
	}
	for _, msg := range r.Messages {
		g.images += len(msg.Images)
	}
	if g.live != nil {
		ch, err := g.live.Stream(ctx, r)
		if err != nil || !r.StreamArguments {
			return ch, err
		}
		// Time actual stream completion on a separate goroutine. A slow
		// local paint must not count as a late final argument from the model.
		out := make(chan llm.Delta, 2048)
		go func() {
			defer close(out)
			for d := range ch {
				if d.Done {
					g.completed.Store(time.Now().UnixNano())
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
	g.calls++
	out := make(chan llm.Delta, 1)
	if g.selection != "" {
		if len(r.Tools) != 1 || r.Tools[0].Name != "select_context" {
			return nil, errors.New("expected context proposal")
		}
		out <- llm.Delta{Done: true, ToolCalls: []llm.ToolCall{{Name: "select_context", Arguments: g.selection}}}
		g.selection = ""
	} else if g.box != "" && g.images == 1 {
		out <- llm.Delta{Done: true, Text: g.box}
		g.box = ""
	} else if g.args != "" {
		if len(r.Tools) != 1 || r.Tools[0].Name != realtime.AnnotateScreen {
			return nil, errors.New("unexpected tools for mark")
		}
		call := llm.ToolCall{Name: realtime.AnnotateScreen, ID: fmt.Sprintf("call%d", g.calls), Arguments: g.args}
		g.args = ""
		if g.tail != nil {
			if !r.StreamArguments {
				return nil, errors.New("display argument streaming disabled")
			}
			head, tail := call, call
			cut := strings.Index(call.Arguments, "500,450")
			head.Arguments, tail.Arguments = call.Arguments[:cut], call.Arguments[cut:]
			out <- llm.Delta{ArgumentFragment: &head}
			go func(release <-chan struct{}) {
				defer close(out)
				select {
				case <-ctx.Done():
					return
				case <-release:
				}
				select {
				case <-ctx.Done():
					return
				case out <- llm.Delta{ArgumentFragment: &tail, ToolCalls: []llm.ToolCall{call}, Done: true}:
				}
			}(g.tail)
			return out, nil
		}
		out <- llm.Delta{ToolCalls: []llm.ToolCall{call}}
	} else {
		if len(r.Tools) != 0 {
			return nil, errors.New("unexpected tools for explanation")
		}
		out <- llm.Delta{Text: "Understood.", Done: true}
	}
	close(out)
	return out, nil
}

// The optional live run sends only synthetic prompts and the filtered Cocoa
// fixture image. Never forward desktop contents or other applications.
func TestVisibleCircleSessionOnMac(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_DISPLAY_IT") != "1" {
		t.Skip("requires an isolated Mac desktop")
	}
	if !macos.ScreenRecordingGranted() {
		t.Fatal("compositor verification requires screen recording")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	start := runloop.Fixtures(t, ctx, "../../../desktop/infrastructure/macos/testdata/focus.m")
	openLabels := func(name string, args ...string) int {
		t.Helper()
		pid, events := start(name, args...)
		if <-events != "ready" {
			t.Fatal("fixture did not start")
		}
		for !runloop.Foreground(pid) && ctx.Err() == nil {
			time.Sleep(50 * time.Millisecond)
		}
		time.Sleep(350 * time.Millisecond)
		return pid
	}
	var pid atomic.Int64
	pid.Store(int64(openLabels("Labels", "labels")))
	title := "Label fixture"
	defer macos.ClearDisplayInk()
	root := t.TempDir()
	g := new(macGuideTrial)
	g.board.Current = macos.CanvasDisplay
	g.board.Revision = macos.DisplayInkRevision
	g.board.Paint = func(ctx context.Context, d computer.Display, s ink.Scene, e uint64) error {
		err := macos.PaintDisplay(ctx, d, s, e)
		if err == nil && s.Preview != nil {
			g.firstPaint.CompareAndSwap(0, time.Now().UnixNano())
		}
		return err
	}
	g.board.Locator.Surfaces = macos.DisplaySurfaces
	g.board.Locator.Capture = func(context.Context) ([]byte, error) {
		name := filepath.Join(root, "fixture.jpg")
		if !runloop.CaptureFixture(int(pid.Load()), name) {
			return nil, errors.New("fixture capture failed")
		}
		return os.ReadFile(name)
	}
	if os.Getenv("ORB_VISUAL_MODEL_IT") == "1" {
		profile := llm.Profile{ID: "deepseek", Kind: llm.OpenAICompatible, BaseURL: "https://api.deepseek.com", Model: "deepseek-flash", KeyRef: "brain/deepseek"}
		reg, err := models.NewRegistry([]llm.Profile{profile}, &keychain.Store{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		g.live, err = reg.Model(profile.ID)
		if err != nil {
			t.Fatal(err)
		}
	}
	g.connect(t, ctx)
	ear := &fakes.Hearing{}
	provider := cascade.NewCustom(g, ear, &fakes.Speech{})
	defer provider.Close()
	e := &engine{Orb: guideState{}}
	tools := e.screenTools(screen.Screen{Host: g}, g)
	tools[computerTool] = computerSteps(g)
	tools[realtime.AnnotateScreen] = annotationTool(g, g, tools[computerTool])
	r, err := realtime.OpenRuntime(ctx, provider, realtime.Config{Language: "en"}, nil, realtime.RuntimeOptions{
		Profile:       realtime.Profile{Screen: "live", Language: "en"},
		OptionalTools: tools})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	// Capture the real transparent panel while the remainder of the stroke
	// is still unavailable, then require new pixels on the other side.
	checkStroke := func(final bool) {
		t.Helper()
		time.Sleep(250 * time.Millisecond)
		path := filepath.Join(root, "progress.png")
		if !runloop.CaptureCanvas(int(pid.Load()), path) || !runloop.Foreground(int(pid.Load())) {
			t.Fatal("missing nonactivating overlay", runloop.CanvasGone(), runloop.Foreground(int(pid.Load())), g.statuses)
		}
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		im, err := png.Decode(f)
		if err != nil {
			t.Fatal(err)
		}
		w, h := im.Bounds().Dx(), im.Bounds().Dy()
		left, right := 0, 0
		for x := w / 3; x < 2*w/3; x++ {
			for y := h / 3; y < 2*h/3; y++ {
				r, g, b, _ := im.At(x, y).RGBA()
				if r > 39000 && r > g*2 && r > b*2 {
					if x < w/2 {
						left++
					} else {
						right++
					}
				}
			}
		}
		t.Logf("final=%v left red pixels=%d right red pixels=%d", final, left, right)
		if left < 15 || !final && right > 0 || final && right < 15 {
			t.Fatal("unexpected ink progress")
		}
	}
	const swatches = `{"strokes":[
 {"color":"red","fill":true,"path":"M240 440 L360 440 L360 560 L240 560 Z"},
 {"color":"green","fill":true,"path":"M440 440 L560 440 L560 560 L440 560 Z"},
 {"color":"blue","fill":true,"path":"M640 440 L760 440 L760 560 L640 560 Z"}]}`
	send := func(text, args, status string) {
		t.Helper()
		if g.live == nil {
			g.selection = args
			switch {
			case args == swatches:
				g.selection = `{"mode":"ink","color":"multicolor"}`
				g.args = args
			case args == displayPath:
				g.selection = redPen
				g.args = args
			case status == screen.ScreenSnapshot:
				g.selection = `{"mode":"screen","subject":"Describe the current display."}`
			case status == "":
				g.selection = `{"mode":"feedback"}`
			}
		}
		g.operations, g.statuses, g.images = nil, nil, 0
		started := time.Now()
		ear.Emit(application.HearingEvent{Kind: application.SpeechFinal, Text: text})
		if g.preview != nil {
			select {
			case <-g.preview:
			case <-time.After(5 * time.Second):
				t.Fatal("no visible preview before model completion")
			}
			checkStroke(false)
			if status == "interrupt" {
				if err := r.Interrupt(); err != nil {
					t.Fatal(err)
				}
				until := time.Now().Add(3 * time.Second)
				for !runloop.CanvasGone() && time.Now().Before(until) {
					time.Sleep(15 * time.Millisecond)
				}
				if !runloop.CanvasGone() {
					t.Fatal("preview survived interruption")
				}
				t.Log("interrupted preview removed before final coordinates")
				return
			}
			close(g.tail)
		}
		for {
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case e, ok := <-r.Events():
				if !ok {
					t.Fatal("session closed")
				}
				if e.Kind != realtime.ResponseDone {
					continue
				}
				if e.Interrupted || g.args != "" || g.selection != "" {
					t.Fatal("unexpected interruption", text, g.operations, g.statuses)
				}
				if status == screen.ScreenSnapshot {
					if !slices.Equal(g.operations, []string{screen.ScreenSnapshot}) || g.images != 1 {
						t.Fatal("visibility question requires a fresh image", g.operations, g.images)
					}
				} else if status == "region" {
					if !slices.Equal(g.operations, []string{protocol.DisplayBegin, protocol.DisplaySnapshot, protocol.DisplayRegion}) || g.images != 1 || g.statuses[2] != "highlighted" {
						t.Fatal("missing verified region", g.operations, g.statuses, g.images)
					}
				} else if g.images != 0 {
					t.Fatal("unexpected model image", g.images)
				} else if status == "stroke" {
					if len(g.statuses) < 3 || g.statuses[0] != "canvas" || g.statuses[1] != "ink_begin" || g.statuses[len(g.statuses)-1] != "ink_ready" {
						t.Fatal("no projected stroke", g.statuses)
					}
					for _, v := range g.statuses[2 : len(g.statuses)-1] {
						if v != "ink_delta" {
							t.Fatal(g.statuses)
						}
					}
					if g.live != nil {
						first, last := g.firstPaint.Load(), g.completed.Load()
						t.Logf("first frame %s, final arguments %s, lead %s", time.Duration(first-started.UnixNano()), time.Duration(last-started.UnixNano()), time.Duration(last-first))
						if first == 0 || first >= last {
							t.Fatal("first frame waited for complete arguments")
						}
					} else {
						checkStroke(true)
						g.preview, g.tail = nil, nil
					}
				} else if status == "" {
					if len(g.operations) > 0 {
						t.Fatal("side effect after feedback", g.operations)
					}
				} else if len(g.operations) != 2 || g.operations[0] != protocol.DisplayBegin || !slices.Contains([]string{protocol.DisplayCircle, protocol.DisplayWindow, protocol.DisplayInk, protocol.DisplayClear}, g.operations[1]) || g.statuses[1] != status {
					t.Fatal(text, g.operations, g.statuses)
				}
				t.Log(g.operations, g.statuses)
				return
			}
		}
	}
	verify := func(row int) {
		center := row < 0
		t.Helper()
		time.Sleep(250 * time.Millisecond)
		path := filepath.Join(root, "overlay.png")
		if !runloop.CaptureCanvas(int(pid.Load()), path) || !runloop.Foreground(int(pid.Load())) {
			t.Fatal("missing panel or changed focus")
		}
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		im, err := png.Decode(f)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		var bounds image.Rectangle
		for x := 0; x < im.Bounds().Dx(); x++ {
			if center && (x < im.Bounds().Dx()/3 || x > 2*im.Bounds().Dx()/3) || !center && x < 2*im.Bounds().Dx()/3 {
				continue
			}
			for y := 0; y < im.Bounds().Dy(); y++ {
				red, green, blue, _ := im.At(x, y).RGBA()
				if red > 39000 && red > 2*green && red > 2*blue {
					n++
					bounds = bounds.Union(image.Rect(x, y, x+1, y+1))
				}
			}
		}
		t.Logf("verified %d red pixels at %v, expected row %d", n, bounds, row)
		if row >= 0 {
			d, err := macos.CanvasDisplay(ctx)
			if err != nil {
				t.Fatal(err)
			}
			all, err := macos.DisplaySurfaces(ctx, true)
			if err != nil {
				t.Fatal(err)
			}
			idx := slices.IndexFunc(all, func(s computer.DisplaySurface) bool { return s.Title == title })
			if idx < 0 {
				t.Fatal("missing fixture geometry")
			}
			frame := all[idx]
			// The test label's baseline and horizontal offset are fixed in
			// focus.m. A ring on another row or another monitor must fail.
			inside := image.Pt((frame.X+86)*im.Bounds().Dx()/d.W, (frame.Y+frame.H-123+row*48)*im.Bounds().Dy()/d.H)
			if row == 4 {
				inside = image.Pt((frame.X+frame.W-90)*im.Bounds().Dx()/d.W, (frame.Y+frame.H-78)*im.Bounds().Dy()/d.H)
				if bounds.Dx() > 190*im.Bounds().Dx()/d.W {
					t.Fatal("region too wide", bounds)
				}
			}
			if row == 3 {
				inside = image.Pt((frame.X+frame.W/2)*im.Bounds().Dx()/d.W, (frame.Y+frame.H/2)*im.Bounds().Dy()/d.H)
			}
			if !inside.In(bounds) || row < 3 && bounds.Dy() > 70*im.Bounds().Dy()/d.H {
				t.Fatalf("mark %v misplaced, wanted %v", bounds, inside)
			}
		}
		if n < 65 {
			t.Fatal("no visible mark on expected surface")
		}
	}
	circle := func(subject string) string { return `{"mode":"text","subject":"` + subject + `"}` }
	if os.Getenv("ORB_STROKE_IT") == "1" {
		if g.live == nil {
			g.preview, g.tail = make(chan struct{}), make(chan struct{})
		}
		send("请在屏幕中间用红色线条画一颗大爱心。", displayPath, "stroke")
		verify(-1)
		if g.live == nil {
			send("Clear the canvas.", `{"mode":"clear"}`, "cleared")
			send("Draw three colored squares.", swatches, "ink_ready")
			time.Sleep(250 * time.Millisecond)
			path := filepath.Join(root, "colors.png")
			if !runloop.CaptureCanvas(int(pid.Load()), path) || !runloop.Foreground(int(pid.Load())) {
				t.Fatal("missing color overlay or lost focus")
			}
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			im, err := png.Decode(f)
			if err != nil {
				t.Fatal(err)
			}
			w, h := im.Bounds().Dx(), im.Bounds().Dy()
			for i := 0; i < 3; i++ {
				r, g, b, _ := im.At(w/2+(i-1)*min(w, h)/5, h/2).RGBA()
				channels := [3]uint32{r, g, b}
				t.Logf("swatch %d rgb=%d,%d,%d", i, r>>8, g>>8, b>>8)
				if channels[i] < 35000 || channels[i] <= max(channels[(i+1)%3], channels[(i+2)%3]) {
					t.Fatal("incorrect color or fill", i)
				}
			}
			send("Clear the canvas.", `{"mode":"clear"}`, "cleared")
			g.preview, g.tail = make(chan struct{}), make(chan struct{})
			send("Draw another heart.", displayPath, "interrupt")
		}
		return
	}
	if g.live != nil {
		send("这幅画面里有一座蓝色的铁塔，请把它圈出来。", "", "region")
		verify(4)
		send("再看一眼整个屏幕，刚才那个东西是什么颜色？", "", screen.ScreenSnapshot)
		send("麻烦再圈一下它。", "", "region")
		verify(4)
		send("什么是屏幕阅读器？", "", "")
		return
	}
	d, err := macos.CanvasDisplay(ctx)
	if err != nil {
		t.Fatal(err)
	}
	all, err := macos.DisplaySurfaces(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	idx := slices.IndexFunc(all, func(s computer.DisplaySurface) bool { return s.Title == title })
	if idx < 0 {
		t.Fatal("no label fixture")
	}
	f := all[idx]
	box := fmt.Sprintf(`{"status":"located","box":[%d,%d,%d,%d]}`, (f.X+f.W-140)*1000/d.W, (f.Y+f.H-154)*1000/d.H, (f.X+f.W-40)*1000/d.W, (f.Y+f.H-2)*1000/d.H)
	g.box = box
	send("现在这个当前的屏幕，东京塔在哪里？你得把它圈出来。", `{"mode":"object","subject":"东京塔"}`, "region")
	verify(4)
	send("不是你他妈看一下呀！你你不难道不能看图的吗？", "", screen.ScreenSnapshot)
	g.box = box
	send("你圈一下。", `{"mode":"object","subject":"东京塔"}`, "region")
	verify(4)
	send("不是，我说你能看到我现在的屏幕吗？", "", screen.ScreenSnapshot)
	send("我操！你整个屏幕看不到的吗？", "", screen.ScreenSnapshot)
	send("帮我找一下Lightroom在哪里，然后把它给圈出来。", circle("Lightroom"), "highlighted")
	verify(0)
	send("你他妈的！", "", "")
	send("666又读不到当天窗口了，你他妈会啥？", "", "")
	send("不要查！不要查！", "", "")
	send("你帮我找一下屏幕上面香港15欧在哪，然后把它给圈出来。", circle("香港15欧"), "display_missing")
	if !runloop.CanvasGone() {
		t.Fatal("stale ring visible on failed lookup")
	}
	send("你帮我找一下屏幕上面香港16欧在哪，然后把它给圈出来。", circle("香港16欧"), "highlighted")
	verify(2)
	send("在我的屏幕上面把Label fixture的窗口给圈出来。", `{"mode":"window","subject":"Label fixture"}`, "highlighted")
	verify(3)
	send("那你现在把示例画板的那个窗口给圈出来。", `{"mode":"window","subject":"示例画板"}`, "highlighted")
	verify(3)
	// Repeat the identical utterance with the exact label now visible.
	pid.Store(int64(openLabels("Matched", "labels", "exact")))
	title = "Exact fixture"
	send("你帮我找一下屏幕上面香港15欧在哪，然后把它给圈出来。", circle("香港15欧"), "highlighted")
	verify(2)
	send("你在我的屏幕上面画一个爱心，随便在哪一个位置。", displayPath, "ink_ready")
	verify(-1)
	send("清空画布。", `{"mode":"clear"}`, "cleared")
	if !runloop.CanvasGone() {
		t.Fatal("clear failed")
	}
}
