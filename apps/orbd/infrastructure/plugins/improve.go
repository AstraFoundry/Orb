package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strings"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/llm"
	"orb.local/core/plugin"
)

func (m *Manager) loadDrafts() {
	if m.drafts == nil {
		m.drafts = map[domain.PluginID]*draftState{}
	}
	root := filepath.Join(m.dir, ".drafts")
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".meta.json") {
			continue
		}
		var d draftState
		if readJSON(filepath.Join(root, name), &d) != nil || d.ID == "" {
			continue
		}
		m.drafts[d.ID] = &d
	}
}

func (m *Manager) saveDraftLocked(d *draftState) error {
	if d == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Join(m.dir, ".drafts"), 0o755); err != nil {
		return err
	}
	return writeJSON(m.draftMetaPath(d.ID), d)
}

func (m *Manager) previousPrompts(id domain.PluginID) map[string]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	dir := ""
	st := m.state.Plugins[id]
	if st.Live > 0 {
		dir = m.archiveDir(id, st.Live)
	}
	if dir == "" || !dirExists(dir) {
		if live := m.running[id]; live != nil {
			dir = live.dir
		}
	}
	if dir == "" {
		return nil
	}
	return promptFiles(dir)
}

func (m *Manager) previousPrompt(id domain.PluginID, rel string) string {
	return m.previousPrompts(id)[rel]
}

func promptFiles(dir string) map[string]string {
	report := plugin.Check(os.DirFS(dir), plugin.Env{OrbVersion: orbVersion})
	out := map[string]string{}
	for _, item := range report.Manifest.Contributes.Prompts {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(item.File)))
		if err != nil {
			continue
		}
		out[item.File] = string(data)
	}
	return out
}

func (m *Manager) fragmentTextLocked(id domain.PluginID) string {
	live := m.running[id]
	if live == nil {
		return ""
	}
	return fragmentText(live.dir, live.manifest)
}

func fragmentText(dir string, manifest plugin.Manifest) string {
	var b strings.Builder
	for _, item := range manifest.Contributes.Prompts {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(item.File)))
		if err != nil {
			continue
		}
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.Write(data)
	}
	return b.String()
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func readCases(dir string, manifest plugin.Manifest) []plugin.Case {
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

func viewOK(dir string, manifest plugin.Manifest) map[string]bool {
	out := map[string]bool{}
	check := func(id, file string) {
		if file == "" {
			return
		}
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(file)))
		if err != nil {
			out[id] = false
			return
		}
		parsed, problems := plugin.ParseView(file, data)
		out[id] = len(problems) == 0 && (parsed.Tree == nil || len(domain.ValidateView(*parsed.Tree)) == 0)
	}
	for _, card := range manifest.Contributes.Cards {
		check(card.ID, card.View)
	}
	for _, page := range manifest.Contributes.Pages {
		check(page.ID, page.View)
	}
	return out
}

func stubTools(manifest plugin.Manifest) []llm.Tool {
	tools := []llm.Tool{
		{Name: "spawn_thinking", Description: "Hand work to the Main Agent.", Parameters: map[string]any{"type": "object"}},
		{Name: "get_current_time", Description: "Read the clock.", Parameters: map[string]any{"type": "object"}},
		{Name: "respond_permission", Description: "Relay a Feed decision.", Parameters: map[string]any{"type": "object"}},
		{Name: "get_agent_task_status", Description: "Read a handed-off task.", Parameters: map[string]any{"type": "object"}},
	}
	for _, tool := range manifest.Contributes.Tools {
		tools = append(tools, llm.Tool{Name: tool.Name, Description: tool.Description, Parameters: map[string]any{"type": "object"}})
	}
	return tools
}

// SetJudge installs the model used for evals. Nil uses none.
func (m *Manager) SetJudge(j Judge) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.judge = j
	m.mu.Unlock()
}

// SetProactive records whether a running task was opened by a trigger or a
// monitor; on false the task is over. A proactive turn may draft and must
// not propose, and while any proactive task runs no proposal goes out: the
// tools cannot tell which task called them, so the rule fails closed.
func (m *Manager) SetProactive(task string, on bool) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if on {
		if m.proactiveTasks == nil {
			m.proactiveTasks = map[string]bool{}
		}
		m.proactiveTasks[task] = true
		return
	}
	delete(m.proactiveTasks, task)
}

