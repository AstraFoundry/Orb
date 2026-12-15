package protocol

import (
	"context"
	"encoding/json"
	"fmt"

	"orb.local/core/application"
	"orb.local/core/domain"
)

type Call struct {
	Method string `json:"method"`
	Args   Args   `json:"args"`
}

type Args struct {
	ID        string                     `json:"id,omitempty"`
	Text      string                     `json:"text,omitempty"`
	On        bool                       `json:"on,omitempty"`
	Briefing  bool                       `json:"briefing,omitempty"`
	RequestID string                     `json:"request_id,omitempty"`
	OptionID  string                     `json:"option_id,omitempty"`
	IDs       []string                   `json:"ids,omitempty"`
	Session   *application.OpenSession   `json:"session,omitempty"`
	Settings  map[string]json.RawMessage `json:"settings,omitempty"`
	Page      *domain.Page               `json:"page,omitempty"`
	Brain     *application.BrainConnect  `json:"brain,omitempty"`
	Kind      domain.ModelKind           `json:"kind,omitempty"`
	Speech    *application.SpeechConnect `json:"speech,omitempty"`
	// N is a plugin generation; Raw is plugin settings; View and Action
	// carry a plugin view's action (ADR 031).
	N      int                `json:"n,omitempty"`
	Raw    json.RawMessage    `json:"raw,omitempty"`
	View   string             `json:"view,omitempty"`
	Action *domain.ViewAction `json:"action,omitempty"`
}

// ActionPageTool is the host action that runs a page tool in the window:
// args domain.PageToolCall, result domain.PageToolResult (ADR 013).
const ActionPageTool = "page.tool"

