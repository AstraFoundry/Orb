package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"sync"

	sdk "github.com/coder/acp-go-sdk"
	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/llm"
	"orb.local/core/plugin"
	"orb.local/core/proactive"
	"orb.local/core/realtime"
	"orb.local/core/task"
	"orb.local/orbd/infrastructure/hearing"
	"orb.local/orbd/infrastructure/keychain"
	"orb.local/orbd/infrastructure/plugins"
	"orb.local/orbd/infrastructure/surface"
)

// pluginHooks is filled after the plugin manager opens. ACP and lookout
// close over it from earlier in startup.
type pluginHooks struct {
	mu      sync.Mutex
	enabled func(domain.PluginID) bool
	mcp     func() []sdk.McpServer
	main    func() string
	worker  func() string
}

func (h *pluginHooks) lookoutOn(fallback bool) bool {
	if h == nil {
		return fallback
	}
	h.mu.Lock()
	fn := h.enabled
	h.mu.Unlock()
	if fn == nil {
		return fallback
	}
	return fallback && fn(plugin.IDLookout)
}

func (h *pluginHooks) mcpServers() []sdk.McpServer {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	fn := h.mcp
	h.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn()
}

func (h *pluginHooks) mainPrompt() string {
	return h.slot("agent.main")
}

func (h *pluginHooks) workerPrompt() string {
	return h.slot("agent.worker")
}

func (h *pluginHooks) slot(name string) string {
	if h == nil {
		return ""
	}
	h.mu.Lock()
	fn := h.main
	if name == "agent.worker" {
		fn = h.worker
	}
	h.mu.Unlock()
	if fn == nil {
		return ""
	}
	return fn()
}

// pluginGate forwards /plugin-mcp/ once the manager exists.
type pluginGate struct {
	mu sync.Mutex
	h  http.Handler
}

func (g *pluginGate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	h := g.h
	g.mu.Unlock()
	if h == nil {
		http.NotFound(w, r)
		return
	}
	h.ServeHTTP(w, r)
}

func (g *pluginGate) Set(h http.Handler) {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.h = h
	g.mu.Unlock()
}

type schedulerTriggers struct{ s *proactive.Scheduler }

func (a schedulerTriggers) Add(ctx context.Context, tr domain.Trigger) (domain.TriggerID, error) {
	if a.s == nil {
		return "", nil
	}
	created, err := a.s.Create(ctx, proactive.Rule{Trigger: tr})
	if err != nil {
		return "", err
	}
	return created.ID, nil
}

func (a schedulerTriggers) Remove(ctx context.Context, id domain.TriggerID) error {
	if a.s == nil {
		return nil
	}
	return a.s.Delete(ctx, id)
}

func (e *engine) openPlugins(dir string, gate *pluginGate, hooks *pluginHooks, keys *keychain.Store, scheduler *proactive.Scheduler, surfaces *surface.Store, srv *surface.Server, mcpBase string) error {
	mgr, err := plugins.Open(filepath.Join(dir, "plugins"), plugins.Options{
		Log: e.log,
		Hooks: plugins.Hooks{
			Language:    func() string { return string(e.Orb.Snapshot().Settings.Language) },
			SelfImprove: func() domain.SelfImprove { return e.Orb.Snapshot().Settings.SelfImprove },
			VoiceBusy:   func() bool { return e.pageTurnBusy() },
			Post: func(topic string, body []byte) error {
				if e.surfaces == nil {
					return nil
				}
				_, err := e.surfaces.PutTopicPost(topic, body, "plugin-"+topic)
				if err == nil && e.plugins != nil {
					e.plugins.Dispatch(e.ctx, "feed.posted", map[string]any{"topic": topic})
				}
				return err
			},
			Model: func(ctx context.Context, prompt string) (domain.ViewNode, error) {
				if e.pageTurnBusy() || e.hasActiveTasks() {
					return domain.ViewNode{}, errModelBusy
				}
				return e.fillViewModel(ctx, prompt)
			},
			Apply:    e.applyPluginSettings,
			Secret:   func(name string) (string, error) { return keys.ReadService(e.ctx, "orb.plugin."+name) },
			Speak:    func(text string) { e.Say(text) },
			Changed:  e.changed,
			Triggers: schedulerTriggers{s: scheduler},
		},
	})
	if err != nil {
		return err
	}
	e.plugins = mgr
	mgr.SetBaseURL(mcpBase)
	mgr.SetJudge(plugins.ModelJudge{Model: e.slot})
	if e.pluginTools != nil {
		bridge := e.pluginTools
		bridge.Set(func() []map[string]any { return plugins.PluginToolDefs() }, mgr.CallPluginTool)
		bridge.SetChecked(func(ok bool) {
			e.plugins.NoteVoice(plugins.VoiceSample{SurfaceOK: &ok})
		})
	}
	if surfaces != nil {
		surfaces.Widgets = mgr.WidgetCatalog()
		surfaces.WidgetLines = mgr.WidgetLines
		surfaces.PromptExtra = func() string {
			slots, _ := mgr.Slots()
			return slots["surface.writing"]
		}
	}
	if srv != nil {
		srv.Plugin = mgr.Handler()
	}
	if gate != nil {
		gate.Set(mgr.Handler())
	}
	if hooks != nil {
		hooks.mu.Lock()
		hooks.enabled = mgr.Enabled
		hooks.mcp = func() []sdk.McpServer { return pluginServers(mgr) }
		hooks.main = func() string { slots, _ := mgr.Slots(); return slots["agent.main"] }
		hooks.worker = func() string { slots, _ := mgr.Slots(); return slots["agent.worker"] }
		hooks.mu.Unlock()
	}
	return nil
}

