// Package typography registers Sunbeam's faces with MyGo: Fraunces for the
// display line, IBM Plex Sans for text and JetBrains Mono for code, all
// under the SIL Open Font License (see fonts/OFL-*.txt). Fraunces is a
// static instance of the variable font at 72 pt optical size, weight 400,
// as Sunbeam sets titles. Chinese falls back to the system's faces.
package typography

import (
	"embed"
	"io/fs"
	"sync"

	"github.com/egoist/mygo/ui"
)

//go:embed fonts/*.ttf
var files embed.FS

// Families, as Font and the theme take them.
const (
	Display = "Fraunces"
	Sans    = "IBM Plex Sans"
	Mono    = "JetBrains Mono"
)

// Files returns the font files by name ("IBMPlexSans-Regular.ttf"), for web
// content that declares the same faces with @font-face.
func Files() fs.FS {
	sub, err := fs.Sub(files, "fonts")
	if err != nil {
		panic(err)
	}
	return sub
}

var once sync.Once

// Register adds the faces once; call it before the first window builds.
func Register() {
	once.Do(func() {
		for file, family := range map[string]string{
			"Fraunces-Display.ttf":      Display,
			"IBMPlexSans-Regular.ttf":   Sans,
			"IBMPlexSans-Medium.ttf":    Sans,
			"IBMPlexSans-SemiBold.ttf":  Sans,
			"JetBrainsMono-Regular.ttf": Mono,
		} {
			data, err := files.ReadFile("fonts/" + file)
			if err == nil {
				_ = ui.RegisterFont(data, family)
			}
		}
	})
}
