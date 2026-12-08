// Package connector presents a connector (an MCP server) by its own icon,
// as MCP's icon protocol declares it: the icon drawn for the window's
// appearance and closest to the size shown, or a plug when the server has
// none Orb can show.
package connector

import (
	"bytes"
	"encoding/base64"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/theme"
)

// maxIconBytes bounds an icon's decoded data; orbd enforces the same.
const maxIconBytes = 256 << 10

// Pick chooses the icon to show at size DIPs on a dark or light window:
// one drawn for that background before one for either, never one drawn for
// the other; then a scalable one, else the smallest that is at least twice
// the size (for Retina), else the largest.
func Pick(list []domain.Icon, size float32, dark bool) (domain.Icon, bool) {
	want := "light"
	if dark {
		want = "dark"
	}
	best, found := domain.Icon{}, false
	better := func(a, b domain.Icon) bool {
		if (a.Theme == want) != (b.Theme == want) {
			return a.Theme == want
		}
		sa, sb := fit(a, size), fit(b, size)
		return sa > sb
	}
	for _, ic := range list {
		if ic.Theme != "" && ic.Theme != want || !Allowed(ic) {
			continue
		}
		if !found || better(ic, best) {
			best, found = ic, true
		}
	}
	return best, found
}

// fit scores how well an icon's sizes serve size DIPs at 2x: scalable or
// unsized best, then the smallest at least big enough, then the largest.
func fit(ic domain.Icon, size float32) float64 {
	if len(ic.Sizes) == 0 {
		return 3
	}
	need := float64(size * 2)
	score := 0.0
	for _, s := range ic.Sizes {
		if s == "any" {
			return 3
		}
		w, _, ok := strings.Cut(s, "x")
		px, err := strconv.ParseFloat(w, 64)
		if !ok || err != nil || px <= 0 {
			continue
		}
		v := px / need // below 1 too small; the closer above 1 the better
		if px >= need {
			v = 2 + need/px
		}
		score = max(score, v)
	}
	return score
}

// Allowed reports whether Orb shows an icon at all: a base64 data: URI of
// PNG, JPEG, WebP or SVG, as orbd hands them over. Anything else (a remote
// URL, another scheme or type) is refused here too.
func Allowed(ic domain.Icon) bool {
	head, _, ok := strings.Cut(ic.Src, ",")
	if !ok || !strings.HasPrefix(head, "data:") || !strings.HasSuffix(head, ";base64") {
		return false
	}
	switch strings.TrimSuffix(strings.TrimPrefix(head, "data:"), ";base64") {
	case "image/png", "image/jpeg", "image/jpg", "image/webp", "image/svg+xml":
		return true
	}
	return false
}

var (
	mu    sync.Mutex
	cache = map[string]ui.ImageSource{}
)

// Decode turns an allowed icon into an image, once per source; nil when it
// does not decode, is too large, or its bytes are not the type it claims.
func Decode(ic domain.Icon) ui.ImageSource {
	if !Allowed(ic) {
		return nil
	}
	mu.Lock()
	defer mu.Unlock()
	if img, ok := cache[ic.Src]; ok {
		return img
	}
	img := decode(ic.Src)
	cache[ic.Src] = img
	return img
}

func decode(src string) ui.ImageSource {
	head, payload, _ := strings.Cut(src, ",")
	if base64.StdEncoding.DecodedLen(len(payload)) > maxIconBytes {
		return nil
	}
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil || len(data) == 0 {
		return nil
	}
	if !sniff(strings.TrimSuffix(strings.TrimPrefix(head, "data:"), ";base64"), data) {
		return nil
	}
	img, err := ui.DecodeImage(data)
	if err != nil {
		return nil
	}
	return img
}

// sniff checks the bytes are the type the icon claims.
func sniff(mime string, data []byte) bool {
	switch mime {
	case "image/png":
		return bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n"))
	case "image/jpeg", "image/jpg":
		return bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF})
	case "image/webp":
		return len(data) > 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP"
	case "image/svg+xml":
		head := strings.ToLower(string(data[:min(len(data), 512)]))
		body := strings.ToLower(string(data))
		return strings.Contains(head, "<svg") && !strings.Contains(body, "<script") && !strings.Contains(body, "foreignobject")
	}
	return false
}

// Tile draws a connector's mark in a size×size tile: its own icon when it
// has one Orb can show, else a plug; faint when the connector is off.
func Tile(c *ui.Context, t theme.Tokens, k domain.Connector, size float32) ui.Element {
	inner := size * 0.56
	var img ui.ImageSource
	if ic, ok := Pick(k.Icons, inner, t.Dark); ok {
		img = Decode(ic)
	}
	tile := ui.Box(c).Size(size, size).Radius(size * 0.28).Center().Background(t.Subtle).AccessHidden(true)
	if !k.Enabled {
		tile.Opacity(0.5)
	}
	return tile.Children(func() {
		if img != nil {
			ui.Image(c, img).Size(inner, inner).Radius(inner * 0.2)
			return
		}
		ui.Icon(c, icons.Plug).Size(inner*0.85, inner*0.85).TextColor(t.Text)
	})
}
