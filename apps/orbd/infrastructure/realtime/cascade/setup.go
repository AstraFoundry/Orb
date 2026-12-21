package cascade

import (
	"context"
	"encoding/json"

	"orb.local/core/application"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
)

func (c turnContext) needsDisplay() bool {
	switch c.Mode {
	case "control", "inspect", "guide", "launch", "screen", "object", "text", "window", "ink":
		return true
	}
	return false
}

// Pair each local prerequisite with its originating tool. A quoted error,
// a visual answer (encoded as a string) and an unrelated tool cannot navigate.
func setupReason(tool, output string) string {
	if tool != "look_at_screen" && tool != realtime.AnnotateScreen && tool != realtime.ToolSpawnThinking {
		return ""
	}
	var result struct {
		Setup, Error, Reason string
	}
	if json.Unmarshal([]byte(output), &result) != nil || result.Error == "" {
		return ""
	}
	if (tool == "look_at_screen" || tool == realtime.AnnotateScreen) && result.Setup == "computer_use" && result.Reason == protocol.ScreenRecordingRequired {
		return protocol.ScreenRecordingRequired
	}
	if tool == "look_at_screen" && result.Setup == "computer_use" || tool == realtime.ToolSpawnThinking && result.Setup == "agents" {
		return result.Setup
	}
	return ""
}

func (s *session) setupCue(ctx context.Context, r *response, limits realtime.TurnLimits, section string) string {
	lang := application.Language(s.cfg.Language)
	if section == protocol.ScreenRecordingRequired {
		if s.openSetup(ctx, r, limits, "computer_use") {
			return application.Phrase(lang, "Choose Set up beside Screen Recording to allow access.", "请点击「屏幕录制」旁的「去授权」，允许 Orb 查看屏幕。")
		}
		return application.Phrase(lang, "Allow Screen Recording for Orb in System Settings.", "请在系统设置中允许 Orb 录制屏幕。")
	}
	here := s.openSetup(ctx, r, limits, section)
	if here && r.blocked.request != "" {
		return application.Phrase(lang, "Enable screen viewing here, then say “continue”.", "请在这里开启「查看屏幕」，然后说“继续”。")
	}
	if section == "agents" {
		if here {
			return application.Phrase(lang, "That agent isn’t ready. Connect it here to start the task.", "这个智能体还没就绪，请在这里连接后再启动任务。")
		}
		return application.Phrase(lang, "That agent isn’t ready. Connect it in Settings under Hands.", "这个智能体还没就绪，请在设置中连接它。")
	}
	if here {
		return application.Phrase(lang, "Screen viewing is off. You can enable it here.", "「查看屏幕」已关闭，可以在这里开启。")
	}
	return application.Phrase(lang, "Enable screen viewing in Settings under Computer use.", "请在电脑使用设置中开启「查看屏幕」。")
}
