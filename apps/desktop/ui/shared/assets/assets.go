// Package assets embeds Orb's bitmaps. night.jpg is a portrait crop of
// "Star trails over silhouetted trees" by Travis Fish (Unsplash License),
// AstraFoundry's brand backdrop from the Sunbeam manifest.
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
