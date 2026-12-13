// Package icons exposes the vendored Lucide icon set (ISC, see svg/LICENSE)
// and the model providers' marks from LobeHub Icons (MIT, see
// svg/LICENSE-lobehub). Monochrome icons are tinted by ui.Icon.
package icons

import (
	"embed"
	"path"

	"github.com/egoist/mygo/ui"
)

//go:embed svg/*.svg
var files embed.FS

func load(name string) *ui.SVG {
	data, err := files.ReadFile("svg/" + name + ".svg")
	if err != nil {
		panic(err)
	}
	return ui.MustParseSVG(data)
}

var (
	AppWindow     = load("app-window")
	ArrowLeft     = load("arrow-left")
	ArrowRight    = load("arrow-right")
	ArrowUp       = load("arrow-up")
	ArrowUpRight  = load("arrow-up-right")
	AtSign        = load("at-sign")
	AudioLines    = load("audio-lines")
	Bell          = load("bell")
	BellOff       = load("bell-off")
	Bookmark      = load("bookmark")
	Brain         = load("brain")
	Check         = load("check")
	ChevronDown   = load("chevron-down")
	ChevronRight  = load("chevron-right")
	CircleAlert   = load("circle-alert")
	CircleCheck   = load("circle-check")
	CircleDot     = load("circle-dot")
	CirclePause   = load("circle-pause")
	Clock         = load("clock")
	Code          = load("code")
	Copy          = load("copy")
	CPU           = load("cpu")
	Ellipsis      = load("ellipsis")
	ExternalLink  = load("external-link")
	Eye           = load("eye")
	File          = load("file")
	FileDiff      = load("file-diff")
	FileText      = load("file-text")
	Folder        = load("folder")
	CircleUser    = load("circle-user")
	LogOut        = load("log-out")
	GitBranch     = load("git-branch")
	Globe         = load("globe")
	Hand          = load("hand")
	House         = load("house")
	Info          = load("info")
	Keyboard      = load("keyboard")
	Lightbulb     = load("lightbulb")
	ListChecks    = load("list-checks")
	Lock          = load("lock")
	MessageCircle = load("message-circle")
	Mic           = load("mic")
	MicOff        = load("mic-off")
	Minus         = load("minus")
	Newspaper     = load("newspaper")
	Package       = load("package")
	Pencil        = load("pencil")
	Pin           = load("pin")
	PinOff        = load("pin-off")
	Plug          = load("plug")
	Plus          = load("plus")
	Puzzle        = load("puzzle")
	Radio         = load("radio")
	RefreshCw     = load("refresh-cw")
	Search        = load("search")
	Settings      = load("settings")
	Sparkles      = load("sparkles")
	Square        = load("square")
	Target        = load("target")
	Terminal      = load("terminal")
	Trash         = load("trash")
	TriangleAlert = load("triangle-alert")
	UserCheck     = load("user-check")
	WandSparkles  = load("wand-sparkles")
	Workflow      = load("workflow")
	X             = load("x")
	Zap           = load("zap")

	// Plugins (ADR 031): what a plugin adds, its history, and the trend of a stat.
	Activity          = load("activity")
	Blocks            = load("blocks")
	Bot               = load("bot")
	FolderOpen        = load("folder-open")
	Gauge             = load("gauge")
	History           = load("rotate-ccw-clock")
	Layers            = load("layers")
	LayoutDashboard   = load("layout-dashboard")
	Power             = load("power")
	RotateCCW         = load("rotate-ccw")
	ScrollText        = load("scroll-text")
	Shield            = load("shield")
	ShieldCheck       = load("shield-check")
	Timer             = load("timer")
	TrendingDown      = load("trending-down")
	TrendingUp        = load("trending-up")
	Undo              = load("undo-2")
	BookOpen          = load("book-open")
	ChevronLeft       = load("chevron-left")
	Inbox             = load("inbox")
	KeyRound          = load("key-round")
	Palette           = load("palette")
	SlidersHorizontal = load("sliders-horizontal")
	SquareTerminal    = load("square-terminal")
	Volume2           = load("volume-2")
	Wrench            = load("wrench")
)

// Named returns a vendored Lucide icon by name, for icons chosen at run
// time such as a project's glyph (ADR 024); ok is false for an unknown name.
func Named(name string) (*ui.SVG, bool) {
	if name == "" || name != path.Base(name) {
		return nil, false
	}
	data, err := files.ReadFile("svg/" + name + ".svg")
	if err != nil {
		return nil, false
	}
	svg, err := ui.ParseSVG(data)
	return svg, err == nil
}
