package computer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"image"
	"image/jpeg"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"orb.local/core/protocol"
)

// Keep only a digest of the shared picture. Never accept a model position.
type pictureProof struct {
	digest  [sha256.Size]byte
	capture func(context.Context, Window) ([]byte, error)
	// Only assigned on a local copy for an annotation.
	recheckInk    func(context.Context) bool
	tiles         tileMap
	compatibleInk func([]byte) bool
}

type cellWord struct {
	Text                     string
	Confidence               float64
	Left, Top, Width, Height int
}

func focusedGrid(it Item) bool {
	return it.Focused && protocol.GridRole(it.Role)
}

func cellToken(s string) bool {
	return validText(s) && utf8.RuneCountInString(s) <= 24 && !strings.ContainsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
}

// Use decoded samples. JPEG file metadata can change even in a still window.
func pictureDigest(data []byte) ([sha256.Size]byte, image.Point) {
	var zero [sha256.Size]byte
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 1280 || cfg.Height > 1280 || len(data) > 2<<20 {
		return zero, image.Point{}
	}
	src, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return zero, image.Point{}
	}
	h := sha256.New()
	h.Write([]byte{byte(cfg.Width >> 8), byte(cfg.Width), byte(cfg.Height >> 8), byte(cfg.Height)})
	switch m := src.(type) {
	case *image.YCbCr:
		h.Write([]byte{byte(m.SubsampleRatio)})
		h.Write(m.Y)
		h.Write(m.Cb)
		h.Write(m.Cr)
	case *image.Gray:
		h.Write(m.Pix)
	default:
		return zero, image.Point{}
	}
	return [sha256.Size]byte(h.Sum(nil)), src.Bounds().Size()
}

func (proof pictureProof) check(ctx context.Context, w Window) ([]byte, image.Point) {
	if proof.capture == nil || w.NoPreview || ctx.Err() != nil || proof.digest == ([sha256.Size]byte{}) {
		return nil, image.Point{}
	}
	ctx, cancel := context.WithTimeout(ctx, 1700*time.Millisecond)
	defer cancel()
	data, err := proof.capture(ctx, w)
	if err != nil || ctx.Err() != nil {
		return nil, image.Point{}
	}
	digest, size := pictureDigest(data)
	if digest != proof.digest {
		// A blinking insertion caret can change the entire digest.
		// Keep the exact digest requirement for cell clicks and OCR.
		if proof.compatibleInk != nil && proof.compatibleInk(data) {
			return data, size
		}
		if proof.recheckInk == nil || size == (image.Point{}) {
			return nil, image.Point{}
		}
		select {
		case <-ctx.Done():
			return nil, image.Point{}
		case <-time.After(250 * time.Millisecond):
		}
		if !proof.recheckInk(ctx) {
			return nil, image.Point{}
		}
		proof.recheckInk = nil
		return proof.check(ctx, w)
	}
	return data, size
}

func (proof pictureProof) words(ctx context.Context, w Window) (image.Point, []cellWord) {
	data, size := proof.check(ctx, w)
	if len(data) == 0 {
		return image.Point{}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if proof.recheckInk != nil {
		data, size = prepareCaption(data, size)
		if len(data) == 0 || ctx.Err() != nil {
			return image.Point{}, nil
		}
	}
	words := readCellWords(ctx, data, size)
	if ctx.Err() != nil || len(words) > 512 {
		return image.Point{}, nil
	}
	return size, words
}

func (proof pictureProof) locate(ctx context.Context, w Window, grid Item, token string) (Item, bool) {
	size, words := proof.words(ctx, w)
	return matchCell(w, grid, size, words, token)
}

// Reject duplicate hits even when one has low confidence. The word must
// fit entirely inside one focused grid and cover no exposed child control.
func matchCell(w Window, grid Item, size image.Point, words []cellWord, token string) (Item, bool) {
	if w.W <= 0 || w.H <= 0 || size.X <= 0 || size.Y <= 0 || !focusedGrid(grid) || grid.ReadOnly || grid.Truncated || grid.VisualOnly || !cellToken(token) || len(words) > 512 {
		return Item{}, false
	}
	bounds := func(i Item) image.Rectangle { return image.Rect(i.X, i.Y, i.X+i.W, i.Y+i.H) }
	area := bounds(grid)
	if grid.W <= 0 || grid.H <= 0 || !area.In(image.Rect(w.X, w.Y, w.X+w.W, w.Y+w.H)) {
		return Item{}, false
	}
	var found Item
	for _, word := range words {
		if word.Text != token {
			continue
		}
		r := word.bounds(w, size)
		if r.Empty() {
			return Item{}, false
		}
		if !r.Overlaps(area) {
			continue
		}
		if found.ID != 0 || !r.In(area) || !(word.Confidence >= 0.85 && word.Confidence <= 1) || r.Dx() < 2 || r.Dy() < 4 {
			return Item{}, false
		}
		for _, it := range w.Items {
			if it.Focused && it != grid || bounds(it).Overlaps(r) && !area.In(bounds(it)) {
				return Item{}, false
			}
		}
		found = Item{ID: grid.ID, Role: "cell", Label: token, X: r.Min.X, Y: r.Min.Y, W: r.Dx(), H: r.Dy()}
	}
	return found, found.ID != 0 && slices.Contains(w.Items, grid)
}

func (word cellWord) bounds(w Window, size image.Point) image.Rectangle {
	if size.X < 1 || size.Y < 1 || w.W < 1 || w.H < 1 {
		return image.Rectangle{}
	}
	if word.Left < 0 || word.Top < 0 || word.Width <= 0 || word.Height <= 0 || word.Width > size.X || word.Height > size.Y || word.Left > size.X-word.Width || word.Top > size.Y-word.Height {
		return image.Rectangle{}
	}
	x, y := w.X+word.Left*w.W/size.X, w.Y+word.Top*w.H/size.Y
	return image.Rect(x, y, w.X+((word.Left+word.Width)*w.W+size.X-1)/size.X, w.Y+((word.Top+word.Height)*w.H+size.Y-1)/size.Y)
}