func pluginServers(m *plugins.Manager) []sdk.McpServer {
	var out []sdk.McpServer
	for _, ep := range m.MCPEndpoints() {
		out = append(out, sdk.McpServer{
			Http: &sdk.McpServerHttpInline{
				Type: "http", Name: ep.Name, Url: ep.URL,
				Headers: []sdk.HttpHeader{{Name: "Authorization", Value: "Bearer " + ep.Token}},
			},
		})
	}
	return out
}

func (e *engine) applyPluginSettings(effect map[domain.PluginID]json.RawMessage) {
	voice := plugins.ParseVoice(effect[plugin.IDVoice])
	hearing.SetSpeechOnset(voice.Onset)
	hearing.SetEndpointSilence(voice.EndOfTurn)
	hearing.SetContinuationSilence(voice.Continuation)
	realtime.SetStageLimits(voice.StageSentences, voice.StageRunes)
	if e.lookout != nil {
		e.lookout.SetInterval(plugins.ParseLookout(effect[plugin.IDLookout]))
	}
	if e.notes != nil {
		e.notes.EnrichTimeout = plugins.ParseEnrichTimeout(effect[plugin.IDSurface])
	}
}

func (e *engine) InstallPlugin(source string) error {
	if e.plugins == nil {
		return e.Orb.InstallPlugin(source)
	}
	return e.plugins.Install(source)
}

func (e *engine) EnablePlugin(id domain.PluginID, on bool) error {
	if e.plugins == nil {
		return e.Orb.EnablePlugin(id, on)
	}
	return e.plugins.Enable(id, on)
}

func (e *engine) ReloadPlugin(id domain.PluginID) error {
	if e.plugins == nil {
		return e.Orb.ReloadPlugin(id)
	}
	return e.plugins.Reload(id)
}

func (e *engine) RollbackPlugin(id domain.PluginID, generation int) error {
	if e.plugins == nil {
		return e.Orb.RollbackPlugin(id, generation)
	}
	return e.plugins.Rollback(id, generation)
}

func (e *engine) RemovePlugin(id domain.PluginID) error {
	if e.plugins == nil {
		return e.Orb.RemovePlugin(id)
	}
	return e.plugins.Remove(id)
}

func (e *engine) ConfigurePlugin(id domain.PluginID, values json.RawMessage) error {
	if e.plugins == nil {
		return e.Orb.ConfigurePlugin(id, values)
	}
	return e.plugins.Configure(id, values)
}

func (e *engine) RunViewAction(id domain.PluginID, view string, action domain.ViewAction) error {
	if e.plugins == nil {
		return e.Orb.RunViewAction(id, view, action)
	}
	return e.plugins.RunAction(id, view, action)
}

func (e *engine) CallViewAction(id domain.PluginID, view string, action domain.ViewAction) (json.RawMessage, error) {
	if e.plugins == nil {
		return e.Orb.CallViewAction(id, view, action)
	}
	return e.plugins.CallAction(id, view, action)
}

func (e *engine) UndoChange(id domain.ChangeID) error {
	if e.plugins == nil {
		return e.Orb.UndoChange(id)
	}
	return e.plugins.Undo(id)
}

func (e *engine) voiceProfile(st application.State, page bool) realtime.Profile {
	p := voiceProfile(st, page)
	if e.plugins == nil {
		return p
	}
	slots, replace := e.plugins.Slots()
	p.Slots = slots
	p.PersonaReplace = replace
	p.ReplyLength = plugins.ParseVoice(e.plugins.Effective(plugin.IDVoice)).ReplyLength
	p.Plugins = true
	return p
}

var errModelBusy = errors.New("the main agent is busy")

func (e *engine) fillViewModel(ctx context.Context, prompt string) (domain.ViewNode, error) {
	if e.slot == nil {
		return domain.ViewNode{}, errModelBusy
	}
	stream, err := e.slot.Stream(ctx, llm.Request{Messages: []llm.Message{
		{Role: "system", Content: "Reply with one JSON object, an Orb View tree. Use stack, text, stat, and button. No markdown."},
		{Role: "user", Content: prompt},
	}})
	if err != nil {
		return domain.ViewNode{}, err
	}
	var b strings.Builder
	for delta := range stream {
		if delta.Err != nil {
			return domain.ViewNode{}, delta.Err
		}
		b.WriteString(delta.Text)
	}
	raw := strings.TrimSpace(b.String())
	raw = strings.TrimPrefix(raw, "```json")
	raw = strings.TrimPrefix(raw, "```")
	raw = strings.TrimSuffix(raw, "```")
	var node domain.ViewNode
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &node); err != nil || node.Type == "" {
		return domain.ViewNode{}, errors.New("the model did not return a view")
	}
	return node, nil
}

func (e *engine) observePluginTask(ev task.Event) {
	if e.plugins == nil {
		return
	}
	switch ev.Kind {
	case "created":
		if ev.Task.Origin == task.FromTrigger || ev.Task.Origin == task.FromMonitor {
			e.plugins.SetProactive(string(ev.Task.ID), true)
		}
		e.plugins.Dispatch(e.ctx, "goal.opened", map[string]any{"task": string(ev.Task.ID), "origin": string(ev.Task.Origin)})
	case "state":
		if !ev.Task.State.Terminal() {
			return
		}
		ok := ev.Task.State == task.Completed
		e.plugins.NoteVoice(plugins.VoiceSample{BranchOK: &ok})
		payload := map[string]any{"task": string(ev.Task.ID), "state": string(ev.Task.State)}
		if len(ev.Task.Sessions) > 0 {
			e.plugins.Dispatch(e.ctx, "task.done", payload)
		}
		e.plugins.Dispatch(e.ctx, "goal.done", payload)
		e.plugins.SetProactive(string(ev.Task.ID), false)
	}
}
