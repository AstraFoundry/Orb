// Package triggers is the page of what Orb does on its own: schedules,
// reactions to sessions, and pages or folders it watches. Triggers Orb set
// up itself are marked, and stay off until the user turns them on.
package triggers

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// Render draws the page.
func Render(c *ui.Context, t theme.Tokens, store *runtime.Store) {
	cat := store.Copy()
	list := store.State.Triggers
	kit.Page(c, t, cat.Text(copy.TriggersTitle), cat.Text(copy.TriggersLead), nil, func() {
		if len(list) == 0 {
			kit.Card(c, t).Children(func() {
				kit.EmptyNote(c, t, cat.Text(copy.TriggersEmpty), cat.Text(copy.TriggersEmptyDetail))
			})
			return
		}
		kit.Rows(c, t, func() {
			for _, tr := range list {
				row(c.Key(tr.ID), t, store, cat, tr)
			}
		})
	})
}

func kindIcon(k domain.TriggerKind) *ui.SVG {
	switch k {
	case domain.TriggerSchedule:
		return icons.Clock
	case domain.TriggerSession:
		return icons.Workflow
	case domain.TriggerWatchURL:
		return icons.Globe
	case domain.TriggerWatchPath:
		return icons.Folder
	case domain.TriggerMonitorScreen:
		return icons.Eye
	case domain.TriggerMonitorAudio:
		return icons.AudioLines
	case domain.TriggerReminder:
		return icons.Bell
	}
	return icons.Zap
}

func row(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, tr domain.Trigger) {
	r := kit.Row(c).AlignItems(ui.Start).Transition(kit.Enter)
	r.Children(func() {
		ui.Box(c).Size(36, 36).Radius(10).Center().Background(t.Subtle).Children(func() {
			ui.Icon(c, kindIcon(tr.Kind)).Size(17, 17).TextColor(pick(tr.Enabled, t.Text, t.Faint))
		})
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tr.Name).FontSize(theme.Heading).FontWeight(500).TextColor(t.Text)
				if tr.ByOrb {
					ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
						ui.Box(c).Size(7, 7).Radius(3.5).Background(t.OrbLit)
						ui.Text(c, cat.Text(copy.TriggerByOrb)).FontSize(theme.Caption).TextColor(t.Muted)
					})
				}
			})
			ui.Text(c, When(cat, tr)).FontSize(theme.Body).TextColor(t.Text)
			ui.Text(c, tr.Instruction).FontSize(theme.Body).TextColor(t.Muted).LineHeight(1.45).MaxLines(2).Ellipsis("…")
			var meta []string
			if !tr.LastFired.IsZero() {
				last := cat.Format(copy.TriggerLast, kit.Since(cat, tr.LastFired))
				if tr.LastOutcome != "" {
					last += " · " + tr.LastOutcome
				}
				meta = append(meta, last)
			}
			if tr.Enabled && !tr.NextFire.IsZero() {
				meta = append(meta, cat.Format(copy.TriggerNext, kit.Until(cat, tr.NextFire)))
			}
			if len(meta) > 0 {
				ui.Text(c, strings.Join(meta, "   ")).FontSize(theme.Caption).TextColor(t.Faint)
			}
		})
		ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
			del := kit.Ghost(c, t, icons.Trash, cat.Text(copy.TriggerDelete)).OnClick(func() { _ = store.Orb.DeleteTrigger(tr.ID) })
			del.Opacity(del.AnimateTo("shown", pick(r.Hovered() || del.Focused(), float32(1), 0), theme.Quick))
			on := tr.Enabled
			if sunbeam.Switch(c, &on).Label(tr.Name).Changed() {
				_ = store.Orb.EnableTrigger(tr.ID, on)
			}
		})
	})
}

// When says when a trigger fires, in words.
func When(cat copy.Catalog, tr domain.Trigger) string {
	switch tr.Kind {
	case domain.TriggerSchedule:
		return Cron(cat, tr.Spec)
	case domain.TriggerSession:
		switch {
		case strings.HasPrefix(tr.Spec, "waiting"):
			return cat.Text(copy.TriggerWhenWaiting)
		case strings.HasPrefix(tr.Spec, "failed"):
			return cat.Text(copy.TriggerWhenFailed)
		}
		return cat.Text(copy.TriggerWhenFinished)
	case domain.TriggerReminder:
		if at, err := time.Parse(time.RFC3339, tr.Spec); err == nil {
			return kit.Until(cat, at)
		}
		return tr.Spec
	case domain.TriggerMonitorScreen, domain.TriggerMonitorAudio:
		return tr.Spec
	case domain.TriggerWatchURL, domain.TriggerWatchPath:
		target := strings.TrimPrefix(strings.TrimPrefix(tr.Spec, "https://"), "http://")
		return cat.Format(copy.TriggerWatching, target)
	}
	return tr.Spec
}

// Cron reads the common five-field schedules aloud; others show as written.
func Cron(cat copy.Catalog, spec string) string {
	f := strings.Fields(spec)
	if len(f) != 5 {
		return spec
	}
	zh := cat.Zh()
	if strings.HasPrefix(f[0], "*/") && f[1] == "*" && f[2] == "*" && f[3] == "*" && f[4] == "*" {
		n := strings.TrimPrefix(f[0], "*/")
		if zh {
			return "每 " + n + " 分钟"
		}
		return "Every " + n + " minutes"
	}
	m, err1 := strconv.Atoi(f[0])
	h, err2 := strconv.Atoi(f[1])
	if err1 != nil || err2 != nil || f[2] != "*" || f[3] != "*" {
		return spec
	}
	clock := fmt.Sprintf("%d:%02d", h, m)
	switch f[4] {
	case "*":
		if zh {
			return "每天 " + clock
		}
		return "Every day at " + clock
	case "1-5":
		if zh {
			return "工作日 " + clock
		}
		return "Weekdays at " + clock
	case "0,6", "6,0":
		if zh {
			return "周末 " + clock
		}
		return "Weekends at " + clock
	}
	if d, err := strconv.Atoi(f[4]); err == nil && d >= 0 && d <= 6 {
		if zh {
			return "每" + [...]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}[d] + " " + clock
		}
		return "Every " + [...]string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}[d] + " at " + clock
	}
	return spec
}

func pick[T any](cond bool, a, b T) T {
	if cond {
		return a
	}
	return b
}
