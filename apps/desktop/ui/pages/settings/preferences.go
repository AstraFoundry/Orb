package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
)

// Use the same host callbacks as the controls. A model can propose a wider
// grant, but only a local click can commit it (ADR 031).
func preferenceActions(s *runtime.Store) []runtime.PageAction {
	cat := s.Copy()
	var actions []runtime.PageAction
	add := func(name, description string, values []string, change func(string) (string, error)) {
		actions = append(actions, runtime.PageAction{
			Tool: domain.PageTool{Name: name, Description: description, Risk: domain.PageWrite, Parameters: runtime.Schema([]string{"value"}, map[string]any{"value": runtime.Str("Requested setting.", values...)})},
			Run: func(raw json.RawMessage) (string, error) {
				var arg struct{ Value string }
				if err := runtime.Args(raw, &arg); err != nil {
					return "", err
				}
				if !slices.Contains(values, arg.Value) {
					return "", errors.New("Unavailable setting.")
				}
				return change(arg.Value)
			},
		})
	}
	review := func(label, value string, apply func() error) (string, error) {
		s.Notice(runtime.Notice{Text: label + " · " + value, Label: cat.Text(copy.SuggestionsSave), Action: func() {
			if err := apply(); err != nil {
				s.Fail(err)
			}
		}})
		return "Awaiting a local Save click. The change has not been applied.", nil
	}
	toggle := func(name, about, label string, confirm func(bool) bool, apply func(bool) error) {
		add(name, about, []string{"on", "off"}, func(v string) (string, error) {
			on := v == "on"
			if confirm(on) {
				key := copy.PluginOff
				if on {
					key = copy.PluginOn
				}
				return review(label, cat.Text(key), func() error { return apply(on) })
			}
			return "Set to " + v + ".", apply(on)
		})
	}
	enable := func(on bool) bool { return on }
	always := func(bool) bool { return true }
	add("set_approval", "Set the agent approval policy.", []string{"ask", "allow-reads"}, func(v string) (string, error) {
		apply := func() error {
			return s.Orb.UpdateSettings(func(x *application.Settings) { x.Approval = application.ApprovalPolicy(v) })
		}
		if v == "allow-reads" {
			return review(cat.Text(copy.SettingsApproval), cat.Text(copy.ApprovalReads), apply)
		}
		return "Agents must ask first.", apply()
	})
	add("propose_self_improvement", "Request local approval for a new self-improvement level.", []string{"off", "ask", "auto"}, func(v string) (string, error) {
		label := map[string]copy.Key{"off": copy.SelfImproveOff, "ask": copy.SelfImproveAsk, "auto": copy.SelfImproveAuto}[v]
		return review(cat.Text(copy.SelfImprove), cat.Text(label), func() error {
			return s.Orb.UpdateSettings(func(x *application.Settings) { x.SelfImprove = domain.SelfImprove(v) })
		})
	})
	actions = append(actions, runtime.PageAction{Tool: domain.PageTool{Name: "set_workspace", Description: "Set the default folder for new sessions.", Risk: domain.PageWrite, Parameters: runtime.Schema([]string{"value"}, map[string]any{"value": runtime.Str("Absolute directory path.")})},
		Work: func(raw json.RawMessage) (string, error) {
			var arg struct{ Value string }
			if err := runtime.Args(raw, &arg); err != nil {
				return "", err
			}
			if !filepath.IsAbs(arg.Value) || strings.ContainsAny(arg.Value, "\x00\r\n") {
				return "", errors.New("Use an absolute directory path.")
			}
			return "Updated the default folder.", s.Orb.UpdateSettings(func(x *application.Settings) { x.Workspace = filepath.Clean(arg.Value) })
		}})
	themes := []string{"default"}
	for _, th := range s.State.Themes {
		themes = append(themes, th.ID)
	}
	add("set_theme", "Choose an installed theme or restore Orb's default.", themes, func(v string) (string, error) {
		if v == "default" {
			v = ""
		}
		return "Updated the theme.", s.Orb.UpdateSettings(func(x *application.Settings) { x.Theme = v })
	})
	for i, a := range s.State.Agents {
		if a.Availability != domain.AgentReady {
			continue
		}
		toggle(fmt.Sprintf("enable_agent_%d", i), "Enable or disable "+a.Name+".", a.Name, enable, func(on bool) error { return s.Orb.EnableAgent(a.ID, on) })
	}
	if s.SetControlOptions != nil {
		add("set_control_speed", "Adjust computer action speed.", []string{"slow", "balanced", "fast"}, func(v string) (string, error) {
			s.SetControlOptions(map[string]int{"slow": 0, "balanced": 1, "fast": 2}[v], s.AutoScroll)
			return "Updated computer action speed.", nil
		})
		toggle("set_auto_scroll", "Allow scrolling without asking.", cat.Text(copy.ControlScroll), enable, func(on bool) error { s.SetControlOptions(s.ComputerSpeed, on); return nil })
	}
	if s.SetShareFrames != nil && s.ComputerActive && s.State.Settings.Visual == "live" {
		session := s.ComputerSession
		toggle("set_share_frames", "Share the active window with voice during this session.", cat.Text(copy.ControlStream), enable, func(on bool) error {
			if !s.ComputerActive || s.ComputerSession != session || s.State.Settings.Visual != "live" {
				return errors.New(cat.Text(copy.ControlOff))
			}
			s.SetShareFrames(on)
			return nil
		})
	}
	if g := s.Guard; g != nil {
		st := g.Status()
		if !st.Recording && st.Problem != application.GuardLoad {
			toggle("set_wake_phrase", "Require a wake phrase.", cat.Text(copy.GuardWake), always, func(on bool) error { g.RequireWake(on); return nil })
			toggle("set_trusted_only", "Respond only to trusted voices.", cat.Text(copy.GuardRestricted), always, func(on bool) error { g.RequireTrusted(on); return nil })
			for _, p := range st.Profiles {
				label := cat.Format(copy.GuardTrust, cat.Format(copy.GuardProfile, p.ID))
				toggle(fmt.Sprintf("trust_voice_%d", p.ID), fmt.Sprintf("Trust voice profile %d.", p.ID), label, always, func(on bool) error { g.Trust(p.ID, on); return nil })
			}
		}
	}
	return actions
}