func (m *Manager) proactive() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.proactiveLocked()
}

func (m *Manager) proactiveLocked() bool { return len(m.proactiveTasks) > 0 }

// Propose posts the draft, or ships it when policy says so.
func (m *Manager) Propose(ctx context.Context, id domain.PluginID) error {
	if err := reservedDraft(id); err != nil {
		return err
	}
	m.mu.Lock()
	d := m.drafts[id]
	proactive := m.proactiveLocked()
	mode := m.selfImprove()
	m.mu.Unlock()
	if d == nil {
		return errors.New("There is no draft to propose.")
	}
	if d.Reported {
		return errors.New("This draft has used its three repair rounds.")
	}
	m.mu.Lock()
	early, why := plugin.Decide(plugin.Proposal{
		Initiative: d.Initiative, Proactive: proactive, UserAsked: d.UserAsked,
		Passed: true, Evidence: d.Evidence, DeclinedEvidence: m.declined[id],
		Mode: mode, ProposalsToday: m.proposalsTodayLocked(),
	})
	m.mu.Unlock()
	if early == plugin.ProposalRefuse {
		return errors.New(why)
	}
	report := m.inspect(id)
	if len(report.Problems) > 0 {
		return errors.New(report.Problems[0].Message)
	}
	outcome := m.evaluateDir(ctx, id, m.draftDir(id), true)
	if outcome.Score.Total > 0 {
		m.mu.Lock()
		if cur := m.drafts[id]; cur != nil {
			cur.Score = &outcome.Score
			_ = m.saveDraftLocked(cur)
		}
		m.mu.Unlock()
	}
	if outcome.Err != nil {
		return outcome.Err
	}
	return m.finishPropose(id, report, &outcome.Score)
}

// inspect checks a draft or the installed folder without counting a repair round.
func (m *Manager) inspect(id domain.PluginID) plugin.Report {
	dir, draft := m.targetDir(id)
	return plugin.Check(os.DirFS(dir), m.checkEnv(id, draft))
}

func (m *Manager) finishPropose(id domain.PluginID, report plugin.Report, score *domain.EvalScore) error {
	m.mu.Lock()
	d := m.drafts[id]
	if d == nil {
		m.mu.Unlock()
		return errors.New("There is no draft to propose.")
	}
	st := m.state.Plugins[id]
	fresh := m.running[id] == nil && st.Live == 0 && !stateHas(st)
	widened := plugin.Widened(granted(st), report.Permissions)
	if fresh {
		widened = plugin.Missing(nil, report.Permissions)
	}
	declined := m.declined[id]
	decision, why := plugin.Decide(plugin.Proposal{
		Initiative: d.Initiative, Proactive: m.proactiveLocked(), UserAsked: d.UserAsked,
		NewPlugin: fresh, NewPermission: len(widened) > 0, Passed: true,
		Evidence: d.Evidence, DeclinedEvidence: declined, Mode: m.selfImprove(),
		ProposalsToday: m.proposalsTodayLocked(),
	})
	if decision == plugin.ProposalRefuse {
		m.mu.Unlock()
		return errors.New(why)
	}
	if d.Initiative && !d.UserAsked {
		m.proposalAt = append(m.proposalAt, m.now())
		_ = m.saveSelfLocked()
	}
	whyText := d.Why
	evidence := d.Evidence
	signal := d.Signal
	m.mu.Unlock()
	if err := m.materializeDraft(id, report, score, signal, whyText); err != nil {
		return err
	}
	if decision == plugin.ProposalShip {
		return m.shipDraft(id, report, score, whyText, signal)
	}
	m.mu.Lock()
	m.askEvidence[id] = evidence
	n := m.state.Plugins[id].Proposal
	if n == 0 {
		n = m.state.Plugins[id].Live
	}
	m.mu.Unlock()
	return m.askProposal(id, n, report, widened, fresh, whyText, score)
}

func stateHas(st plugin.PluginState) bool {
	return st.InstalledAt.Unix() != 0 || st.Source != "" || len(st.Generations) > 0
}

func (m *Manager) proposalsTodayLocked() int {
	day := m.now().Format("2006-01-02")
	n := 0
	for _, at := range m.proposalAt {
		if at.Format("2006-01-02") == day {
			n++
		}
	}
	return n
}

