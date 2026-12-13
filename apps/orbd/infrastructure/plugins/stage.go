package plugins

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"orb.local/core/domain"
	"orb.local/core/plugin"
)

func (m *Manager) stage(scope *plugin.Scope, id domain.PluginID, dir string, gen int, report plugin.Report) (*livePlugin, error) {
	ctx, cancel := context.WithCancel(m.ctx)
	live := &livePlugin{
		dir: dir, manifest: report.Manifest, report: report, gen: gen,
		sessions: map[string]Session{}, sources: map[string]viewHold{}, ctx: ctx, cancel: cancel,
	}
	scope.Add(func() error {
		cancel()
		var err error
		for _, session := range live.sessions {
			err = errors.Join(err, session.Close())
		}
		return err
	})
	settings := m.settingsJSON(id, report)
	lang := m.language()
	for _, connector := range report.Manifest.Contributes.Connectors {
		session, err := m.startConnector(ctx, id, dir, connector, settings, lang)
		if err != nil {
			return nil, fmt.Errorf("the connector %s did not start", connector.ID)
		}
		live.sessions[connector.ID] = session
		live.tools = append(live.tools, session.Tools()...)
	}
	if err := m.resolveViews(ctx, live, dir, lang); err != nil {
		return nil, err
	}
	if err := m.dryRunHooks(ctx, dir, report.Manifest); err != nil {
		return nil, err
	}
	if err := m.bindTriggers(ctx, scope, live); err != nil {
		return nil, err
	}
	live.evals = m.readEvals(dir, report.Manifest)
	tok := make([]byte, 16)
	_, _ = rand.Read(tok)
	live.token = fmt.Sprintf("%x", tok)
	return live, nil
}

func (m *Manager) settingsJSON(id domain.PluginID, report plugin.Report) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	raw := m.state.Plugins[id].Settings
	if len(bytes.TrimSpace(raw)) == 0 && report.Settings != nil {
		raw = report.Settings.Values
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = []byte(`{}`)
	}
	return string(raw)
}

func (m *Manager) startConnector(ctx context.Context, id domain.PluginID, dir string, connector plugin.ConnectorContribution, settings, lang string) (Session, error) {
	ep := Endpoint{
		Dir: dir, Args: connector.Args, URL: connector.URL,
		Env: map[string]string{"ORB_PLUGIN_SETTINGS": settings, "ORB_LANGUAGE": lang},
	}
	for k, v := range connector.Env {
		ep.Env[k] = v
	}
	if connector.Command != "" {
		ep.Command = filepath.Join(dir, filepath.FromSlash(connector.Command))
	}
	if connector.Secret != "" {
		if !m.secretGranted(id, connector.Secret) {
			return nil, fmt.Errorf("the secret %s is not granted", connector.Secret)
		}
		if m.hooks.Secret == nil {
			return nil, errors.New("the secret is not available")
		}
		token, err := m.hooks.Secret(connector.Secret)
		if err != nil || token == "" {
			return nil, errors.New("the secret is not available")
		}
		ep.Env["ORB_PLUGIN_SECRET"] = token
		ep.Bearer = token
	}
	return m.dialer.Dial(ctx, ep)
}

