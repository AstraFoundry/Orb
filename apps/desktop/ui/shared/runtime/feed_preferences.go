package runtime

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"orb.local/core/domain"
	"orb.local/core/editorial"
	"orb.local/core/surface"
	"orb.local/desktop/ui/shared/copy"
)

// FeedProposal belongs to the native window. Page tools can stage a draft,
// but only a native user gesture can persist it.
type FeedProposal struct {
	Rules    []editorial.Rule
	Markdown string
	Saving   bool
	Replace  bool
	revision int64
	loaded   bool
}

func (s *Store) FeedPreferenceAction() PageAction {
	return PageAction{
		Tool: domain.PageTool{Name: "propose_feed_preferences", Risk: domain.PageWrite,
			Description: "Propose up to four changes the user requested to their Feed. Use plain keywords for focus, less, only or exclude. Use short prose for style or coverage. Specify days for temporary changes. Pass changes or a single verbatim request such as follow astronomy. Use replace only when asked to replace all instructions. The user reviews and applies them on Home.",
			Parameters: Schema([]string{}, map[string]any{
				"request": Str("A single unambiguous topic request in English or Chinese."),
				"replace": map[string]any{"type": "boolean"},
				"changes": map[string]any{"type": "array", "minItems": 1, "maxItems": 4, "items": map[string]any{
					"type": "object", "required": []string{"kind", "value"}, "properties": map[string]any{
						"kind":  Str("Preference", "focus", "less", "only", "exclude", "style", "depth", "language", "layout", "visual", "cover"),
						"value": Str("One topic or instruction, in the reader's language."),
						"days":  map[string]any{"type": "integer", "minimum": 0, "maximum": 365},
					}}}})},
		Run: func(raw json.RawMessage) (string, error) {
			var args struct {
				Request string
				Replace bool
				Changes []struct {
					Kind, Value string
					Days        int
				}
			}
			if err := Args(raw, &args); err != nil {
				return "", err
			}
			if len(args.Changes) > 4 || s.FeedProposal != nil && s.FeedProposal.Saving {
				return "", editorial.ErrInvalid
			}
			now := time.Now()
			lines := []string{}
			if args.Request != "" {
				if len(args.Changes) != 0 {
					return "", editorial.ErrInvalid
				}
				lines = append(lines, editorial.Propose(args.Request, "", now))
			}
			for _, change := range args.Changes {
				v := strings.TrimSpace(change.Value)
				if v == "" || utf8.RuneCountInString(v) > 100 || strings.ContainsAny(v, "|\n\r") || strings.ContainsAny(change.Kind, ": \r\n|") || change.Kind == "source" || change.Days < 0 || change.Days > 365 {
					return "", editorial.ErrInvalid
				}
				line := fmt.Sprintf("- %s: %s", change.Kind, v)
				if change.Days > 0 {
					line += " | until=" + now.AddDate(0, 0, change.Days).UTC().Format(time.RFC3339)
				}
				lines = append(lines, line)
			}
			draft := strings.Join(lines, "\n")
			plan, err := editorial.Compile(draft, now)
			if err != nil || len(plan.Rules) == 0 || len(plan.Rules) != len(lines) {
				return "", editorial.ErrInvalid
			}
			profile := s.Reader.Page.Profile
			s.FeedProposal = &FeedProposal{Rules: plan.Rules, Markdown: draft, Replace: args.Replace, revision: profile.Revision, loaded: profile.IntervalMinutes > 0}
			return "Preview shown. Waiting for the reader to apply it.", nil
		}}
}

func (s *Store) ApplyFeedProposal() {
	proposal := s.FeedProposal
	provider, ok := s.Surfaces.(ReaderProvider)
	if !ok || proposal == nil || proposal.Saving {
		return
	}
	proposal.Saving = true
	go func() {
		page, err := provider.Stories("for-you", "")
		if err == nil && proposal.loaded && page.Profile.Revision != proposal.revision {
			err = editorial.ErrConflict
		}
		if err == nil {
			p := page.Profile
			if proposal.Replace {
				p.Instructions = ""
			}
			p.Instructions = strings.TrimSpace(p.Instructions + "\n" + proposal.Markdown)
			p.Action = "refresh"
			_, err = provider.Preferences(p, false)
		}
		s.Apply(func() {
			if s.FeedProposal != proposal {
				return
			}
			proposal.Saving = false
			if err != nil {
				key := "reader.failed"
				if errors.Is(err, editorial.ErrConflict) || errors.Is(err, surface.ErrConflict) {
					key = "reader.conflict"
					s.FeedProposal = nil
				}
				s.Notice(Notice{Text: s.Copy().Text(copy.Key(key)), Type: "error"})
				return
			}
			s.FeedProposal = nil
			s.Notice(Notice{Text: s.Copy().Text("reader.updated")})
		})
	}()
}