func (m *Manager) materializeDraft(id domain.PluginID, report plugin.Report, score *domain.EvalScore, signal, why string) error {
	src := m.draftDir(id)
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.state.Plugins[id]
	if st.Source == "" {
		st.Source = domain.PluginOrb
		st.InstalledAt = m.now()
	}
	m.state.Plugins[id] = st
	n := plugin.NextGeneration(st.Generations)
	if err := m.archiveLocked(id, n, src, report, why); err != nil {
		return err
	}
	st = m.state.Plugins[id]
	if !st.Dev {
		m.installFromArchiveLocked(id, n)
	}
	for i := range st.Generations {
		if st.Generations[i].N != n {
			continue
		}
		st.Generations[i].By = domain.PluginOrb
		st.Generations[i].Score = score
		st.Generations[i].Signal = signal
		if why != "" {
			st.Generations[i].Note = why
		}
		st.Generations[i].Bullets = bulletCounts(src, report.Manifest, st.Generations[i].Bullets)
	}
	st.Proposal = n
	m.state.Plugins[id] = st
	if d := m.drafts[id]; d != nil {
		d.Generation = n
		d.Score = score
		_ = m.saveDraftLocked(d)
	}
	return m.saveLocked()
}

func bulletCounts(dir string, manifest plugin.Manifest, prev []plugin.BulletCount) []plugin.BulletCount {
	by := map[string]plugin.BulletCount{}
	for _, item := range prev {
		by[item.ID] = item
	}
	var out []plugin.BulletCount
	seen := map[string]bool{}
	for _, item := range manifest.Contributes.Prompts {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(item.File)))
		if err != nil {
			continue
		}
		for _, bullet := range plugin.ParseBullets(string(data)) {
			if seen[bullet.ID] {
				continue
			}
			seen[bullet.ID] = true
			count := by[bullet.ID]
			count.ID = bullet.ID
			out = append(out, count)
		}
	}
	return out
}

func (m *Manager) shipDraft(id domain.PluginID, report plugin.Report, score *domain.EvalScore, why, signal string) error {
	m.mu.Lock()
	st := m.state.Plugins[id]
	n := st.Proposal
	if n == 0 {
		n = st.Live
	}
	dir := m.archiveDir(id, n)
	m.mu.Unlock()
	title := "Updated " + report.Manifest.Name
	if err := m.swapIn(id, n, dir, report, domain.ChangeUpdated, title, why); err != nil {
		return err
	}
	m.mu.Lock()
	if len(m.changes) > 0 && m.changes[0].Plugin == id {
		m.changes[0].By = domain.PluginOrb
		m.changes[0].Score = score
		m.changes[0].Why = why
	}
	st = m.state.Plugins[id]
	st.Source = domain.PluginOrb
	for i := range st.Generations {
		if st.Generations[i].N == n {
			st.Generations[i].By = domain.PluginOrb
			st.Generations[i].Score = score
			st.Generations[i].Signal = signal
		}
	}
	m.state.Plugins[id] = st
	delete(m.drafts, id)
	m.installFromArchiveLocked(id, n)
	m.armWatchLocked(id, n, signal, score)
	_ = m.saveLocked()
	_ = os.Remove(m.draftMetaPath(id))
	m.mu.Unlock()
	_ = os.RemoveAll(m.draftDir(id))
	m.emitApply()
	m.touch()
	return nil
}

func (m *Manager) installFromArchiveLocked(id domain.PluginID, n int) {
	src := m.archiveDir(id, n)
	dest := m.installDir(id)
	_ = os.RemoveAll(dest)
	if err := copyTree(src, dest); err != nil {
		return
	}
	m.baseline[id] = folderSignature(dest)
}

func (m *Manager) askProposal(id domain.PluginID, n int, report plugin.Report, missing []domain.PluginPermission, fresh bool, why string, score *domain.EvalScore) error {
	m.mu.Lock()
	st := m.state.Plugins[id]
	st.Proposal = n
	st.Asked = missing
	if fresh {
		st.Enabled = false
	}
	m.state.Plugins[id] = st
	name := report.Manifest.Name
	if name == "" {
		name = string(id)
	}
	item := m.proposalFeed(id, n, name, why, score, missing)
	m.upsertFeedLocked(item)
	body := m.proposalXML(id, name, why, score, report, missing)
	if err := m.saveLocked(); err != nil {
		m.mu.Unlock()
		return err
	}
	m.mu.Unlock()
	if m.hooks.Post != nil {
		_ = m.hooks.Post("plugin:"+string(id), []byte(body))
	}
	m.touch()
	return nil
}

