// Package assets embeds Orb's bitmaps. night.jpg is a portrait crop of
// "Star trails over silhouetted trees" by Travis Fish (Unsplash License),
// AstraFoundry's brand backdrop from the Sunbeam manifest; app.png is the
// app icon (resources/icon.png) at 128 px.
package assets

import (
	_ "embed"
	"sync"

	"github.com/egoist/mygo/ui"
)

//go:embed night.jpg
var nightJPG []byte

var (
	nightOnce sync.Once
	night     *ui.Bitmap
)

// Night is the star-trail photograph behind onboarding.
func Night() *ui.Bitmap {
	nightOnce.Do(func() {
		b, err := ui.DecodeBitmap(nightJPG)
		if err == nil {
			night = b
		}
	})
	return night
}

//go:embed app.png
var appPNG []byte

var (
	appOnce sync.Once
	app     *ui.Bitmap
)

// App is Orb's app icon, as Finder and the Dock show it.
func App() *ui.Bitmap {
	appOnce.Do(func() {
		b, err := ui.DecodeBitmap(appPNG)
		if err == nil {
			app = b
		}
	})
	return app
}