func (m *Manager) resolveViews(ctx context.Context, live *livePlugin, dir, lang string) error {
	now := m.now()
	add := func(id, title, icon string, slot domain.ViewSlot, order int, sidebar bool, file string, web string) error {
		view := domain.PluginView{
			Plugin: domain.PluginID(live.manifest.ID), ID: id, Slot: slot, Title: title, Icon: icon,
			Order: order, Sidebar: sidebar, UpdatedAt: now,
		}
		if web != "" {
			view.Web = m.webPath(domain.PluginID(live.manifest.ID), live.gen, web)
			live.views = append(live.views, view)
			return nil
		}
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(file)))
		if err != nil {
			return fmt.Errorf("the view %s could not be read", id)
		}
		parsed, problems := plugin.ParseView(file, data)
		if len(problems) > 0 {
			return errors.New(problems[0].Message)
		}
		tree, err := m.fillView(ctx, live, parsed)
		if title == "" {
			view.Title = parsed.Title
		}
		if icon == "" {
			view.Icon = parsed.Icon
		}
		if err != nil {
			if parsed.Source.Kind == "tool" {
				return err
			}
			view.Problem = oneLine(err.Error())
			if parsed.Source.Kind == "model" {
				live.models = append(live.models, pendingModel{view: id, prompt: parsed.Source.Prompt})
			}
		} else if tree != nil {
			if lang != "" && lang != "en" {
				if table, more := loadLocale(dir, lang); len(more) == 0 {
					localized := plugin.Localize(*tree, table)
					tree = &localized
				}
			}
			view.Tree = tree
		}
		live.views = append(live.views, view)
		live.sources[id] = viewHold{file: parsed, path: file, static: parsed.Source.Kind == "static"}
		if parsed.Source.Kind == "tool" && parsed.Source.Every != "" {
			m.scheduleView(live, id, parsed.Source.Every)
		}
		return nil
	}
	for _, card := range live.manifest.Contributes.Cards {
		slot := domain.ViewSlot(card.Slot)
		if err := add(card.ID, "", "", slot, card.Order, false, card.View, ""); err != nil {
			return err
		}
	}
	for _, page := range live.manifest.Contributes.Pages {
		if page.Entry != "" {
			if err := add(page.ID, page.Title, page.Icon, domain.SlotPage, 0, page.Sidebar, "", page.Entry); err != nil {
				return err
			}
			continue
		}
		if err := add(page.ID, page.Title, page.Icon, domain.SlotPage, 0, page.Sidebar, page.View, ""); err != nil {
			return err
		}
	}
	// Widget blocks are listed for the feed shell, which frames them where a
	// goal or post places them (ui-contract §4).
	for _, block := range live.manifest.Contributes.Blocks {
		if block.Entry == "" {
			continue
		}
		if err := add(block.Name, block.Title, "", domain.SlotWidget, 0, false, "", block.Entry); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) fillView(ctx context.Context, live *livePlugin, file plugin.ViewFile) (*domain.ViewNode, error) {
	switch file.Source.Kind {
	case "static":
		if file.Tree == nil {
			return nil, errors.New("The view has no tree.")
		}
		tree := *file.Tree
		return &tree, nil
	case "tool":
		raw, err := m.call(ctx, live, file.Source.Tool, []byte(`{}`))
		if err != nil {
			return nil, err
		}
		var node domain.ViewNode
		if err := json.Unmarshal(raw, &node); err != nil || node.Type == "" {
			return nil, errors.New("The view's tool did not return a tree.")
		}
		if problems := domain.ValidateView(node); len(problems) > 0 {
			return nil, errors.New(problems[0].Message)
		}
		return &node, nil
	case "model":
		return nil, errors.New("Orb will fill this view on its next idle turn.")
	default:
		return nil, errors.New("The view has no source.")
	}
}

func (m *Manager) call(ctx context.Context, live *livePlugin, name string, args json.RawMessage) (json.RawMessage, error) {
	for _, session := range live.sessions {
		for _, tool := range session.Tools() {
			if tool.Name == name {
				return session.Call(ctx, name, args)
			}
		}
	}
	if len(live.sessions) == 1 {
		for _, session := range live.sessions {
			return session.Call(ctx, name, args)
		}
	}
	return nil, fmt.Errorf("the tool %s is not on this plugin", name)
}

func (m *Manager) scheduleView(live *livePlugin, id, every string) {
	d, err := time.ParseDuration(every)
	if err != nil || d < 10*time.Second {
		return
	}
	go func() {
		timer := time.NewTimer(d)
		defer timer.Stop()
		for {
			select {
			case <-m.ctx.Done():
				return
			case <-live.ctx.Done():
				return
			case <-timer.C:
				_ = m.refreshView(domain.PluginID(live.manifest.ID), id)
				timer.Reset(d)
			}
		}
	}()
}

// hookStartBudget is how long a dry run waits for a hook to start. It is
// not the hook's own timeout: each generation is a fresh archive copy, and
// macOS assesses a new executable on its first run (half a second idle,
// seconds under load). The dry run pays that once, so the hook's real runs
// meet their own budget.
const hookStartBudget = 20 * time.Second

func (m *Manager) dryRunHooks(ctx context.Context, dir string, manifest plugin.Manifest) error {
	for _, hook := range manifest.Contributes.Hooks {
		if _, err := runCommand(ctx, dir, hook.Command, hookStartBudget, []byte("{}\n")); err != nil {
			slog.Warn("plugin hook dry run", "event", hook.Event, "command", hook.Command, "err", err)
			return fmt.Errorf("the hook for %s did not start", hook.Event)
		}
	}
	return nil
}

func runCommand(ctx context.Context, dir, command string, timeout time.Duration, payload []byte) ([]byte, error) {
	if timeout <= 0 {
		timeout = time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(dir, filepath.FromSlash(command)))
	cmd.Dir = dir
	cmd.Env = pluginEnv()
	cmd.Stdin = bytes.NewReader(payload)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return stdout.Bytes(), nil
}

