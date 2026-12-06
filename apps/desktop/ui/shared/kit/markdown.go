package kit

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"orb.local/desktop/ui/shared/theme"
)

// markdownOptions are kept per style, since the markdown view keeps what it
// parsed in them from frame to frame.
var markdownOptions = map[string]*markdown.Options{}

// Markdown shows short Markdown in Orb's type: body text at size, ink or
// muted, code on the subtle fill. Streaming text uses Stream.
func Markdown(c *ui.Context, t theme.Tokens, text string, size float32, muted, streaming bool) ui.Element {
	key := fmt.Sprint(size, muted, t.Dark)
	opts := markdownOptions[key]
	if opts == nil {
		th := markdown.DefaultTheme(c.Theme())
		th.FontSize = size
		th.LineHeight = 1.55
		th.Text = t.Text
		if muted {
			th.Text = t.Muted
		}
		th.Strong = t.Text
		th.Muted = t.Muted
		th.Link = t.AccentInk
		th.Code = t.Text
		th.CodeBackground = t.Subtle
		th.CodeFont = theme.MonoFont
		th.BlockSpacing = 0.6
		opts = &markdown.Options{Theme: th}
		markdownOptions[key] = opts
	}
	if streaming {
		return markdown.Stream(c, text, opts)
	}
	return markdown.View(c, text, opts)
}
