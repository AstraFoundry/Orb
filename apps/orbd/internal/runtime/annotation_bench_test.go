//go:build linux && orbqta && orbbench

package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"orb.local/core/realtime"
	"orb.local/desktop/infrastructure/computer"
)

// TestNativeCaption exercises one read-only tool call with a user-supplied
// caption on the actual foreground window. It neither runs speech inference
// nor selects an application. Inspect the overlay separately from the receipt.
func TestNativeCaption(t *testing.T) {
	caption := os.Getenv("ORB_BENCH_CAPTION")
	if caption == "" || os.Getenv("ORB_TEST_DISPLAY") == "" || os.Getenv("ORB_TEST_DISPLAY") != os.Getenv("DISPLAY") {
		t.Skip("requires a disposable desktop and a caption")
	}
	t.Setenv("ORB_BENCH_PIXELS", "1")
	ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{
		ID: 1, User: true, GuidanceOnly: true, ResponseID: "guide", CallID: "observe",
	})
	l := &lane{web: helper(ctx, "desktop.py")}
	defer l.web.close()
	n := &nativeTrial{exercise: &exercise{lane: l}}
	n.desktop.Driver = n
	n.desktop.Sharing = func() uint64 { return 1 }
	n.desktop.Front = func(ctx context.Context, w computer.Window) bool {
		id, err := exec.CommandContext(ctx, "xdotool", "getactivewindow").Output()
		return err == nil && strings.TrimSpace(string(id)) == fmt.Sprint(w.ID)
	}
	n.desktop.Start(true)
	defer n.desktop.Stop()
	tool := computerSteps(n)
	view, err := tool.Run(ctx, json.RawMessage(`{"op":"observe"}`))
	if err != nil {
		t.Fatal(err)
	}
	var visible struct {
		Items []struct {
			Role, Label string
			Focused     bool
		}
	}
	data, err := json.Marshal(view)
	if err != nil || json.Unmarshal(data, &visible) != nil || len(visible.Items) == 0 {
		t.Fatal("no observation")
	}
	for i, it := range visible.Items {
		if it.Focused || it.Role == "toggle button" {
			t.Log("view", i+1, it.Role, it.Label)
		}
	}
	if len(tool.WindowPreview(ctx, "guide", "observe")) == 0 {
		t.Fatal("no picture")
	}
	step, err := json.Marshal(map[string]string{"op": "circle", "visible_text": caption})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	result, err := tool.Run(ctx, step)
	t.Log("dispatch_ms", time.Since(start).Milliseconds())
	if err != nil {
		t.Fatal(err)
	}
	data, err = json.Marshal(result)
	var outcome struct{ Status, Error string }
	if err != nil || json.Unmarshal(data, &outcome) != nil {
		t.Fatal("unreadable receipt")
	}
	if os.Getenv("ORB_BENCH_AMBIGUOUS") == "1" {
		if outcome.Status != "" || !strings.HasPrefix(outcome.Error, "caption_unverified:") {
			t.Fatal("expected rejection", outcome)
		}
		return
	}
	if outcome.Status != "highlighted" {
		t.Fatal("no mark", outcome)
	}
	// Allow the observer to capture the disposable root window with ink.
	time.Sleep(2 * time.Second)
}
