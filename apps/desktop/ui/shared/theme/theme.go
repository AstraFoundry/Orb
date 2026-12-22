// Package theme resolves Orb's semantic tokens from Sunbeam, AstraFoundry's
// design system (github.com/AstraFoundry/design/packages/mygo/sunbeam): warm
// ink neutrals, one yellow, flat chrome and raised floating layers. Views use
// these tokens only; no view picks a physical color. Orb adds one color
// Sunbeam has no token for: the warning orange for something waiting on the
// user.
package theme

import (
	"fmt"
	"strings"
	"time"

	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
)

// Type scale in DIPs. Steps are at least 1.15× apart, so hierarchy comes
// from size and weight, not from shades of gray.
const (
	Hero    = 40 // Fraunces, the one display line of a screen
	Display = 28
	Title   = 20
	Lead    = 17 // Orb's spoken reply
	Heading = 15
	Body    = 13
	Caption = 11.5
)

// Display and text families. Fraunces and IBM Plex Sans are Sunbeam's faces;
// the system face stands in where they are not installed.
const (
	DisplayFont = "Fraunces"
	TextFont    = "IBM Plex Sans"
	MonoFont    = "JetBrains Mono"
)

// Radii, from Sunbeam. Nested corners are computed (inner = outer − inset).
const (
	RadiusXS      = sunbeam.RadiusXS
	RadiusSM      = sunbeam.RadiusSM
	RadiusMD      = sunbeam.RadiusMD
	RadiusControl = sunbeam.RadiusLG
	RadiusCard    = sunbeam.RadiusXL
	RadiusTile    = sunbeam.RadiusTile
	RadiusPill    = sunbeam.RadiusFull
)

// Spacing by relationship: tight inside a group, generous between groups.
const (
	GapTight   = 4
	GapRelated = 8
	GapGroup   = 28
	Gutter     = 24
)

// Window geometry.
const (
	SidebarWidth = 248
	FeedWidth    = 340
	TitleBar     = 44 // the hidden title bar's height, where the traffic lights sit
	// DockOrb is the Orb's size resting at the top right, away from Home;
	// DockReserve is the room a title bar leaves for it at its end.
	DockOrb     = 26
	DockReserve = 14 + DockOrb + 14
)

var (
	warningLight = ui.Hex("#e6780a")
	warningDark  = ui.Hex("#f29233")
)

// Tokens are semantic colors resolved for the current appearance.
type Tokens struct {
	Dark bool

	Canvas   ui.Color // the window's ground
	Sidebar  ui.Color // the flat sidebar's ground
	Card     ui.Color // grouped surfaces on the canvas
	Border   ui.Color // edges of cards and controls
	Hairline ui.Color // dividers inside a card
	Text     ui.Color
	Muted    ui.Color
	Faint    ui.Color
	Subtle   ui.Color // quiet fills: wells, keycaps, inline code

	Accent     ui.Color // yellow: the one primary action, the awake Orb
	AccentText ui.Color // ink on yellow
	AccentSoft ui.Color // yellow wash for a selected or highlighted row
	AccentInk  ui.Color // the accent as a line or text on a surface

	Success ui.Color
	Danger  ui.Color
	Warning ui.Color // something waits on the user
	Info    ui.Color

	Scrim     ui.Color // shadows and halos, keyed off ink-900
	FlatFace  ui.Color
	FlatHover ui.Color

	// The raised texture, for the one card in a set that waits on the user
	// (Sunbeam's Card emphasis focus): a face gradient, a translucent edge,
	// a highlight inside the top edge, on shadow level 3.
	RaisedFrom      ui.Color
	RaisedTo        ui.Color
	RaisedEdge      ui.Color
	RaisedHighlight ui.Color
	Shadow3         []sunbeam.Shadow
	// The rest of Sunbeam's raised material, for floating layers in the web
	// shell and their controls: the control shadow, the yellow primary face
	// and the panel surface.
	RaisedShadow           []sunbeam.Shadow
	RaisedPressed          ui.Color
	RaisedPrimaryFrom      ui.Color
	RaisedPrimaryTo        ui.Color
	RaisedPrimaryEdge      ui.Color
	RaisedPrimaryHighlight ui.Color
	PanelFrom              ui.Color
	PanelTo                ui.Color
	PanelEdge              ui.Color
	PanelHighlight         ui.Color
	PanelShadow            []sunbeam.Shadow

	// Orb figure colors: a ceramic ball, paper asleep and yellow awake, as
	// the app icon draws it. Sunbeam has no amber or cream; they are the
	// figure's own, used nowhere else.
	OrbPaper    ui.Color // the sleeping Orb: paper
	OrbPaperMid ui.Color // the paper's terminator, warm
	OrbShade    ui.Color // the paper's turned-away side
	OrbLit      ui.Color // the awake Orb: yellow 500
	OrbAmber    ui.Color // the yellow's terminator, where light scatters under the glaze
	OrbDeep     ui.Color // the yellow's core shadow
	OrbCream    ui.Color // the room's light on the rim
	MoonPaper   ui.Color // the moons' paper
}

