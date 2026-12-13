package plugins

import (
	"errors"
	"fmt"
	"html"
	"os"
	"strings"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/plugin"
)

func (m *Manager) ask(id domain.PluginID, n int, dir string, report plugin.Report, missing []domain.PluginPermission, first bool) error {
	m.mu.Lock()
	st := m.state.Plugins[id]
	st.Proposal = n
	st.Asked = missing
	if first && m.running[id] == nil {
		st.Enabled = false
	}
	m.state.Plugins[id] = st
	name := report.Manifest.Name
	if name == "" {
		name = string(id)
	}
	item := m.feedItem(id, n, name, missing)
	m.upsertFeedLocked(item)
	body := m.postXML(id, name, missing)
	if err := m.saveLocked(); err != nil {
		m.mu.Unlock()
		return err
	}
	m.mu.Unlock()
	if m.hooks.Post != nil {
		if err := m.hooks.Post("plugin:"+string(id), []byte(body)); err != nil && m.log != nil {
			m.log.Warn("plugin ask", "plugin", id, "err", err)
		}
	}
	m.touch()
	return nil
}

func (m *Manager) feedItem(id domain.PluginID, n int, name string, missing []domain.PluginPermission) domain.FeedItem {
	zh := m.language() == string(application.SimplifiedChinese)
	title := "Turn on " + name + "?"
	body := "It is ready. You can turn it off or undo it in Plugins."
	if zh {
		title = "开启" + name + "？"
		body = "已经准备好。可以在插件里关闭或撤销。"
	}
	if len(missing) > 0 {
		body = permissionSentence(missing, zh)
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

func (m *Manager) postXML(id domain.PluginID, name string, missing []domain.PluginPermission) string {
	zh := m.language() == string(application.SimplifiedChinese)
	headline := "Turn on " + name + "?"
	why := "It is ready to run."
	section := "It would"
	foot := "You can turn it off or undo it any time in Plugins."
	on, later := "Turn on", "Not now"
	if zh {
		headline = "开启" + name + "？"
		why = "它可以开始运行了。"
		section = "它会"
		foot = "随时可以在插件里关闭或撤销。"
		on, later = "开启", "暂不"
	}
	if len(missing) == 0 {
		why = "A new version is ready."
		if zh {
			why = "新的一版已经准备好。"
		}
	}
	var items strings.Builder
	lines := permissionLines(missing, zh)
	if len(lines) == 0 {
		lines = []string{why}
	}
	for _, line := range lines {
		fmt.Fprintf(&items, "<li>%s</li>", html.EscapeString(line))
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
		html.EscapeString(headline), html.EscapeString(why), html.EscapeString(section),
		items.String(), html.EscapeString(foot), html.EscapeString(string(id)),
		html.EscapeString(on), html.EscapeString(later))
}

func permissionSentence(perms []domain.PluginPermission, zh bool) string {
	return strings.Join(permissionLines(perms, zh), " ")
}

func permissionLines(perms []domain.PluginPermission, zh bool) []string {
	var lines []string
	for _, perm := range perms {
		lines = append(lines, permissionLine(perm, zh))
	}
	return lines
}

func permissionLine(perm domain.PluginPermission, zh bool) string {
	scope := perm.Scope
	switch perm.Kind {
	case domain.PermitNetwork:
		if zh {
			return "访问 " + scope
		}
		return "Reach " + scope
	case domain.PermitRead:
		if zh {
			return "读取 " + scope
		}
		return "Read " + scope
	case domain.PermitWrite:
		if zh {
			return "写入 " + scope
		}
		return "Write " + scope
	case domain.PermitExec:
		if zh {
			return "运行它自己的命令"
		}
		return "Run its own commands"
	case domain.PermitFeed:
		if zh {
			return "发到动态"
		}
		return "Post to the Feed"
	case domain.PermitSpeak:
		if zh {
			return "主动开口"
		}
		return "Speak unprompted"
	case domain.PermitSettings:
		if zh {
			return "更改设置"
		}
		return "Change settings"
	case domain.PermitHarness:
		if zh {
			return "调整 Orb 的说话和规划"
		}
		return "Change how Orb speaks and plans"
	case domain.PermitWindow:
		if zh {
			return "在窗口里加一块界面"
		}
		return "Add something to the window"
	case domain.PermitSecrets:
		if zh {
			return "读取钥匙串里的 " + scope
		}
		return "Read the secret " + scope
	default:
		return plugin.FormatPermission(perm)
	}
}

func (m *Manager) upsertFeedLocked(item domain.FeedItem) {
	for i := range m.feed {
		if m.feed[i].ID == item.ID {
			m.feed[i] = item
			return
		}
	}
	m.feed = append(m.feed, item)
}

func (m *Manager) dropFeedLocked(id domain.PluginID) {
	var kept []domain.FeedItem
	for _, item := range m.feed {
		if item.Plugin == id && item.Kind == domain.FeedSuggestion {
			continue
		}
		kept = append(kept, item)
	}
	m.feed = kept
}

// Act handles a Feed button. handled is false when the item is not a plugin ask.
func (m *Manager) Act(id domain.FeedID, actionID string) (bool, error) {
	if m == nil {
		return false, nil
	}
	m.mu.Lock()
	var item domain.FeedItem
	found := false
	for _, candidate := range m.feed {
		if candidate.ID == id {
			item = candidate
			found = true
			break
		}
	}
	m.mu.Unlock()
	if !found || item.Plugin == "" {
		return false, nil
	}
	value := actionID
	for _, action := range item.Actions {
		if action.ID == actionID {
			if action.Kind == domain.FeedPluginOn {
				value = "on"
			}
			if action.Kind == domain.FeedReject {
				value = "not-now"
			}
		}
	}
	return true, m.Answer(item.Plugin, value)
}

// Answer grants an ask or leaves the plugin as it was.
func (m *Manager) Answer(id domain.PluginID, value string) error {
	m.mu.Lock()
	st, ok := m.state.Plugins[id]
	if !ok || st.Proposal == 0 {
		m.mu.Unlock()
		if value == "not-now" || value == "on" {
			return nil
		}
		return errors.New("That plugin is not waiting for an answer.")
	}
	n := st.Proposal
	asked := append([]domain.PluginPermission(nil), st.Asked...)
	m.dropFeedLocked(id)
	if value != "on" {
		st.Proposal = 0
		st.Asked = nil
		m.state.Plugins[id] = st
		_ = m.saveLocked()
		m.mu.Unlock()
		m.NoteDeclined(id)
		m.touch()
		return nil
	}
	for _, perm := range asked {
		perm.Granted = true
		replaced := false
		for i := range st.Granted {
			if st.Granted[i].Kind == perm.Kind && st.Granted[i].Scope == perm.Scope {
				st.Granted[i].Granted = true
				replaced = true
			}
		}
		if !replaced {
			st.Granted = append(st.Granted, perm)
		}
	}
	st.Proposal = 0
	st.Asked = nil
	m.state.Plugins[id] = st
	_ = m.saveLocked()
	m.mu.Unlock()
	dir := m.archiveDir(id, n)
	if _, err := os.Stat(dir); err != nil {
		m.mu.Lock()
		dir = m.folderLocked(id)
		m.mu.Unlock()
	}
	report := plugin.Check(os.DirFS(dir), m.env(id))
	if len(report.Problems) > 0 {
		return errors.New(report.Problems[0].Message)
	}
	if m.voiceBusy() {
		m.mu.Lock()
		m.queued[id] = queuedGen{N: n, Dir: dir, Report: report}
		m.mu.Unlock()
		return nil
	}
	name := report.Manifest.Name
	return m.swapIn(id, n, dir, report, domain.ChangeEnabled, "Turned on "+name, "")
}