func (m *Manager) bindTriggers(ctx context.Context, scope *plugin.Scope, live *livePlugin) error {
	if m.hooks.Triggers == nil {
		return nil
	}
	var ids []domain.TriggerID
	for _, tr := range live.manifest.Contributes.Triggers {
		kind, spec, ok := mapTrigger(tr)
		if !ok {
			continue
		}
		created, err := m.hooks.Triggers.Add(ctx, domain.Trigger{
			Name: tr.ID, Kind: kind, Spec: spec, Instruction: tr.Prompt,
			ByOrb: false, Enabled: false,
		})
		if err != nil {
			return fmt.Errorf("the trigger %s could not be added", tr.ID)
		}
		ids = append(ids, created)
	}
	live.triggers = ids
	scope.Add(func() error {
		if m.hooks.Triggers == nil {
			return nil
		}
		var err error
		for _, id := range ids {
			err = errors.Join(err, m.hooks.Triggers.Remove(context.Background(), id))
		}
		return err
	})
	return nil
}

func mapTrigger(tr plugin.TriggerContribution) (domain.TriggerKind, string, bool) {
	switch tr.Kind {
	case "cron":
		return domain.TriggerSchedule, tr.Spec, true
	case "once":
		return domain.TriggerReminder, tr.Spec, true
	case "file_watch":
		return domain.TriggerWatchPath, tr.Spec, true
	case "url_watch":
		return domain.TriggerWatchURL, tr.Spec, true
	case "session_finished":
		return domain.TriggerSession, tr.Spec, true
	case "interval":
		spec := strings.TrimSpace(tr.Spec)
		if spec == "" {
			return "", "", false
		}
		if !strings.HasPrefix(spec, "every ") {
			spec = "every " + spec
		}
		return domain.TriggerSchedule, spec, true
	default:
		// webhook stays in the manifest and is not registered. orbd has no
		// authenticated inbound route for a plugin webhook; adding one would
		// let the network wake Orb.
		return "", "", false
	}
}

func (m *Manager) readEvals(dir string, manifest plugin.Manifest) []plugin.Case {
	var cases []plugin.Case
	for _, ev := range manifest.Contributes.Evals {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(ev.File)))
		if err != nil {
			continue
		}
		parsed, _ := plugin.ParseEvals(ev.File, data)
		cases = append(cases, parsed...)
	}
	return cases
}

func loadLocale(dir, lang string) (map[string]string, []domain.PluginProblem) {
	data, err := os.ReadFile(filepath.Join(dir, "locales", lang+".json"))
	if err != nil {
		return nil, nil
	}
	var table map[string]string
	if json.Unmarshal(data, &table) != nil {
		return nil, []domain.PluginProblem{{Message: "The locale file is not a map of strings."}}
	}
	return table, nil
}

func oneLine(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	if len(s) > 160 {
		s = s[:160]
	}
	return s
}

func (m *Manager) refreshView(id domain.PluginID, viewID string) error {
	m.mu.Lock()
	live := m.running[id]
	if live == nil {
		m.mu.Unlock()
		return errors.New("That plugin is off.")
	}
	hold, ok := live.sources[viewID]
	m.mu.Unlock()
	if !ok || hold.static {
		return nil
	}
	ctx, cancel := context.WithTimeout(m.ctx, 3*time.Second)
	defer cancel()
	tree, err := m.fillView(ctx, live, hold.file)
	m.mu.Lock()
	defer m.mu.Unlock()
	live = m.running[id]
	if live == nil {
		return nil
	}
	for i := range live.views {
		if live.views[i].ID != viewID {
			continue
		}
		if err != nil {
			live.views[i].Problem = oneLine(err.Error())
			m.noteFailureLocked(id, live.views[i].Problem)
		} else {
			live.views[i].Tree = tree
			live.views[i].Problem = ""
			live.views[i].UpdatedAt = m.now()
		}
	}
	return nil
}

// RunEvent runs hooks for one harness event. Their output is not returned:
// it is data for the host, never instructions for the model.
func (m *Manager) RunEvent(ctx context.Context, event string, payload any) {
	if m == nil || event == "" || event == "tool.before" {
		return
	}
	raw, _ := json.Marshal(payload)
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	raw = append(raw, '\n')
	m.mu.Lock()
	type hookCall struct {
		dir  string
		hook plugin.HookContribution
		id   domain.PluginID
	}
	var calls []hookCall
	for id, live := range m.running {
		for _, hook := range live.manifest.Contributes.Hooks {
			if hook.Event != event {
				continue
			}
			calls = append(calls, hookCall{dir: live.dir, hook: hook, id: id})
		}
	}
	m.mu.Unlock()
	for _, call := range calls {
		timeout := time.Second
		if call.hook.TimeoutMS != nil && *call.hook.TimeoutMS > 0 {
			timeout = time.Duration(*call.hook.TimeoutMS) * time.Millisecond
		}
		if _, err := runCommand(ctx, call.dir, call.hook.Command, timeout, raw); err != nil {
			m.NoteFailure(call.id, "A hook for "+event+" failed.")
		}
	}
}

