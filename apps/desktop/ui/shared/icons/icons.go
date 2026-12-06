// Package icons exposes the vendored Lucide icon set (ISC, see svg/LICENSE)
// and the model providers' marks from LobeHub Icons (MIT, see
// svg/LICENSE-lobehub). Monochrome icons are tinted by ui.Icon.
package icons

import (
	"embed"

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
	AudioLines    = load("audio-lines")
	Bell          = load("bell")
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
	CPU           = load("cpu")
	Copy          = load("copy")
	Ellipsis      = load("ellipsis")
	ExternalLink  = load("external-link")
	Eye           = load("eye")
	File          = load("file")
	FileDiff      = load("file-diff")
	Folder        = load("folder")
	Globe         = load("globe")
	Hand          = load("hand")
	House         = load("house")
	Info          = load("info")
	Keyboard      = load("keyboard")
	ListChecks    = load("list-checks")
	Lock          = load("lock")
	Mic           = load("mic")
	MicOff        = load("mic-off")
	Minus         = load("minus")
	Package       = load("package")
	Pencil        = load("pencil")
	Plus          = load("plus")
	Radio         = load("radio")
	RefreshCw     = load("refresh-cw")
	Search        = load("search")
	Settings      = load("settings")
	Sparkles      = load("sparkles")
	Square        = load("square")
	Terminal      = load("terminal")
	Trash         = load("trash")
	TriangleAlert = load("triangle-alert")
	WandSparkles  = load("wand-sparkles")
	Workflow      = load("workflow")
	X             = load("x")
	Zap           = load("zap")
)