// Resolve returns the tokens of c's current appearance.
func Resolve(c *ui.Context) Tokens {
	return For(c.Theme() != nil && c.Theme().Dark)
}

// For returns the tokens of the light or the dark appearance.
func For(dark bool) Tokens {
	p := sunbeam.Light()
	if dark {
		p = sunbeam.Dark()
	}
	t := Tokens{
		Dark:                   dark,
		Canvas:                 p.Background,
		Sidebar:                p.Background.Mix(p.Foreground, 0.025),
		Card:                   p.Card,
		Border:                 p.Border,
		Hairline:               p.Border.Mix(p.Card, 0.5),
		Text:                   p.Foreground,
		Muted:                  p.MutedForeground,
		Faint:                  p.Faint,
		Subtle:                 p.Muted,
		Accent:                 p.Primary,
		AccentText:             p.PrimaryForeground,
		AccentSoft:             p.Accent,
		AccentInk:              p.AccentForeground,
		Success:                p.Success,
		Danger:                 p.Danger,
		Warning:                warningLight,
		Info:                   p.Info,
		Scrim:                  p.Scrim,
		FlatFace:               p.FlatFace,
		FlatHover:              p.FlatFaceHover,
		RaisedFrom:             p.RaisedFaceFrom,
		RaisedTo:               p.RaisedFaceTo,
		RaisedEdge:             p.RaisedEdge,
		RaisedHighlight:        p.RaisedHighlight,
		Shadow3:                p.Shadow3,
		RaisedShadow:           p.RaisedShadow,
		RaisedPressed:          p.RaisedFacePressed,
		RaisedPrimaryFrom:      p.RaisedPrimaryFrom,
		RaisedPrimaryTo:        p.RaisedPrimaryTo,
		RaisedPrimaryEdge:      p.RaisedPrimaryEdge,
		RaisedPrimaryHighlight: p.RaisedPrimaryHighlight,
		PanelFrom:              p.PanelFaceFrom,
		PanelTo:                p.PanelFaceTo,
		PanelEdge:              p.PanelEdge,
		PanelHighlight:         p.PanelHighlight,
		PanelShadow:            p.PanelShadow,
		OrbPaper:               sunbeam.Ink50,
		OrbPaperMid:            ui.RGB(228, 216, 199),
		OrbShade:               ui.RGB(150, 139, 127),
		OrbLit:                 sunbeam.Yellow500,
		OrbAmber:               ui.RGB(242, 150, 0),
		OrbDeep:                ui.RGB(150, 70, 0),
		OrbCream:               ui.RGB(255, 238, 204),
		MoonPaper:              ui.RGB(255, 255, 255),
	}
	if dark {
		t.Warning = warningDark
		t.Sidebar = p.Background.Mix(p.Foreground, 0.035)
		t.OrbPaper = sunbeam.Ink200
		t.OrbPaperMid = ui.RGB(186, 170, 150)
		t.OrbShade = sunbeam.Ink600
		t.OrbDeep = ui.RGB(124, 56, 0)
		t.MoonPaper = sunbeam.Ink200
	}
	return t
}

