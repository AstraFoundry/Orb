package settings

import (
	"strconv"

	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

func protection(c *ui.Context, t theme.Tokens, store *runtime.Store) ui.Element {
	guard := store.Guard
	cat := store.Copy()
	var s application.VoiceGuardStatus
	if guard != nil {
		s = guard.Status()
	}
	busy := s.Preparing || s.Recording
	note := func(text string) { ui.Text(c, text).FontSize(theme.Body).LineHeight(1.45).TextColor(t.Muted).Grow(1) }
	var card ui.Element
	kit.Group(c, t, cat.Text(copy.GuardTitle), func() {
		card = kit.Rows(c.Key("card-voiceguard"), t, func() {
			if s.Problem != "" {
				kit.Row(c).Children(func() {
					kit.Dot(c, t.Warning, 7)
					key := map[application.VoiceGuardProblem]copy.Key{
						application.GuardModel: copy.GuardModel, application.GuardLoad: copy.GuardLoad, application.GuardMic: copy.GuardMic, application.GuardSave: copy.GuardSave, application.GuardSample: copy.GuardSample,
					}[s.Problem]
					note(cat.Text(key))
					if s.Problem == application.GuardLoad || s.Problem == application.GuardModel {
						sunbeam.Button(c, cat.Text(copy.OnbHearRetry)).OnClick(guard.Retry)
					}
				})
				if s.Problem == application.GuardLoad {
					return
				}
			}
			if busy {
				kit.Row(c).Children(func() {
					if s.Recording {
						kit.Dot(c, t.Warning, 7)
						note(cat.Format(copy.GuardRecording, s.Seconds))
					} else {
						note(cat.Text(copy.GuardPreparing))
					}
					sunbeam.Button(c, cat.Text(copy.AccountCancel)).OnClick(guard.Cancel)
				})
				return
			}
			kit.Row(c).Children(func() {
				kit.Label(c, t, cat.Text(copy.GuardWake), cat.Text(copy.GuardWakeHint))
				note(cat.Text(copy.GuardPrompt))
				if sunbeam.Switch(c, &s.Wake).Label(cat.Text(copy.GuardWake)).Changed() && guard != nil {
					guard.RequireWake(s.Wake)
				}
			})
			kit.Row(c).Children(func() {
				kit.Label(c, t, cat.Text(copy.GuardRestricted), cat.Text(copy.GuardRestrictedHint))
				if sunbeam.Switch(c, &s.Restricted).Label(cat.Text(copy.GuardRestricted)).Changed() && guard != nil {
					guard.RequireTrusted(s.Restricted)
				}
			})
			anyTrusted := false
			for _, v := range s.Profiles {
				anyTrusted = anyTrusted || v.Trusted
				kit.Row(c.Key("voiceprint-" + strconv.Itoa(v.ID))).Children(func() {
					name := cat.Format(copy.GuardProfile, v.ID)
					ui.Icon(c, icons.AudioLines).Size(16, 16).TextColor(t.Muted)
					label(c, t, name)
					if sunbeam.Switch(c, &v.Trusted).Label(cat.Format(copy.GuardTrust, name)).Changed() {
						guard.Trust(v.ID, v.Trusted)
					}
					kit.Ghost(c, t, icons.Trash, cat.Format(copy.GuardRemove, name)).OnClick(func() { guard.Remove(v.ID) })
				})
			}
			if s.Restricted && !anyTrusted {
				kit.Row(c).Children(func() { kit.Dot(c, t.Warning, 7); note(cat.Text(copy.GuardNone)) })
			}
			kit.Row(c).Children(func() {
				note(cat.Text(copy.GuardInstructions))
				if s.Active {
					sunbeam.Button(c, cat.Text(copy.GuardClose)).OnClick(func() { store.Orb.Listen(false) })
				} else {
					b := sunbeam.Button(c, cat.Text(copy.GuardRecord)).Disabled(guard == nil)
					if guard != nil {
						b.OnClick(guard.Record)
					}
				}
			})
		})
	})
	return card
}
