package computer

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"slices"

	scale "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

// Set-of-Mark (Yang et al., 2023) associates regions with short labels.
// Use the accessibility rectangles and an appendix outside the picture.
// Keep the source window unobscured. Letters never double as action IDs.
const iconLetters = "ABCDEFGHIJKLMNOP"

func iconKeys(items []Item) []Item {
	count := 0
	for i, it := range items {
		if !it.VisualOnly {
			continue
		}
		if count == 0 {
			items = slices.Clone(items)
		}
		items[i].Icon = iconLetters[count : count+1]
		count++
		if count == len(iconLetters) {
			break
		}
	}
	return items
}

// The appendix is ephemeral and uses only pixels already present in the
// same approved preview. Never decode a full-resolution raw screen.
func iconPreview(data []byte, w Window) ([]byte, uint64) {
	var visible uint64
	if w.NoPreview || w.W <= 0 || w.H <= 0 || !slices.ContainsFunc(w.Items, func(it Item) bool { return it.Icon != "" }) {
		return data, 0
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width > 1280 || cfg.Height > 1280 || cfg.Width <= 0 || cfg.Height <= 0 {
		return data, 0
	}
	src, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return data, 0
	}
	const cell = 76
	const height = 96
	cols, menus := 0, 0
	for _, it := range w.Items {
		if it.Icon != "" {
			cols++
			if it.Role == "AXPopUpButton" {
				menus++
			}
		}
	}
	// A collapsed choice can contain several words. Allocate remaining
	// width to these crops while retaining every original icon slot.
	extra := min(144, max(0, 1280-cols*cell)/max(1, menus))
	width := cfg.Width
	h := min(cfg.Height, 1280-height)
	if h != cfg.Height {
		width = max(1, h*cfg.Width/cfg.Height)
	}
	out := image.NewRGBA(image.Rect(0, 0, max(width, cols*cell+extra*menus), h+height))
	draw.Draw(out, out.Bounds(), image.NewUniform(color.RGBA{25, 25, 25, 255}), image.Point{}, draw.Src)
	scale.ApproxBiLinear.Scale(out, image.Rect(0, 0, width, h), src, src.Bounds(), draw.Src, nil)
	x, shown := 0, 0
	for _, it := range w.Items {
		if it.Icon == "" {
			continue
		}
		r := image.Rect((it.X-w.X)*cfg.Width/w.W, (it.Y-w.Y)*cfg.Height/w.H, (it.X+it.W-w.X)*cfg.Width/w.W, (it.Y+it.H-w.Y)*cfg.Height/w.H)
		if r.Empty() || !r.In(src.Bounds()) || it.W < 1 || it.H < 1 || it.ID < 1 || it.ID > 64 || !hasInk(src, r) {
			continue
		}
		span := cell
		if it.Role == "AXPopUpButton" {
			span += extra
		}
		shade := uint8(36 + 26*(shown%2))
		draw.Draw(out, image.Rect(x, h, x+span, h+height), image.NewUniform(color.Gray{Y: shade}), image.Point{}, draw.Src)
		visible |= 1 << uint(it.ID-1)
		dx, dy := span-20, 56
		if r.Dx()*dy > r.Dy()*dx {
			dy = max(1, r.Dy()*dx/r.Dx())
		} else {
			dx = max(1, r.Dx()*dy/r.Dy())
		}
		left, top := x+(span-dx)/2, h+4+(56-dy)/2
		scale.ApproxBiLinear.Scale(out, image.Rect(left, top, left+dx, top+dy), src, r, draw.Src, nil)
		letter := image.NewRGBA(image.Rect(0, 0, 8, 14))
		pen := font.Drawer{Dst: letter, Src: image.White, Face: basicfont.Face7x13, Dot: fixed.P(0, 11)}
		pen.DrawString(it.Icon)
		scale.NearestNeighbor.Scale(out, image.Rect(x+span/2-10, h+60, x+span/2+10, h+95), letter, letter.Bounds(), draw.Over, nil)
		x += span
		shown++
	}
	var buf bytes.Buffer
	if x == 0 || jpeg.Encode(&buf, out, &jpeg.Options{Quality: 91}) != nil || buf.Len() > 2<<20 {
		return data, 0
	}
	return buf.Bytes(), visible
}

// Some toolkits report enabled buttons beneath a popover. A blank crop
// cannot identify an icon. Contrast alone never proves what it does.
func hasInk(src image.Image, r image.Rectangle) bool {
	lo, hi := 255, 0
	r = r.Inset(min(r.Dx(), r.Dy()) / 6)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			v := int(color.GrayModel.Convert(src.At(x, y)).(color.Gray).Y)
			lo, hi = min(lo, v), max(hi, v)
			if hi-lo >= 32 {
				return true
			}
		}
	}
	return false
}