// CSS returns the semantic colors as CSS custom properties, so web content
// shown inside the window (the feed's embedded shell) paints with the same
// tokens as the native views.
func (t Tokens) CSS() map[string]string {
	p := sunbeam.Light()
	if t.Dark {
		p = sunbeam.Dark()
	}
	hex := func(c ui.Color) string { return fmt.Sprintf("#%02x%02x%02x%02x", c.R, c.G, c.B, c.A) }
	shadow := func(list []sunbeam.Shadow) string {
		var out []string
		for _, s := range list {
			inset := ""
			if s.Inset {
				inset = "inset "
			}
			out = append(out, fmt.Sprintf("%s%gpx %gpx %gpx %gpx %s", inset, s.X, s.Y, s.Blur, s.Spread, hex(s.Color)))
		}
		return strings.Join(out, ", ")
	}
	return map[string]string{
		"--raised-shadow": shadow(t.RaisedShadow), "--raised-face-pressed": hex(t.RaisedPressed),
		"--raised-primary-from": hex(t.RaisedPrimaryFrom), "--raised-primary-to": hex(t.RaisedPrimaryTo),
		"--raised-primary-edge": hex(t.RaisedPrimaryEdge), "--raised-primary-highlight": hex(t.RaisedPrimaryHighlight),
		"--panel-face-from": hex(t.PanelFrom), "--panel-face-to": hex(t.PanelTo), "--panel-edge": hex(t.PanelEdge),
		"--panel-highlight": hex(t.PanelHighlight), "--panel-shadow": shadow(t.PanelShadow),
		"--raised-face-from": hex(t.RaisedFrom), "--raised-face-to": hex(t.RaisedTo),
		"--raised-edge": hex(t.RaisedEdge), "--raised-highlight": hex(t.RaisedHighlight),
		"--shadow-3":  shadow(t.Shadow3),
		"--well-face": hex(p.WellFace), "--well-shadow": shadow(p.WellShadow),
		"--canvas": hex(t.Canvas), "--sidebar": hex(t.Sidebar), "--card": hex(t.Card),
		"--border": hex(t.Border), "--hairline": hex(t.Hairline),
		"--text": hex(t.Text), "--muted": hex(t.Muted), "--faint": hex(t.Faint), "--subtle": hex(t.Subtle),
		"--accent": hex(t.Accent), "--accent-text": hex(t.AccentText), "--accent-soft": hex(t.AccentSoft), "--accent-ink": hex(t.AccentInk),
		"--success": hex(t.Success), "--danger": hex(t.Danger), "--warning": hex(t.Warning), "--info": hex(t.Info),
		"--scrim": hex(t.Scrim), "--flat": hex(t.FlatFace), "--flat-hover": hex(t.FlatHover), "--flat-face-pressed": hex(p.FlatFacePressed),
	}
}

// Apply themes the window with Sunbeam in IBM Plex Sans and returns the
// tokens. Call it first in every root view.
func Apply(c *ui.Context) Tokens {
	th := sunbeam.Theme(c.Theme().Dark)
	th.Font = TextFont
	c.SetTheme(th)
	return Resolve(c)
}

// Motion curves and durations, from Sunbeam.
var (
	EaseOut    = ui.CubicBezier(0.22, 1, 0.36, 1)
	EaseInOut  = ui.CubicBezier(0.65, 0, 0.35, 1)
	EaseDrawer = ui.CubicBezier(0.32, 0.72, 0, 1)

	// Page moves a page in when the route changes.
	Page = ui.Animation{Duration: 320 * time.Millisecond, Ease: EaseOut}
	// Fade is how things arrive and leave: a short fade in place, no rise,
	// no scale, no bounce.
	Fade = ui.Animation{Duration: 160 * time.Millisecond, Ease: EaseOut}
	// Settle moves something already on screen to a new shape.
	Settle = ui.Animation{Duration: 240 * time.Millisecond, Ease: EaseInOut}
	// Quick answers input: hover and press.
	Quick = ui.Animation{Duration: 120 * time.Millisecond, Ease: EaseOut}
)