func (m *Manager) proposalFeed(id domain.PluginID, n int, name, why string, score *domain.EvalScore, missing []domain.PluginPermission) domain.FeedItem {
	zh := m.language() == string(application.SimplifiedChinese)
	title := "Turn on " + name + "?"
	if zh {
		title = "开启" + name + "？"
	}
	body := why
	if score != nil && score.Summary != "" {
		if body != "" {
			body += " "
		}
		body += score.Summary
	}
	on, later := "Turn on", "Not now"
	if zh {
		on, later = "开启", "暂不"
	}
	return domain.FeedItem{
		ID: domain.FeedID("plugin-" + string(id)), Kind: domain.FeedSuggestion,
		Title: title, Body: body, Source: "Plugins", Plugin: id, CreatedAt: m.now(),
		Actions: []domain.FeedAction{
			{ID: "on", Label: on, Kind: domain.FeedPluginOn, Ref: string(id), Option: fmt.Sprintf("%d", n), Primary: true},
			{ID: "not-now", Label: later, Kind: domain.FeedReject, Ref: string(id), Option: fmt.Sprintf("%d", n)},
		},
	}
}

func (m *Manager) proposalXML(id domain.PluginID, name, why string, score *domain.EvalScore, report plugin.Report, missing []domain.PluginPermission) string {
	zh := m.language() == string(application.SimplifiedChinese)
	headline := name
	if why != "" {
		headline = why
	}
	section := "What changes"
	on, later := "Turn on", "Not now"
	if zh {
		section = "改动"
		on, later = "开启", "暂不"
		if why == "" {
			headline = "开启" + name + "？"
		}
	}
	var items strings.Builder
	for _, line := range diffLines(report, zh) {
		fmt.Fprintf(&items, "<li>%s</li>", html.EscapeString(line))
	}
	for _, line := range permissionLines(missing, zh) {
		fmt.Fprintf(&items, "<li>%s</li>", html.EscapeString(line))
	}
	if items.Len() == 0 {
		fmt.Fprintf(&items, "<li>%s</li>", html.EscapeString(name))
	}
	eval := ""
	if score != nil {
		eval = score.Summary
	}
	return fmt.Sprintf(`<post version="1" id="p-plugin-%s" topic="plugin:%s" kind="idea" rank="speak">
<headline>%s</headline>
<why>%s</why>
<section title="%s">
<ul>%s</ul>
</section>
<p>%s</p>
<ask id="plugin-%s" recommend="on">
<option value="on">%s</option>
<option value="not-now">%s</option>
</ask>
</post>`, html.EscapeString(string(id)), html.EscapeString(string(id)),
		html.EscapeString(oneLine(headline)), html.EscapeString(why), html.EscapeString(section),
		items.String(), html.EscapeString(eval), html.EscapeString(string(id)),
		html.EscapeString(on), html.EscapeString(later))
}

func diffLines(report plugin.Report, zh bool) []string {
	var lines []string
	for _, item := range report.Contributes {
		switch item.Kind {
		case domain.ContributePrompt:
			lines = append(lines, item.Name+" → "+item.Target)
		case domain.ContributePatch:
			lines = append(lines, item.Name+" → "+item.Target)
		case domain.ContributeCard, domain.ContributePage, domain.ContributeBlock:
			lines = append(lines, item.Name)
		}
	}
	if len(lines) == 0 && zh {
		return []string{"一处改动"}
	}
	return lines
}

func (m *Manager) applyDraftsLocked(plugins []domain.Plugin) []domain.Plugin {
	if len(m.drafts) == 0 {
		return plugins
	}
	index := map[domain.PluginID]int{}
	for i := range plugins {
		index[plugins[i].ID] = i
	}
	var added []domain.Plugin
	for id, d := range m.drafts {
		name, desc, icon := draftFace(m.draftDir(id))
		gen := domain.PluginGeneration{
			N: d.Generation, At: d.At, By: domain.PluginOrb, Note: draftNote(d), Score: d.Score,
		}
		if i, ok := index[id]; ok {
			seen := false
			for _, item := range plugins[i].Generations {
				if item.N == gen.N && gen.N > 0 {
					seen = true
				}
			}
			if !seen {
				plugins[i].Generations = append([]domain.PluginGeneration{gen}, plugins[i].Generations...)
			}
			continue
		}
		if name == "" {
			name = string(id)
		}
		at := d.At
		if at.IsZero() {
			at = m.now()
		}
		added = append(added, domain.Plugin{
			ID: id, Name: name, Description: desc, Icon: icon,
			Source: domain.PluginOrb, Status: domain.PluginDraft, UpdatedAt: at,
			Generations: []domain.PluginGeneration{gen},
		})
	}
	return append(plugins, added...)
}

