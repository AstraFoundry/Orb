package computer

import (
	"bytes"
	"crypto/sha256"
	"image"
	"image/jpeg"

	"orb.local/core/ink"
)

// Retain hashes alone. Passive annotations can tolerate a localized change
// away from the mark (for example a blinking insertion caret).
const tileSize = 16

type tileMap struct {
	size   image.Point
	hashes [][32]byte
}

func tiles(data []byte) tileMap {
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 1280 || cfg.Height > 1280 {
		return tileMap{}
	}
	return decodedTiles(data)
}

// The caller checks its own capture size limit before decoding. Hash decoded
// samples so metadata changes cannot invalidate an otherwise stable picture.
func decodedTiles(data []byte) tileMap {
	src, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return tileMap{}
	}
	size := src.Bounds().Size()
	cols, rows := (size.X+tileSize-1)/tileSize, (size.Y+tileSize-1)/tileSize
	result := tileMap{size: size, hashes: make([][32]byte, rows*cols)}
	h := sha256.New()
	for y := 0; y < size.Y; y += tileSize {
		for x := 0; x < size.X; x += tileSize {
			r := image.Rect(x, y, x+tileSize, y+tileSize).Intersect(src.Bounds())
			h.Reset()
			switch im := src.(type) {
			case *image.YCbCr:
				for row := y; row < r.Max.Y; row++ {
					start := im.YOffset(x, row)
					h.Write(im.Y[start : start+r.Dx()])
					a, b := im.COffset(x, row), im.COffset(r.Max.X-1, row)+1
					h.Write(im.Cb[a:b])
					h.Write(im.Cr[a:b])
				}
			case *image.Gray:
				for row := y; row < r.Max.Y; row++ {
					a := im.PixOffset(x, row)
					h.Write(im.Pix[a : a+r.Dx()])
				}
			default:
				return tileMap{}
			}
			slot := &result.hashes[(y/tileSize)*cols+x/tileSize]
			*slot = [32]byte(h.Sum(slot[:0]))
		}
	}
	return result
}

// Fail closed on large changes, resizes, or even one changed tile
// touching an expanded stroke rectangle. Text uses its full wrapping area.
func (a tileMap) compatible(b tileMap, w Window, scene ink.Scene) bool {
	if a.size != b.size || len(a.hashes) == 0 || len(a.hashes) != len(b.hashes) || w.W < 1 || w.H < 1 {
		return false
	}
	cols := (a.size.X + tileSize - 1) / tileSize
	// Measure the actual changed area. A thin animation at an edge and
	// a blinking caret can be far apart while leaving the target intact.
	var changed []image.Rectangle
	for i, sum := range a.hashes {
		if sum == b.hashes[i] {
			continue
		}
		x, y := (i%cols)*tileSize, (i/cols)*tileSize
		changed = append(changed, image.Rect(x, y, x+tileSize, y+tileSize))
		if len(changed)*tileSize*tileSize*100 > a.size.X*a.size.Y {
			return false
		}
	}
	if len(changed) == 0 {
		return false
	}
	overlaps := func(m ink.Stroke) bool {
		var r image.Rectangle
		for _, p := range m.Points {
			x, y := p.X*a.size.X/1000, p.Y*a.size.Y/1000
			if m.Square {
				// Match the centered projection used by OrbCanvasView.
				side := min(w.W, w.H)
				x = ((w.W-side)*500 + p.X*side) * a.size.X / (1000 * w.W)
				y = ((w.H-side)*500 + p.Y*side) * a.size.Y / (1000 * w.H)
			}
			r = r.Union(image.Rect(x, y, x+1, y+1))
		}
		if m.Tool == "text" {
			// A label can shift left only when it would clip the right edge.
			r.Min.X = min(r.Min.X, max(0, w.W-320)*a.size.X/w.W)
			r.Max.X += 320 * a.size.X / w.W
			r.Min.Y = 0
			r.Max.Y = a.size.Y
		}
		pad := tileSize + m.Width*max(a.size.X, a.size.Y)/min(w.W, w.H)
		r = r.Inset(-pad)
		for _, tile := range changed {
			if r.Overlaps(tile) {
				return true
			}
		}
		return false
	}
	for _, m := range scene.Marks {
		if overlaps(m) {
			return false
		}
	}
	return scene.Preview == nil || !overlaps(*scene.Preview)
}
