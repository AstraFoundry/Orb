package computer

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"testing"
	"time"
)

// Exercise the actual argument builder and installed AUV parser. A disposable
// window is required because AUV resolves the target even for a dry run.
func TestAUVCommandsDryRun(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_AUV_TEST_WINDOW") == "" {
		t.Skip("set ORB_IT=1 and ORB_AUV_TEST_WINDOW to a test window ID")
	}
	id := os.Getenv("ORB_AUV_TEST_WINDOW")
	if Find() == "" {
		t.Fatal("expected AUV")
	}
	w := fixture().w
	if runtime.GOOS == "darwin" {
		number, err := strconv.ParseUint(id, 10, 32)
		if err != nil || number == 0 {
			t.Fatal("expected a Mac window number")
		}
		w.ID = uint32(number)
	}
	w.Items[0].Focused = true
	w.Items[0].Role = "AXTextArea"
	for _, p := range []step{
		{Op: "highlight", Target: 1},
		{Op: "click", Target: 1},
		{Op: "double_click", Target: 1},
		{Op: "right_click", Target: 1},
		{Op: "scroll_up", Target: 1},
		{Op: "scroll_down", Target: 1, Pages: 4},
		{Op: "drag", Target: 1, To: 2},
		{Op: "key", Key: "shift_tab"},
		{Op: "key", Key: "document_start"},
		{Op: "key", Key: "document_end"},
		{Op: "type", Text: "--target"},
		{Op: "replace", Old: "Saturday", Text: "Sunday"},
	} {
		t.Run(p.Op, func(t *testing.T) {
			if p.Op == "replace" {
				w.Items[0].Value = "Meet Saturday at four."
			}
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			args := slices.Insert(arguments(w, p, t.TempDir()), 3, "--dry-run")
			// Linux identifies windows with AT-SPI paths instead of CGWindowIDs.
			if i := slices.Index(args, "--target"); i >= 0 && runtime.GOOS != "darwin" {
				args[i+1] = "window:" + id
			}
			data, err := exec.CommandContext(ctx, Find(), args...).Output()
			var receipt struct {
				Status  string
				Command string `json:"command_id"`
				Result  json.RawMessage
			}
			if err != nil || json.Unmarshal(data, &receipt) != nil || receipt.Status != "completed" || receipt.Command != args[2] {
				t.Fatalf("%s dry run failed: %v", p.Op, err)
			}
			if delivered(receipt.Command, receipt.Result) {
				t.Fatal("dry run counted as an input")
			}
		})
	}
}