// Dispatch translates an authenticated command into the unchanged UI facade.
func Dispatch(ctx context.Context, orb application.Orb, call Call) (any, error) {
	a := call.Args
	switch call.Method {
	case "listen":
		// A connection replay carries microphone state only.
		if host, ok := orb.(interface{ ListenWithBriefing() }); ok && a.On && a.Briefing {
			host.ListenWithBriefing()
		} else {
			orb.Listen(a.On)
		}
	case "interrupt":
		orb.Interrupt()
	case "say":
		orb.Say(a.Text)
	case "openSession":
		if a.Session == nil {
			return nil, fmt.Errorf("missing session request")
		}
		return orb.OpenSession(*a.Session)
	case "prompt":
		return nil, orb.Prompt(domain.SessionID(a.ID), a.Text)
	case "cancel":
		return nil, orb.Cancel(domain.SessionID(a.ID))
	case "close":
		return nil, orb.Close(domain.SessionID(a.ID))
	case "answer":
		return nil, orb.Answer(domain.SessionID(a.ID), a.RequestID, a.OptionID)
	case "timeline":
		return orb.Timeline(domain.SessionID(a.ID)), nil
	case "markRead":
		orb.MarkRead(domain.SessionID(a.ID))
	case "act":
		return nil, orb.Act(domain.FeedID(a.ID), a.OptionID)
	case "dismiss":
		orb.Dismiss(domain.FeedID(a.ID))
	case "enableTrigger":
		return nil, orb.EnableTrigger(domain.TriggerID(a.ID), a.On)
	case "deleteTrigger":
		return nil, orb.DeleteTrigger(domain.TriggerID(a.ID))
	case "learn":
		return nil, orb.Learn(a.Text)
	case "deleteSkill":
		return nil, orb.DeleteSkill(domain.SkillID(a.ID))
	case "forget":
		return nil, orb.Forget(domain.FactID(a.ID))
	case "probeAgents":
		orb.ProbeAgents()
	case "enableAgent":
		return nil, orb.EnableAgent(domain.AgentID(a.ID), a.On)
	case "scanBorrowables":
		orb.ScanBorrowables()
	case "borrow":
		return nil, orb.Borrow(a.IDs)
	case "connectBrain":
		if a.Brain == nil {
			return nil, fmt.Errorf("missing brain")
		}
		return nil, orb.ConnectBrain(*a.Brain)
	case "setBrainModel":
		return nil, orb.SetBrainModel(a.ID, a.Text)
	case "useBrainSource":
		return nil, orb.UseBrainSource(a.ID)
	case "previewVoice":
		orb.PreviewVoice(a.Text)
		return nil, nil
	case "installSpeechModel":
		orb.InstallSpeechModel()
		return nil, nil
	case "connectSpeech":
		if a.Speech == nil {
			return nil, fmt.Errorf("missing speech request")
		}
		return nil, orb.ConnectSpeech(*a.Speech)
	case "useSpeechSource":
		return nil, orb.UseSpeechSource(a.Kind, a.ID)
	case "selectSpeechModel":
		return nil, orb.SelectSpeechModel(a.Kind, a.ID, a.Text)
	case "installModel":
		return nil, orb.InstallModel(a.Kind, a.ID)
	case "setPage":
		if a.Page == nil {
			return nil, fmt.Errorf("missing page")
		}
		orb.SetPage(*a.Page)
		return nil, nil
	case "removeConnector":
		return nil, orb.RemoveConnector(domain.ConnectorID(a.ID))
	case "settings":
		change, err := settingsChange(a.Settings)
		if err != nil {
			return nil, err
		}
		return nil, orb.UpdateSettings(change)
	case "completeOnboarding":
		orb.CompleteOnboarding()
	case "requestMicrophone":
		return nil, orb.RequestMicrophone(ctx)
	case "installPlugin":
		return nil, orb.InstallPlugin(a.Text)
	case "enablePlugin":
		return nil, orb.EnablePlugin(domain.PluginID(a.ID), a.On)
	case "reloadPlugin":
		return nil, orb.ReloadPlugin(domain.PluginID(a.ID))
	case "rollbackPlugin":
		return nil, orb.RollbackPlugin(domain.PluginID(a.ID), a.N)
	case "removePlugin":
		return nil, orb.RemovePlugin(domain.PluginID(a.ID))
	case "configurePlugin":
		return nil, orb.ConfigurePlugin(domain.PluginID(a.ID), a.Raw)
	case "runViewAction":
		if a.Action == nil {
			return nil, fmt.Errorf("missing view action")
		}
		return nil, orb.RunViewAction(domain.PluginID(a.ID), a.View, *a.Action)
	case "callViewAction":
		if a.Action == nil {
			return nil, fmt.Errorf("missing view action")
		}
		return orb.CallViewAction(domain.PluginID(a.ID), a.View, *a.Action)
	case "undoChange":
		return nil, orb.UndoChange(domain.ChangeID(a.ID))
	default:
		return nil, fmt.Errorf("unknown daemon command")
	}
	return nil, nil
}

func SettingsDiff(before, after application.Settings) (map[string]json.RawMessage, error) {
	before.Suggestions = application.NormalizeSuggestions(before.Suggestions)
	after.Suggestions = application.NormalizeSuggestions(after.Suggestions)
	if len(before.Suggestions) > 0 && after.Suggestions == nil {
		after.Suggestions = []string{}
	}
	a, err := settingsFields(before)
	if err != nil {
		return nil, err
	}
	b, err := settingsFields(after)
	if err != nil {
		return nil, err
	}
	for field, value := range b {
		if string(a[field]) == string(value) {
			delete(b, field)
		}
	}
	return b, nil
}

func settingsFields(settings application.Settings) (map[string]json.RawMessage, error) {
	data, err := json.Marshal(settings)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	err = json.Unmarshal(data, &fields)
	return fields, err
}

func settingsChange(patch map[string]json.RawMessage) (func(*application.Settings), error) {
	fields, err := settingsFields(application.Settings{})
	if err != nil {
		return nil, err
	}
	for field, value := range patch {
		if _, ok := fields[field]; !ok || string(value) == "null" {
			return nil, fmt.Errorf("invalid setting %q", field)
		}
	}
	data, err := json.Marshal(patch)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &application.Settings{}); err != nil {
		return nil, fmt.Errorf("invalid settings update: %w", err)
	}
	return func(s *application.Settings) {
		_ = json.Unmarshal(data, s)
		s.Suggestions = application.NormalizeSuggestions(s.Suggestions)
	}, nil
}