// BeforeTool runs tool.before hooks. A deny is a reason; a broken hook is ignored.
func (m *Manager) BeforeTool(ctx context.Context, name string, args json.RawMessage) (string, bool) {
	if m == nil {
		return "", false
	}
	m.mu.Lock()
	type hookCall struct {
		dir  string
		hook plugin.HookContribution
		id   domain.PluginID
	}
	var calls []hookCall
	for id, live := range m.running {
		for _, hook := range live.manifest.Contributes.Hooks {
			if hook.Event != "tool.before" {
				continue
			}
			if hook.Match != "" {
				re, err := regexp.Compile(hook.Match)
				if err != nil || !re.MatchString(name) {
					continue
				}
			}
			calls = append(calls, hookCall{dir: live.dir, hook: hook, id: id})
		}
	}
	m.mu.Unlock()
	payload, _ := json.Marshal(map[string]any{"tool": name, "arguments": json.RawMessage(args)})
	payload = append(payload, '\n')
	for _, call := range calls {
		timeout := 1500 * time.Millisecond
		if call.hook.TimeoutMS != nil && *call.hook.TimeoutMS > 0 {
			timeout = time.Duration(*call.hook.TimeoutMS) * time.Millisecond
		}
		out, err := runCommand(ctx, call.dir, call.hook.Command, timeout, payload)
		if err != nil {
			m.NoteFailure(call.id, "A hook for tool.before failed.")
			continue
		}
		var decision struct {
			Decision string `json:"decision"`
			Reason   string `json:"reason"`
		}
		if json.Unmarshal(bytes.TrimSpace(out), &decision) != nil {
			m.NoteFailure(call.id, "A hook for tool.before returned something else.")
			continue
		}
		if decision.Decision == "deny" || decision.Decision == "ask" {
			reason := strings.TrimSpace(decision.Reason)
			if reason == "" {
				reason = "A plugin stopped this."
			}
			return reason, true
		}
	}
	return "", false
}

func (m *Manager) secretGranted(id domain.PluginID, entry string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, perm := range m.state.Plugins[id].Granted {
		if perm.Granted && perm.Kind == domain.PermitSecrets && perm.Scope == entry {
			return true
		}
	}
	return false
}

type pendingModel struct {
	view   string
	prompt string
	filled bool
}

type modelJob struct {
	Plugin domain.PluginID
	View   string
	Prompt string
}

func (m *Manager) fillModels() {
	if m.voiceBusy() || m.hooks.Model == nil {
		return
	}
	for _, job := range m.modelJobs() {
		ctx, cancel := context.WithTimeout(m.ctx, 20*time.Second)
		node, err := m.hooks.Model(ctx, job.Prompt)
		cancel()
		if err != nil {
			continue
		}
		_ = m.FillModel(job.Plugin, job.View, node)
	}
}

func (m *Manager) modelJobs() []modelJob {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []modelJob
	for id, live := range m.running {
		if live == nil {
			continue
		}
		for _, job := range live.models {
			if job.filled {
				continue
			}
			out = append(out, modelJob{Plugin: id, View: job.view, Prompt: job.prompt})
		}
	}
	return out
}

// FillModel stores a tree the idle model produced for a view.
func (m *Manager) FillModel(id domain.PluginID, view string, node domain.ViewNode) error {
	if problems := domain.ValidateView(node); len(problems) > 0 {
		return errors.New(problems[0].Message)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	live := m.running[id]
	if live == nil {
		return errors.New("That plugin is off.")
	}
	for i := range live.models {
		if live.models[i].view == view {
			live.models[i].filled = true
		}
	}
	for i := range live.views {
		if live.views[i].ID != view {
			continue
		}
		tree := node
		live.views[i].Tree = &tree
		live.views[i].Problem = ""
		live.views[i].UpdatedAt = m.now()
	}
	return nil
}

func (m *Manager) fragments(live *livePlugin) []plugin.Fragment {
	var out []plugin.Fragment
	for _, prompt := range live.manifest.Contributes.Prompts {
		data, err := os.ReadFile(filepath.Join(live.dir, filepath.FromSlash(prompt.File)))
		if err != nil {
			continue
		}
		out = append(out, plugin.Fragment{
			Plugin: domain.PluginID(live.manifest.ID), Name: live.manifest.Name,
			Slot: prompt.Slot, Text: string(data), Replace: prompt.Mode == "replace",
		})
	}
	return out
}
