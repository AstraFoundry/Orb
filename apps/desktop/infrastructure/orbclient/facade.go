package orbclient

import (
	"context"
	"encoding/json"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/protocol"
)

func (c *Client) Listen(on bool) { c.setListening(on, false) }

// ListenWithBriefing marks a single physical gesture. Reconnect only
// restores the desired microphone state, never this invitation.
func (c *Client) ListenWithBriefing() { c.setListening(true, true) }

func (c *Client) setListening(on, briefing bool) {
	c.mu.Lock()
	c.listen = &on
	p := c.peer
	c.mu.Unlock()
	if p == nil {
		return
	}
	// Release the client lock before writing. A full socket must not block
	// the read loop that drains daemon snapshots.
	if err := p.send(protocol.Command, c.id(), protocol.Call{Method: "listen", Args: protocol.Args{On: on, Briefing: briefing}}); err != nil {
		c.opts.Logger.Warn("listen command failed", "err", err)
	}
}

func (c *Client) notify(method string, args protocol.Args) {
	if err := c.call(context.Background(), method, args, nil); err != nil {
		c.opts.Logger.Warn("daemon command failed", "method", method, "err", err)
	}
}

func (c *Client) Interrupt()      { c.notify("interrupt", protocol.Args{}) }
func (c *Client) Say(text string) { c.notify("say", protocol.Args{Text: text}) }

func (c *Client) OpenSession(req application.OpenSession) (domain.SessionID, error) {
	var id domain.SessionID
	err := c.call(context.Background(), "openSession", protocol.Args{Session: &req}, &id)
	return id, err
}

func (c *Client) Prompt(id domain.SessionID, text string) error {
	return c.call(context.Background(), "prompt", protocol.Args{ID: string(id), Text: text}, nil)
}

func (c *Client) Cancel(id domain.SessionID) error {
	return c.call(context.Background(), "cancel", protocol.Args{ID: string(id)}, nil)
}

func (c *Client) Close(id domain.SessionID) error {
	return c.call(context.Background(), "close", protocol.Args{ID: string(id)}, nil)
}

func (c *Client) Answer(id domain.SessionID, requestID, optionID string) error {
	return c.call(context.Background(), "answer", protocol.Args{ID: string(id), RequestID: requestID, OptionID: optionID}, nil)
}

func (c *Client) Timeline(id domain.SessionID) []domain.Entry {
	var entries []domain.Entry
	if err := c.call(context.Background(), "timeline", protocol.Args{ID: string(id)}, &entries); err != nil {
		return nil
	}
	return entries
}

func (c *Client) MarkRead(id domain.SessionID) { c.notify("markRead", protocol.Args{ID: string(id)}) }

func (c *Client) Act(id domain.FeedID, actionID string) error {
	return c.call(context.Background(), "act", protocol.Args{ID: string(id), OptionID: actionID}, nil)
}

func (c *Client) Dismiss(id domain.FeedID) { c.notify("dismiss", protocol.Args{ID: string(id)}) }

func (c *Client) EnableTrigger(id domain.TriggerID, on bool) error {
	return c.call(context.Background(), "enableTrigger", protocol.Args{ID: string(id), On: on}, nil)
}

func (c *Client) DeleteTrigger(id domain.TriggerID) error {
	return c.call(context.Background(), "deleteTrigger", protocol.Args{ID: string(id)}, nil)
}

func (c *Client) Learn(target string) error {
	return c.call(context.Background(), "learn", protocol.Args{Text: target}, nil)
}

func (c *Client) DeleteSkill(id domain.SkillID) error {
	return c.call(context.Background(), "deleteSkill", protocol.Args{ID: string(id)}, nil)
}

func (c *Client) Forget(id domain.FactID) error {
	return c.call(context.Background(), "forget", protocol.Args{ID: string(id)}, nil)
}

func (c *Client) ProbeAgents() { c.notify("probeAgents", protocol.Args{}) }

func (c *Client) EnableAgent(id domain.AgentID, on bool) error {
	return c.call(context.Background(), "enableAgent", protocol.Args{ID: string(id), On: on}, nil)
}

func (c *Client) ScanBorrowables() { c.notify("scanBorrowables", protocol.Args{}) }

func (c *Client) Borrow(ids []string) error {
	return c.call(context.Background(), "borrow", protocol.Args{IDs: ids}, nil)
}

// ConnectBrain sends the user's provider and key to the daemon, which keeps
// the key in the Keychain; it waits for the check (or browser OAuth sign-in).
func (c *Client) ConnectBrain(req application.BrainConnect) error {
	timeout := 30 * time.Second
	if req.Provider == "chatgpt" {
		timeout = 5*time.Minute + 15*time.Second
	}
	return c.callTimeout(context.Background(), timeout, "connectBrain", protocol.Args{Brain: &req}, nil)
}