func draftNote(d *draftState) string {
	if d.Why != "" {
		return d.Why
	}
	return "Draft"
}

func draftFace(dir string) (name, desc, icon string) {
	data, err := os.ReadFile(filepath.Join(dir, "orb-plugin.json"))
	if err != nil {
		return "", "", ""
	}
	manifest, _ := plugin.Parse(data)
	return manifest.Name, manifest.Description, manifest.Icon
}

type selfFile struct {
	Proposals []time.Time       `json:"proposals,omitempty"`
	Declined  map[string]string `json:"declined,omitempty"`
	Evidence  map[string]string `json:"evidence,omitempty"`
}

func (m *Manager) loadSelf() {
	var file selfFile
	if readJSON(filepath.Join(m.dir, "self.json"), &file) != nil {
		return
	}
	m.proposalAt = file.Proposals
	m.declined = map[domain.PluginID]string{}
	for id, evidence := range file.Declined {
		m.declined[domain.PluginID(id)] = evidence
	}
	m.askEvidence = map[domain.PluginID]string{}
	for id, evidence := range file.Evidence {
		m.askEvidence[domain.PluginID(id)] = evidence
	}
}

func (m *Manager) saveSelfLocked() error {
	file := selfFile{Proposals: m.proposalAt, Declined: map[string]string{}, Evidence: map[string]string{}}
	for id, evidence := range m.declined {
		file.Declined[string(id)] = evidence
	}
	for id, evidence := range m.askEvidence {
		file.Evidence[string(id)] = evidence
	}
	return writeJSON(filepath.Join(m.dir, "self.json"), file)
}

// NoteDeclined records a Not now so the same evidence is not proposed again.
func (m *Manager) NoteDeclined(id domain.PluginID) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.declined == nil {
		m.declined = map[domain.PluginID]string{}
	}
	if evidence := m.askEvidence[id]; evidence != "" {
		m.declined[id] = evidence
	}
	delete(m.askEvidence, id)
	_ = m.saveSelfLocked()
}

// Dispatch runs hooks for one harness event. Hook output is discarded.
// turn.user is skipped past 300ms.
func (m *Manager) Dispatch(ctx context.Context, event string, payload any) {
	if m == nil || event == "" {
		return
	}
	if event == "turn.user" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 300*time.Millisecond)
		defer cancel()
	}
	m.RunEvent(ctx, event, payload)
}

