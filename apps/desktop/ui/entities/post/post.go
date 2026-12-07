// Package post presents the feed's posts: their kinds, ranks and the roles
// of the agents commenting on them.
package post

import (
	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/theme"
)

// Kind returns the word and icon of a post kind.
func Kind(k domain.PostKind) (copy.Key, *ui.SVG) {
	switch k {
	case domain.PostDeliverable:
		return copy.KindDeliverable, icons.Package
	case domain.PostWatch:
		return copy.KindWatch, icons.Eye
	case domain.PostIdea:
		return copy.KindIdea, icons.Lightbulb
	}
	return copy.KindBrief, icons.FileText
}

// Rank returns the word and the bar color of a rank. Blocking is the warning
// color, worth a look is ink, quiet is faint: yellow stays Orb's.
func Rank(t theme.Tokens, r domain.FeedRank) (copy.Key, ui.Color) {
	switch r {
	case domain.FeedBlocking:
		return copy.RankBlocking, t.Warning
	case domain.FeedSpeak:
		return copy.RankSpeak, t.Text
	}
	return copy.RankQuiet, t.Border
}

// Role returns the word of a commenter's role.
func Role(r domain.CommentRole) copy.Key {
	switch r {
	case domain.CommentExecutor:
		return copy.RoleExecutor
	case domain.CommentReviewer:
		return copy.RoleReviewer
	case domain.CommentWatcher:
		return copy.RoleWatcher
	}
	return copy.RoleHuman
}

// Files is "1 file" or "N files".
func Files(cat copy.Catalog, n int) string {
	if n == 1 {
		return cat.Text(copy.FeedFile)
	}
	return cat.Format(copy.FeedFilesN, n)
}
