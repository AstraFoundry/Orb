package application

import "testing"

func TestNewProfileUsesLiveVision(t *testing.T) {
	if got := defaultSettings().Visual; got != "live" {
		t.Fatalf("visual = %q", got)
	}
}
