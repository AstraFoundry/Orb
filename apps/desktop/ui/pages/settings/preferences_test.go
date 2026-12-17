package settings

import (
	"encoding/json"
	"testing"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/runtime/preview"
)

func TestRequestedPreferences(t *testing.T) {
	o := preview.New(application.SimplifiedChinese, false)
	o.Static = true
	s := runtime.New(o)
	s.Dispatch = func(f func()) { f() }
	s.SetControlOptions = func(speed int, scroll bool) { s.ComputerSpeed, s.AutoScroll = speed, scroll }
	s.Guard = &guardControls{}
	s.ComputerActive = true
	s.SetShareFrames = func(on bool) { s.ShareFrames = on }
	s.DeclarePage("/settings", Tools(s))
	run := func(name, value string) bool {
		raw, _ := json.Marshal(map[string]string{"value": value})
		return s.RunPageTool(domain.PageToolCall{Name: name, Args: raw, Version: s.Page().Version}).OK
	}
	if !run("set_visual", "off") || o.Snapshot().Settings.Visual != "off" || !run("set_visual", "live") || o.Snapshot().Settings.Visual != "live" {
		t.Fatal("screen mode")
	}
	if !run("set_share_frames", "on") || s.ShareFrames {
		t.Fatal("unreviewed frames")
	}
	s.ComputerSession++
	s.TakeNotices()[0].Action()
	if s.ShareFrames || len(s.TakeNotices()) != 1 {
		t.Fatal("stale frame approval")
	}
	if !run("set_control_speed", "fast") || s.ComputerSpeed != 2 || run("set_control_speed", "invalid") {
		t.Fatal("speed")
	}
	if !run("set_auto_scroll", "on") || s.AutoScroll {
		t.Fatal("unreviewed scroll grant")
	}
	notices := s.TakeNotices()
	if len(notices) != 1 {
		t.Fatal("missing review")
	}
	notices[0].Action()
	if !s.AutoScroll || s.ComputerSpeed != 2 {
		t.Fatal("approval lost pacing")
	}
	if !run("set_wake_phrase", "on") || s.Guard.Status().Wake {
		t.Fatal("unreviewed guard change")
	}
	s.TakeNotices()[0].Action()
	if !s.Guard.Status().Wake {
		t.Fatal("missing guard change")
	}
	if !run("set_workspace", "/tmp") || run("set_workspace", "../tmp") || o.Snapshot().Settings.Workspace != "/tmp" {
		t.Fatal("workspace")
	}
	if run("set_theme", "unknown") || run("set_accessibility", "on") {
		t.Fatal("unavailable setting")
	}
}
