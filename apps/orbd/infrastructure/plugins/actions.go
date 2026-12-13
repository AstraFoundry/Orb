package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"orb.local/core/domain"
)

// RunAction carries out a view or page-tool action.
func (m *Manager) RunAction(id domain.PluginID, view string, action domain.ViewAction) error {
	_, err := m.CallAction(id, view, action)
	return err
}

// CallAction is RunAction that also returns what a tool answered, as JSON
// (nil for other kinds), for a web entry's call over orb-bridge/1.
func (m *Manager) CallAction(id domain.PluginID, view string, action domain.ViewAction) (json.RawMessage, error) {
	if m == nil {
		return nil, errors.New("Plugins are not running.")
	}
	switch action.Kind {
	case domain.ActOpen, "":
		return nil, nil
	case domain.ActSay:
		if m.hooks.Speak != nil && strings.TrimSpace(action.Text) != "" {
			m.hooks.Speak(action.Text)
		}
		return nil, nil
	case domain.ActRefresh:
		if err := m.refreshView(id, view); err != nil {
			return nil, err
		}
		m.touch()
		return nil, nil
	case domain.ActSet:
		if action.Key == "" {
			return nil, errors.New("That action has no setting.")
		}
		raw, err := json.Marshal(map[string]json.RawMessage{action.Key: action.Value})
		if err != nil {
			return nil, err
		}
		return nil, m.Configure(id, raw)
	case domain.ActTool:
		return m.runTool(id, action)
	default:
		return nil, errors.New("That action is not supported.")
	}
}

func (m *Manager) runTool(id domain.PluginID, action domain.ViewAction) (json.RawMessage, error) {
	m.mu.Lock()
	live := m.running[id]
	m.mu.Unlock()
	if live == nil {
		return nil, errors.New("That plugin is off.")
	}
	args := action.Args
	if len(bytes.TrimSpace(args)) == 0 {
		args = []byte(`{}`)
	}
	ctx, cancel := context.WithTimeout(m.ctx, 5*time.Second)
	defer cancel()
	result, err := m.call(ctx, live, action.Tool, args)
	if err != nil {
		return nil, err
	}
	// The plugin may have stopped while the tool ran; refresh what was live.
	m.mu.Lock()
	ids := make([]string, 0, len(live.views))
	for _, view := range live.views {
		ids = append(ids, view.ID)
	}
	m.mu.Unlock()
	for _, viewID := range ids {
		_ = m.refreshView(id, viewID)
	}
	m.touch()
	return result, nil
}

// VoiceTool is one connector tool offered to the voice runtime.
type VoiceTool struct {
	Name        string
	Description string
	Input       json.RawMessage
	Plugin      domain.PluginID
	Tool        string
}

// VoiceTools lists connector tools as <plugin>__<tool>.
func (m *Manager) VoiceTools() []VoiceTool {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []VoiceTool
	for _, id := range m.runningOrder() {
		live := m.running[id]
		for _, tool := range live.tools {
			out = append(out, VoiceTool{
				Name: string(id) + "__" + tool.Name, Description: tool.Description,
				Input: append(json.RawMessage(nil), tool.Input...), Plugin: id, Tool: tool.Name,
			})
		}
	}
	return out
}

// CallVoice runs one <plugin>__<tool> call.
func (m *Manager) CallVoice(ctx context.Context, name string, args json.RawMessage) (json.RawMessage, error) {
	pluginID, tool, ok := strings.Cut(name, "__")
	if !ok || pluginID == "" || tool == "" {
		return nil, errors.New("That tool is not from a plugin.")
	}
	m.mu.Lock()
	live := m.running[domain.PluginID(pluginID)]
	m.mu.Unlock()
	if live == nil {
		return nil, errors.New("That plugin is off.")
	}
	return m.call(ctx, live, tool, args)
}