// UseBrainSource switches the language model.
func (c *Client) UseBrainSource(id string) error {
	return c.call(context.Background(), "useBrainSource", protocol.Args{ID: id}, nil)
}

// SetBrainModel switches a source's model.
func (c *Client) SetBrainModel(sourceID, model string) error {
	return c.call(context.Background(), "setBrainModel", protocol.Args{ID: sourceID, Text: model}, nil)
}

// PreviewVoice asks the daemon to speak a sample.
func (c *Client) PreviewVoice(voice string) { go c.notify("previewVoice", protocol.Args{Text: voice}) }

// InstallSpeechModel asks the daemon to install the speech model.
func (c *Client) InstallSpeechModel() { go c.notify("installSpeechModel", protocol.Args{}) }

// ConnectSpeech sends a cloud ASR, TTS, or Realtime provider and key to the daemon.
func (c *Client) ConnectSpeech(req application.SpeechConnect) error {
	return c.call(context.Background(), "connectSpeech", protocol.Args{Speech: &req}, nil)
}

// UseSpeechSource switches the active ASR, TTS, or Realtime source.
func (c *Client) UseSpeechSource(kind domain.ModelKind, id string) error {
	return c.call(context.Background(), "useSpeechSource", protocol.Args{Kind: kind, ID: id}, nil)
}

// SelectSpeechModel switches a connected ASR, TTS, or Realtime source's model.
func (c *Client) SelectSpeechModel(kind domain.ModelKind, sourceID, model string) error {
	return c.call(context.Background(), "selectSpeechModel", protocol.Args{Kind: kind, ID: sourceID, Text: model}, nil)
}

// InstallModel installs an on-device ASR or TTS model in the background.
func (c *Client) InstallModel(kind domain.ModelKind, id string) error {
	return c.call(context.Background(), "installModel", protocol.Args{Kind: kind, ID: id}, nil)
}

// SetPage tells the daemon what the window shows; it does not wait.
func (c *Client) SetPage(page domain.Page) {
	go c.notify("setPage", protocol.Args{Page: &page})
}

func (c *Client) RemoveConnector(id domain.ConnectorID) error {
	return c.call(context.Background(), "removeConnector", protocol.Args{ID: string(id)}, nil)
}

func (c *Client) UpdateSettings(change func(*application.Settings)) error {
	if change == nil {
		return nil
	}
	before := c.Snapshot().Settings
	after := before
	after.Suggestions = append([]string(nil), before.Suggestions...)
	change(&after)
	patch, err := protocol.SettingsDiff(before, after)
	if err != nil || len(patch) == 0 {
		return err
	}
	return c.call(context.Background(), "settings", protocol.Args{Settings: patch}, nil)
}

func (c *Client) CompleteOnboarding() { c.notify("completeOnboarding", protocol.Args{}) }

func (c *Client) RequestMicrophone(ctx context.Context) error {
	return c.call(ctx, "requestMicrophone", protocol.Args{}, nil)
}

// Plugins (ADR 031).

func (c *Client) InstallPlugin(source string) error {
	return c.call(context.Background(), "installPlugin", protocol.Args{Text: source}, nil)
}

func (c *Client) EnablePlugin(id domain.PluginID, on bool) error {
	return c.call(context.Background(), "enablePlugin", protocol.Args{ID: string(id), On: on}, nil)
}

func (c *Client) ReloadPlugin(id domain.PluginID) error {
	return c.call(context.Background(), "reloadPlugin", protocol.Args{ID: string(id)}, nil)
}

func (c *Client) RollbackPlugin(id domain.PluginID, generation int) error {
	return c.call(context.Background(), "rollbackPlugin", protocol.Args{ID: string(id), N: generation}, nil)
}

func (c *Client) RemovePlugin(id domain.PluginID) error {
	return c.call(context.Background(), "removePlugin", protocol.Args{ID: string(id)}, nil)
}

func (c *Client) ConfigurePlugin(id domain.PluginID, values json.RawMessage) error {
	return c.call(context.Background(), "configurePlugin", protocol.Args{ID: string(id), Raw: values}, nil)
}

func (c *Client) RunViewAction(id domain.PluginID, view string, action domain.ViewAction) error {
	return c.call(context.Background(), "runViewAction", protocol.Args{ID: string(id), View: view, Action: &action}, nil)
}

func (c *Client) CallViewAction(id domain.PluginID, view string, action domain.ViewAction) (json.RawMessage, error) {
	var out json.RawMessage
	err := c.call(context.Background(), "callViewAction", protocol.Args{ID: string(id), View: view, Action: &action}, &out)
	return out, err
}

func (c *Client) UndoChange(id domain.ChangeID) error {
	return c.call(context.Background(), "undoChange", protocol.Args{ID: string(id)}, nil)
}
