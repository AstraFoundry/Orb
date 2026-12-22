package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"orb.local/core/protocol"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type frameTrial struct {
	t      *testing.T
	cancel context.CancelFunc
	reads  int
	sent   string
}

func (d *frameTrial) Action(_ context.Context, name string, args any) (json.RawMessage, error) {
	d.reads++
	cursor := args.(protocol.FrameCursor)
	if name != protocol.ActionComputerFrame || d.reads == 2 && cursor.Sequence != 1 {
		d.t.Fatal("lost cursor")
	}
	f := protocol.ScreenSnapshot{FrameCursor: protocol.FrameCursor{Sequence: uint64(d.reads), Lease: 1}, CapturedMS: time.Now().UnixMilli(), Image: []byte("a")}
	switch d.reads {
	case 1, 2:
	case 3:
		f.Image = []byte("b")
		f.Sequence = 1
	case 4:
		f.Image = []byte("c")
		f.CapturedMS -= 1000
	case 5:
		f.Image = []byte("d")
		f.Lease = 2
	case 6:
		f.Lease = 3
	case 7:
		f.Lease = 3
		f.Image = []byte("e")
		d.cancel()
	default:
		d.t.Fatal("continued after cancellation")
	}
	return json.Marshal(f)
}

func (d *frameTrial) SendLiveImage(ctx context.Context, data []byte) error {
	if _, ok := ctx.Deadline(); !ok {
		d.t.Fatal("live image has no expiry")
	}
	d.sent += string(data)
	time.Sleep(1500 * time.Millisecond)
	return nil
}

func TestDesktopStreamDropsOldAndRevokedSamples(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		d := &frameTrial{t: t, cancel: cancel}
		streamDesktop(ctx, d, d)
		if d.sent != "aa" || d.reads != 7 {
			t.Fatal(d.sent, d.reads)
		}
	})
}
func TestHostTimingBoundsAndRedaction(t *testing.T) {
	var buf bytes.Buffer
	tr := computerTrace{log: slog.New(slog.NewJSONHandler(&buf, nil)), origin: time.Now()}
	tr.steer("private", false)
	start := tr.origin.Add(10 * time.Millisecond)
	end := start.Add(11 * time.Millisecond)
	tr.hostTiming(start, end, protocol.ComputerTiming{ElapsedUS: 10000, DispatchUS: 1000, FirstPaintUS: 3000, LastPaintUS: 9000, ReviewUS: 500}, "r", "c", false, true)
	tr.hostTiming(start, end, protocol.ComputerTiming{ElapsedUS: 10000, LastPaintUS: 11000}, "invalid", "c", false, false)
	line := buf.String()
	if strings.Contains(line, "private") || strings.Contains(line, "invalid") || !strings.Contains(line, `"uncertainty_us":1001`) || !strings.Contains(line, `"dispatch_us":11000`) || !strings.Contains(line, `"last_paint_us":19000`) || !strings.Contains(line, `"late":true`) {
		t.Fatal(line)
	}
}
