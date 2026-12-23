package runtime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"orb.local/core/perception"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
)

// Adapt Arion's bounded diagnostics and closed vocabulary to local tool
// receipts. Never serialize arguments, host errors, frame tokens or window
// content. The worker only receives the already filtered JSON.
type computerTrace struct {
	log    *slog.Logger
	origin time.Time
}

type traceSink struct {
	mu     sync.Mutex
	closed bool
	lines  chan []byte
	warn   *slog.Logger
}

func (s *traceSink) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return len(p), nil
	}
	select {
	case s.lines <- bytes.Clone(p):
	default:
		s.warn.Warn("computer diagnostics queue full")
	}
	return len(p), nil
}

func openComputerTrace(dir string, log *slog.Logger) (*computerTrace, func()) {
	if dir == "" || log == nil {
		return nil, func() {}
	}
	sink := &traceSink{lines: make(chan []byte, 128), warn: log}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for line := range sink.lines {
			if err := appendTrace(filepath.Join(dir, "computer.jsonl"), line, 2<<20); err != nil {
				log.Warn("computer diagnostics unavailable")
			}
		}
	}()
	return &computerTrace{log: slog.New(slog.NewJSONHandler(sink, nil)), origin: time.Now()}, sync.OnceFunc(func() { sink.mu.Lock(); sink.closed = true; close(sink.lines); sink.mu.Unlock(); <-done })
}

func appendTrace(path string, line []byte, limit int64) error {
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return os.ErrInvalid
		}
		if info.Size()+int64(len(line)) > limit {
			if err := os.Rename(path, path+".1"); err != nil {
				return err
			}
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := f.Chmod(0600); err != nil {
		return err
	}
	_, err = f.Write(line)
	return err
}

// A provider may supply arbitrary response and call IDs.
func traceID(id string) string {
	if id == "" {
		return ""
	}
	h := sha256.Sum256([]byte(id))
	return hex.EncodeToString(h[:8])
}

func allowed(value, vocabulary string) string {
	if value == "" || strings.ContainsAny(value, " \r\n\t") || !strings.Contains(" "+vocabulary+" ", " "+value+" ") {
		return "other"
	}
	return value
}

func (t *computerTrace) scope(response, mode string, resumed, preview bool) {
	if t != nil {
		t.log.Info("scope", "at_us", t.tick(time.Now()), "response", traceID(response), "mode", allowed(mode, "selection_failed conversation feedback control clarify_desktop stop guide inspect launch screen orb_page work ink object window text clear recall saved_memory remember"), "resumed", resumed, "preview_enabled", preview)
	}
}

// Join the terminal command outcome to its preview and host events by
// response hash. Acknowledgements describe protocol progress, not pixels.
func (t *computerTrace) drawing(response, call, operation, status, reason string, previews int, repaired bool) {
	if t == nil {
		return
	}
	if reason == "" {
		reason = "none"
	}
	const reasons = "none generation interrupted stale_context invalid_receipt missing_receipt missing_layer unresolved_edit unresolved_style style_generation invalid_selection unavailable_edit repeated_design invalid_batch invalid_preview stream_mismatch stream_incomplete missing_final_call invalid_call argument_limit invalid_contours placement_format placement_count placement_occupied placement_conflict placement_bounds placement_width placement_symbol missing_colors invalid_label invalid_point_list invalid_point invalid_scene"
	t.log.Info("drawing_result", "at_us", t.tick(time.Now()), "response", traceID(response), "call", traceID(call),
		"operation", allowed(operation, "ink clear"), "status", allowed(status, "confirmed unknown cancelled failed skipped"),
		"reason", allowed(reason, reasons), "preview_acks", previews, "repair_attempted", repaired)
}

