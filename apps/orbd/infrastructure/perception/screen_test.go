package perception

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"testing"

	"orb.local/core/perception"
	"orb.local/core/protocol"
)

type hostFunc func(context.Context, string, any) (json.RawMessage, error)

func (f hostFunc) Action(ctx context.Context, name string, payload any) (json.RawMessage, error) {
	return f(ctx, name, payload)
}

func TestScreenSnapshotHostActionAndLiveBounds(t *testing.T) {
	var frame bytes.Buffer
	if err := jpeg.Encode(&frame, image.NewRGBA(image.Rect(0, 0, 100, 80)), nil); err != nil {
		t.Fatal(err)
	}
	capture := Screen{Host: hostFunc(func(_ context.Context, name string, payload any) (json.RawMessage, error) {
		if name != ScreenSnapshot {
			t.Fatalf("wrong host action %q", name)
		}
		if _, ok := payload.(protocol.ScreenOptions); !ok {
			t.Fatalf("wrong snapshot options: %#v", payload)
		}
		return json.Marshal(protocol.ScreenSnapshot{Image: frame.Bytes()})
	})}
	got, err := capture.Snapshot(t.Context(), perception.CaptureOptions{})
	if err != nil || !bytes.Equal(got, frame.Bytes()) {
		t.Fatalf("on-demand snapshot: %v", err)
	}
	got, err = capture.Snapshot(t.Context(), perception.CaptureOptions{MaxHeight: 720})
	if err != nil || !bytes.Equal(got, frame.Bytes()) {
		t.Fatalf("failed to decode frame: %v", err)
	}
	if _, err := capture.Snapshot(t.Context(), perception.CaptureOptions{MaxHeight: 40}); err == nil {
		t.Fatal("accepted live capture above requested height")
	}
}

func TestOnlyMissingGrantRequestsRecordingSetup(t *testing.T) {
	for _, reason := range []string{"", "capture_failed", protocol.ScreenRecordingRequired} {
		capture := Screen{Host: hostFunc(func(context.Context, string, any) (json.RawMessage, error) {
			return json.Marshal(protocol.ScreenSnapshot{Reason: reason})
		})}
		_, err := capture.Snapshot(t.Context(), perception.CaptureOptions{})
		if err == nil || errors.Is(err, ErrRecordingRequired) != (reason == protocol.ScreenRecordingRequired) {
			t.Fatal(reason, err)
		}
	}
}
