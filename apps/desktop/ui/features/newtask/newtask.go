// Package newtask starts a session on a mounted agent by hand: which agent,
// in which folder, doing what.
package newtask

import (
	"strings"

	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/desktop/ui/entities/agent"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// State is the dialog's state.
type State struct {
	Open   bool
	agent  string
	prompt string
	cwd    string
	sel    kit.SelectState
}

// Show opens the dialog for an agent.
func (st *State) Show(store *runtime.Store, id domain.AgentID) {
	st.Open = true
	st.prompt = ""
	st.cwd = store.State.Settings.Workspace
	for _, a := range store.State.Agents {
		if a.ID == id {
			st.agent = a.Name
		}
	}
}

// Render draws the dialog while open; onStarted gets the new session.
func Render(c *ui.Context, t theme.Tokens, store *runtime.Store, st *State, onStarted func(domain.SessionID)) {
	if !st.Open {
		return
	}
	cat := store.Copy()
	var names []string
	ids := map[string]domain.AgentID{}
	for _, a := range store.State.Agents {
		if a.Availability == domain.AgentReady && a.Enabled {
			names = append(names, a.Name)
			ids[a.Name] = a.ID
		}
	}
	if st.agent == "" && len(names) > 0 {
		st.agent = names[0]
	}
	sunbeam.Dialog(c, &st.Open, cat.Text(copy.SessionNewTitle), func() {
		ui.Column(c).FillWidth().Gap(14).Children(func() {
			field(c, t, cat.Text(copy.SessionAgent), func() {
				var opts []kit.Option
				for _, n := range names {
					opts = append(opts, kit.Option{Value: n, Label: n, Mark: agent.Mark(ids[n])})
				}
				kit.Select(c, t, &st.sel, &st.agent, opts).FillWidth()
			})
			field(c, t, cat.Text(copy.SessionNewPrompt), func() {
				sunbeam.Field(c, ui.TextArea(c, &st.prompt).Lines(3, 8).FillWidth().AutoFocus().FontSize(theme.Body+1))
			})
			field(c, t, cat.Text(copy.SessionNewFolder), func() {
				sunbeam.Field(c, ui.TextInput(c, &st.cwd).FillWidth().Font(theme.MonoFont).FontSize(theme.Body))
			})
			ui.Row(c).Justify(ui.End).Margin(6, 0, 0, 0).Children(func() {
				ready := strings.TrimSpace(st.prompt) != "" && ids[st.agent] != ""
				sunbeam.PrimaryButton(c, cat.Text(copy.SessionNewStart)).Disabled(!ready).OnClick(func() {
					id, err := store.Orb.OpenSession(application.OpenSession{Agent: ids[st.agent], Cwd: st.cwd, Prompt: strings.TrimSpace(st.prompt)})
					if err == nil {
						st.Open = false
						onStarted(id)
					}
				})
			})
		})
	})
}

func field(c *ui.Context, t theme.Tokens, label string, build func()) {
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Text(c, label).FontSize(theme.Caption + 0.5).FontWeight(500).TextColor(t.Muted)
		build()
	})
}