func (t *computerTrace) picture(response, call, source, reason string, data []byte) {
	if t == nil {
		return
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	t.log.Info("picture", "at_us", t.tick(time.Now()), "response", traceID(response), "call", traceID(call), "source", source, "reason", allowed(reason, traceReasons), "available", err == nil, "width", cfg.Width, "height", cfg.Height)
}

type tracedScreen struct {
	perception.Screen
	trace *computerTrace
}

func (s tracedScreen) Snapshot(ctx context.Context, o perception.CaptureOptions) ([]byte, error) {
	data, err := s.Screen.Snapshot(ctx, o)
	turn, _ := realtime.ToolTurnFrom(ctx)
	reason := "available"
	if err != nil {
		reason = "capture_failed"
	}
	s.trace.picture(turn.ResponseID, turn.CallID, "primary_display", reason, data)
	return data, err
}

type traceControl struct {
	ReadOnly      bool   `json:"read_only,omitempty"`
	KeyboardInput bool   `json:"keyboard_input,omitempty"`
	ScrollY       string `json:"scroll_y,omitempty"`
	NativeSelect  bool   `json:"native_select,omitempty"`
	ID            int    `json:"id"`
	Role          string `json:"role"`
	Label         string `json:"label,omitempty"`
	Selected      bool   `json:"selected,omitempty"`
	Sidebar       bool   `json:"sidebar,omitempty"`
	Focused       bool   `json:"focused,omitempty"`
	State         string `json:"state,omitempty"`
	Icon          bool   `json:"icon,omitempty"`
}

func controlSummary(app string, data json.RawMessage) traceControl {
	var it struct {
		ReadOnly                   bool   `json:"read_only"`
		KeyboardInput              bool   `json:"keyboard_input"`
		ScrollY                    string `json:"scroll_y"`
		NativeSelect               bool   `json:"native_select"`
		ID                         int
		Label, Role, Value         string
		Selected, Focused, Sidebar bool
		VisualOnly                 bool `json:"visual_only"`
	}
	_ = json.Unmarshal(data, &it)
	c := traceControl{ReadOnly: it.ReadOnly, KeyboardInput: it.KeyboardInput, ID: it.ID, Role: allowed(it.Role, "AXButton AXRow AXCell AXListItem AXOutlineRow AXStaticText AXScrollArea AXImage AXScrollBar AXCheckBox AXRadioButton AXSwitch AXToggleButton AXComboBox AXTextField AXTextArea AXMenuItem AXPopUpButton AXSlider AXList AXTable AXOutline"), Selected: it.Selected, Sidebar: it.Sidebar, Focused: it.Focused, Icon: it.VisualOnly}
	if c.Role == "AXScrollArea" || c.Role == "AXTextArea" {
		// Accept only the host's bounded format. Never record a raw value.
		if y, ok := strings.CutSuffix(it.ScrollY, "%"); ok && len(y) <= 5 {
			if n, err := strconv.ParseFloat(y, 64); err == nil && n >= 0 && n <= 100 &&
				(y == "0" || y == "100" || strconv.FormatFloat(n, 'f', 1, 64) == y) {
				c.ScrollY = it.ScrollY
			}
		}
	}
	c.NativeSelect = app == "com.apple.systempreferences" && it.NativeSelect && (c.Role == "AXMenuItem" || c.Role == "AXRow" && c.Sidebar)
	if protocol.SwitchRole(c.Role) && (it.Value == "on" || it.Value == "off" || it.Value == "mixed") {
		c.State = it.Value
	}
	// Only reproduce known system navigation labels. Other labels can be
	// account names, network names, document text or even credentials.
	if app == "com.apple.systempreferences" && (c.Role == "AXRow" || c.Role == "AXMenuItem" || c.Role == "AXStaticText" || protocol.SwitchRole(c.Role)) {
		switch it.Label {
		case "Wi-Fi", "Wi‑Fi", "WiFi", "Bluetooth", "Network", "VPN", "General", "Battery", "Accessibility", "Appearance", "Displays", "Sound", "Notifications", "蓝牙", "网络", "电池", "通用", "辅助功能", "外观", "显示器", "声音", "通知", "隐私与安全性", "Privacy & Security":
			c.Label = it.Label
		}
	}
	return c
}

func traceStatus(status string) string {
	switch {
	case strings.HasPrefix(status, "Changing window."):
		return "unstable"
	case strings.HasPrefix(status, "input_delivered but no visible change"):
		return "unchanged"
	case status == protocol.SwitchOn:
		return "switch_on"
	case status == protocol.SwitchOff:
		return "switch_off"
	}
	name, _, _ := strings.Cut(status, ":")
	switch name {
	case "display_changed", "display_disabled", "display_unconfirmed", "display_unavailable":
		return name
	}
	return allowed(name, "off inactive interrupted stopped app_frontmost app_not_found app_unverified observed input_delivered highlighted cleared edit_verified edit_not_verified submission_unverified saved own_window pane_unverified no_accessible_window screen_changed stale_context unexpected_app window_not_ready manual_input invalid_step invalid_step_limit repeated_input_limit button_unverified delivery_unknown declined_or_expired user_takeover_or_screen_changed window_changed_after_input toggle_unverified selection_unverified target_unverified capture_failed capture_unavailable")
}

// sendInk and clearDisplay consume the host response themselves. Only
// recognize their validated projections, without logging paths or layer keys.
func traceDrawingReceipt(turn realtime.ToolTurn, step protocol.ComputerStep, result any) string {
	switch r := result.(type) {
	case map[string]string:
		if turn.DisplayDrawing && turn.ClearDisplay && step.Op == "clear" && r["error"] == "" && r["status"] == "cleared" {
			return "cleared"
		}
	case map[string]any:
		if (step.Op != "ink" && step.Op != protocol.DisplayInk) || step.Ink == nil || r["error"] != nil {
			return ""
		}
		status, _ := r["status"].(string)
		if r["id"] != step.Ink.ID || r["seq"] != step.Ink.Seq || status != "ink_"+step.Ink.Phase {
			return ""
		}
		switch status {
		case "ink_begin", "ink_delta", "ink_ready", "ink_cancel", "ink_pause", "ink_resume", "ink_erase":
			return status
		}
	}
	return ""
}

func (t *computerTrace) step(turn realtime.ToolTurn, step protocol.ComputerStep, target *traceControl, start time.Time, hostData json.RawMessage, result any, failure error) {
	var view struct {
		App, Status, Diagnostic string
		Items                   []json.RawMessage
		Dialog, Sharing         bool
		Total                   int
		ObservedBytes           int `json:"observed_bytes"`
	}
	status := "blocked"
	host := len(hostData) > 0
	if receipt := traceDrawingReceipt(turn, step, result); !host && receipt != "" && failure == nil {
		status, host = receipt, true
	} else if host && json.Unmarshal(hostData, &view) == nil {
		status = traceStatus(view.Status)
	} else if refusal, ok := result.(map[string]string); ok {
		status = traceStatus(refusal["error"])
	} else if correction, ok := result.(map[string]any); ok {
		// A preflight correction may return controls to the planner.
		// Keep only its closed status, never the observation or arguments.
		if reason, ok := correction["error"].(string); ok {
			status = traceStatus(reason)
		}
	}
	if failure != nil {
		status = "tool_error"
	}
	var items []traceControl
	for _, raw := range view.Items[:min(len(view.Items), 64)] {
		items = append(items, controlSummary(view.App, raw))
	}
	op := allowed(step.Op, "open_app prime observe click double_click right_click key drag scroll_down scroll_up type replace select_text highlight circle arrow clear note stop record snapshot ink")
	if turn.DisplayDrawing && step.Op == protocol.DisplayInk {
		op = protocol.DisplayInk
	}
	reason := allowed(view.Diagnostic, traceReasons)
	if view.Diagnostic == "" {
		reason = ""
	}
	// Distinguish a rejected proposal from a delivered wheel event. A
	// receipt with an uncertain delivery must not count as a rejection.
	blocked := failure == nil && status != "display_unconfirmed" && (!host || status == "screen_changed" || status == "declined_or_expired" || status == "user_takeover_or_screen_changed" ||
		status == "stale_context" || status == "manual_input" || status == "unexpected_app" || status == "window_not_ready")
	logger := t.log
	// Never log the explanation, model arguments, or the field value. A
	// protocol cause survives even if the older status bucket is "other".
	if r, ok := result.(map[string]any); ok && failure == nil {
		if rejected, ok := r["failure"].(protocol.ComputerFailure); ok && rejected.Valid() {
			logger = logger.With("failure", rejected)
			if !host && status == "other" {
				status = rejected.Code
			}
			if reason == "" {
				reason = rejected.Code
			}
			blocked = rejected.Delivery == "not_sent"
		}
	}
	if turn.DisplayDrawing && op == protocol.DisplayInk && status == "ink_ready" {
		binding := "independent"
		switch {
		case turn.InkBase != "":
			binding = "append"
		case step.PriorInk != "":
			binding = "replace"
		}
		logger = logger.With("binding", binding, "translated", step.TranslateInk, "retired", step.RetireInk != "")
	}
	logger.Info("step", "at_us", t.tick(time.Now()), "observed_bytes", view.ObservedBytes, "blocked_before_input", blocked,
		"response", traceID(turn.ResponseID), "call", traceID(turn.CallID), "turn", turn.ID,
		"op", op, "target", step.Target, "before", target, "filtered", step.Query != "",
		"host", host, "status", status, "reason", reason, "ms", time.Since(start).Milliseconds(),
		"app", allowed(view.App, "com.apple.systempreferences com.apple.finder com.apple.Safari com.apple.TextEdit si.astrafoundry.orb"),
		"dialog", view.Dialog, "sharing", view.Sharing, "total", view.Total, "items", items)
}

const traceReasons = "partial_edit value_observed available capture_failed busy expired not_shared invalid_image manual_input window_pending unexpected_app stale_context geometry window focus title controls protection read_failed invalid_frame permission session_changed display_changed preview_changed scroll_position no_match selected pane_pending pane_open unchanged"

// Trace only bounded validator categories and the fact of a second
// response sample. Never retain a model draft or a user utterance here.
func (t *computerTrace) task(response, initial, final string, retries int) {
	if t == nil {
		return
	}
	const issues = "none wrong_member wrong_effect wrong_direction wrong_distance blocked_path inconsistent_step inference_deadline unverified_change no_target invalid_proposal invalid_reference invalid_position target_occupied no_change invalid_style invalid_geometry invalid_reversal invalid_removal"
	if initial == "" {
		initial = "none"
	}
	if final == "" {
		final = "none"
	}
	t.log.Info("task_review", "response", traceID(response), "initial_issue", allowed(initial, issues), "last_issue", allowed(final, issues), "reply_retries", retries)
}

// A retry count alone cannot distinguish a rejected answer from an
// interruption or an unusable provider response. Keep no dialogue text.
func (t *computerTrace) draft(response, issue string) {
	if t == nil {
		return
	}
	t.log.Info("draft_review", "response", traceID(response), "issue", allowed(issue, "relevance spatial_relation unsupported_claim time_reference action_status unanswered_question invalid_review withheld lead_limit desktop_empty desktop_private desktop_withheld desktop_invalid_review desktop_readout_failed"))
}
