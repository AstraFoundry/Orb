package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"orb.local/core/llm"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
	"orb.local/desktop/infrastructure/computer"
	"orb.local/orbd/infrastructure/keychain"
	models "orb.local/orbd/infrastructure/llm"
	"orb.local/orbd/infrastructure/realtime/cascade"
)

const catalogApp = "com.google.Chrome"

// Replace only native window I/O with a restricted Playwright adapter.
// No personal browser, desktop, transcript or on-screen review is used.
type catalogDriver struct {
	redirectTrial
	send    *json.Encoder
	receive *json.Decoder
}

type catalogState struct {
	URL, Value, Heading string
	Focused             bool
	Submissions         int
}

func (d *catalogDriver) exchange(step protocol.ComputerStep) (state catalogState, err error) {
	if err = d.send.Encode(map[string]string{"op": step.Op, "text": step.Text, "old": step.Old, "key": step.Key}); err == nil {
		err = d.receive.Decode(&state)
	}
	return
}

func (d *catalogDriver) Read(context.Context) (computer.Window, error) {
	state, err := d.exchange(protocol.ComputerStep{Op: "read"})
	if err != nil {
		return computer.Window{}, err
	}
	item := computer.Item{ID: 1, Role: "AXTextField", Label: "Catalog", Value: state.Value, Focused: state.Focused, SearchField: true, X: 20, Y: 20, W: 300, H: 30}
	if state.Heading != "" {
		item = computer.Item{ID: 2, Role: "AXHeading", Label: state.Heading, X: 20, Y: 20, W: 300, H: 30}
	}
	return computer.Window{App: catalogApp, ID: 19, Name: "Catalog", W: 640, H: 480, Items: []computer.Item{item}}, nil
}

func (d *catalogDriver) Invoke(_ context.Context, _ computer.Window, step protocol.ComputerStep) error {
	if step.Op != "type" && step.Op != "replace" && !(step.Op == "key" && step.Key == "return") {
		return errors.New("unsupported catalog input")
	}
	_, err := d.exchange(step)
	return err
}

func TestLiveBrowserCorrection(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" || os.Getenv("ORB_BROWSER_IT") != "1" {
		t.Skip("requires synthetic inference and isolated Chromium")
	}
	for _, term := range []string{"Vega", "Save the Children", "保存", "不要画圈", "什么是 OAuth", "只用键盘", "不要点击"} {
		t.Run(term, func(t *testing.T) { verifyBrowserCorrection(t, term) })
	}
}

func openCatalog(t *testing.T, ctx context.Context, term string) (*catalogDriver, llm.Model) {
	t.Helper()

	cmd := exec.CommandContext(ctx, "node", "testdata/catalog.cjs", term)
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		stdin.Close()
		if err := cmd.Wait(); err != nil {
			t.Error(err)
		}
	})
	d := &catalogDriver{send: json.NewEncoder(stdin), receive: json.NewDecoder(stdout)}
	d.desktop.Driver = d
	d.desktop.ForegroundApp = func() string { return catalogApp }
	d.desktop.Review = func(_ context.Context, _ computer.Review) bool { return true }
	d.desktop.Start(false)
	t.Cleanup(d.desktop.Stop)
	profile := llm.Profile{ID: "deepseek", Kind: llm.OpenAICompatible, BaseURL: "https://api.deepseek.com", Model: "deepseek-flash", KeyRef: "brain/deepseek"}
	registry, err := models.NewRegistry([]llm.Profile{profile}, &keychain.Store{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	model, err := registry.Model(profile.ID)
	if err != nil {
		t.Fatal(err)
	}
	return d, model
}

func verifyBrowserCorrection(t *testing.T, term string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 90*time.Second)
	t.Cleanup(cancel)
	d, model := openCatalog(t, ctx, term)
	p := cascade.NewCustom(model, d, d)
	defer p.Close()
	p.TraceScope = func(_ string, mode string, resumed, _ bool) { t.Logf("mode=%s resumed=%v", mode, resumed) }
	tool := computerSteps(d)
	r, err := realtime.OpenRuntime(ctx, p, realtime.Config{Language: "zh-Hans", TextOnly: true}, nil, realtime.RuntimeOptions{
		Profile:       realtime.Profile{Screen: "on-demand", Language: "zh-Hans"},
		OptionalTools: map[string]realtime.ToolHandler{computerTool: tool, realtime.AnnotateScreen: annotationTool(d, d, tool)},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for i, request := range []string{"在当前网页的 Catalog 检索框里填入 Vela，暂时留在输入框。", "更正，是「" + term + "」。先跟我确认检索词，等我确认后再改好并回车检索，然后告诉我结果页的编号。", "对，就按这个来。"} {
		if err := r.SendText(request); err != nil {
			t.Fatal(err)
		}
		var text strings.Builder
	turn:
		for {
			select {
			case ev, ok := <-r.Events():
				if !ok || ev.Kind == realtime.Error || ev.Interrupted {
					t.Fatalf("turn %d failed at %s", i, ev.FailureStage)
				}
				switch ev.Kind {
				case realtime.ResponseText:
					text.WriteString(ev.Text)
				case realtime.ResponseDone:
					if ev.AwaitingClarification != (i == 1) {
						t.Fatalf("incorrect pending question flag at turn %d", i)
					}
					break turn
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
		state, err := d.exchange(protocol.ComputerStep{Op: "read"})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("turn=%d url=%s submissions=%d heading=%s", i, state.URL, state.Submissions, state.Heading)
		if i < 2 {
			if state.Value != "Vela" || state.Submissions != 0 || i == 1 && !strings.Contains(text.String(), term) {
				t.Fatalf("wrong field or premature submission in turn %d: %s", i, text.String())
			}
		} else if number, ok := strings.CutPrefix(state.Heading, term+" record "); !ok || len(number) != 6 || state.URL != "https://catalog.test/results?q="+url.QueryEscape(term) || state.Submissions != 1 || !strings.Contains(text.String(), number) {
			t.Fatalf("expected one verified result, got %q", text.String())
		}
	}
}