// VoiceReadTools are the read-only plugin tools on the voice agent.
func (m *Manager) VoiceReadTools() []VoiceTool {
	if m == nil {
		return nil
	}
	object := json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"additionalProperties":false}`)
	list := json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)
	return []VoiceTool{
		{Name: "plugin_list", Description: "List installed plugins and drafts. Read-only.", Input: list},
		{Name: "plugin_view", Description: "Read one plugin's manifest, files, generations and scores. Read-only.", Input: object},
	}
}

// ListText is what plugin_list returns.
func (m *Manager) ListText() string {
	proj, _ := m.Project("")
	var b strings.Builder
	for _, item := range proj.Plugins {
		if item.Source == domain.PluginBuiltIn && item.Status != domain.PluginOn && item.Status != domain.PluginOff {
			continue
		}
		fmt.Fprintf(&b, "%s\t%s\t%s\t%s\n", item.ID, item.Name, item.Status, item.Source)
	}
	if b.Len() == 0 {
		return "No plugins."
	}
	return b.String()
}

// ViewText is what plugin_view returns.
func (m *Manager) ViewText(id domain.PluginID) (string, error) {
	proj, _ := m.Project("")
	for _, item := range proj.Plugins {
		if item.ID != id {
			continue
		}
		raw, err := json.Marshal(item)
		if err != nil {
			return "", err
		}
		return string(raw), nil
	}
	return "", errors.New("That plugin is not installed.")
}

// PluginToolDefs are the MCP tools served next to the surface tools.
func PluginToolDefs() []map[string]any {
	str := map[string]any{"type": "string"}
	obj := func(props map[string]any, required ...string) map[string]any {
		result := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
		if len(required) > 0 {
			result["required"] = required
		}
		return result
	}
	def := func(name, description string, schema map[string]any) map[string]any {
		return map[string]any{"name": name, "description": description, "inputSchema": schema}
	}
	return []map[string]any{
		def("orb_plugin_list", "List installed plugins and drafts.", obj(map[string]any{})),
		def("orb_plugin_view", "Read one plugin: manifest, generations and scores.", obj(map[string]any{"id": str}, "id")),
		def("orb_plugin_spec", "The plugin spec sections a writer needs.", obj(map[string]any{})),
		def("orb_plugin_write", "Write one file into a draft. Refuses paths outside it and protected plugins.", obj(map[string]any{
			"id": str, "path": str, "content": str, "initiative": map[string]any{"type": "boolean"},
			"user_asked": map[string]any{"type": "boolean"}, "evidence": str, "signal": str, "why": str,
		}, "id", "path", "content")),
		def("orb_plugin_check", "Check a draft or an installed plugin. Every problem has a file, a line and a hint.", obj(map[string]any{"id": str}, "id")),
		def("orb_plugin_eval", "Evaluate a draft against the live baseline and the frozen suite.", obj(map[string]any{"id": str}, "id")),
		def("orb_plugin_propose", "Post the proposal, or ship it when self-improvement is auto and policy allows.", obj(map[string]any{
			"id": str, "why": str, "initiative": map[string]any{"type": "boolean"}, "evidence": str,
		}, "id")),
	}
}

// CallPluginTool runs one orb_plugin_* tool. handled is false for other names.
func (m *Manager) CallPluginTool(ctx context.Context, name string, raw json.RawMessage) (any, bool, error) {
	if m == nil || !strings.HasPrefix(name, "orb_plugin_") {
		return nil, false, nil
	}
	var args struct {
		ID         string `json:"id"`
		Path       string `json:"path"`
		Content    string `json:"content"`
		Initiative bool   `json:"initiative"`
		UserAsked  bool   `json:"user_asked"`
		Evidence   string `json:"evidence"`
		Signal     string `json:"signal"`
		Why        string `json:"why"`
	}
	if len(raw) > 0 && json.Unmarshal(raw, &args) != nil {
		return nil, true, errors.New("Those arguments are not a plugin tool call.")
	}
	id := domain.PluginID(args.ID)
	switch name {
	case "orb_plugin_list":
		return m.ListText(), true, nil
	case "orb_plugin_view":
		text, err := m.ViewText(id)
		return text, true, err
	case "orb_plugin_spec":
		return plugin.WriterSpec(), true, nil
	case "orb_plugin_write":
		err := m.WriteDraft(id, args.Path, []byte(args.Content), WriteOptions{
			Initiative: args.Initiative, UserAsked: args.UserAsked,
			Evidence: args.Evidence, Signal: args.Signal, Why: args.Why,
		})
		if err != nil {
			return nil, true, err
		}
		return map[string]any{"draft": string(id), "path": args.Path}, true, nil
	case "orb_plugin_check":
		report := m.CheckPlugin(id)
		return map[string]any{"problems": report.Problems, "name": report.Manifest.Name}, true, nil
	case "orb_plugin_eval":
		score, err := m.EvalPlugin(ctx, id)
		if err != nil {
			return map[string]any{"score": score, "error": err.Error()}, true, err
		}
		return score, true, nil
	case "orb_plugin_propose":
		if args.Why != "" || args.Initiative || args.Evidence != "" {
			m.mu.Lock()
			if d := m.drafts[id]; d != nil {
				if args.Why != "" {
					d.Why = args.Why
				}
				if args.Evidence != "" {
					d.Evidence = args.Evidence
				}
				if args.Initiative {
					d.Initiative = true
					d.UserAsked = false
				}
				_ = m.saveDraftLocked(d)
			}
			m.mu.Unlock()
		}
		err := m.Propose(ctx, id)
		if err != nil {
			return nil, true, err
		}
		return map[string]string{"proposed": string(id)}, true, nil
	default:
		return nil, false, nil
	}
}
