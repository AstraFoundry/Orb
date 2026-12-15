package surface

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"math"
	"strings"

	"orb.local/core/editorial"
)

// A relationship is selected from the article's evidence. These are
// topological drawings, never quantitative charts or synthetic photographs.
type Artwork struct {
	Relation string
	Alt      string
	Original []byte
	Kind     string
	Credit   string
	Rights   string
	Reviewed bool
}

func illustration(relation, seed string) image.Image {
	if data, err := editorial.Motif(relation); err == nil {
		im, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return nil
		}
		return im
	}
	paper, ink, accent := color.RGBA{241, 235, 214, 255}, color.RGBA{27, 44, 50, 255}, color.RGBA{215, 79, 41, 255}
	hash := sha256.Sum256([]byte(seed))
	switch hash[0] % 4 {
	case 0:
		paper, accent = color.RGBA{218, 235, 232, 255}, color.RGBA{17, 124, 125, 255}
	case 1:
		paper, ink, accent = color.RGBA{24, 36, 65, 255}, color.RGBA{183, 207, 242, 255}, color.RGBA{252, 177, 67, 255}
	case 2:
		paper, accent = color.RGBA{238, 227, 234, 255}, color.RGBA{132, 62, 120, 255}
	}
	im := image.NewRGBA(image.Rect(0, 0, 960, 540))
	draw.Draw(im, im.Bounds(), image.NewUniform(paper), image.Point{}, draw.Src)
	dot := func(x, y, r int, c color.RGBA) {
		for i := -r; i <= r; i++ {
			w := int(math.Sqrt(float64(r*r - i*i)))
			for j := -w; j <= w; j++ {
				im.SetRGBA(x+j, y+i, c)
			}
		}
	}
	for y := 14; y < 540; y += 28 {
		for x := 14; x < 960; x += 28 {
			dot(x, y, 1, ink)
		}
	}
	line := func(x, y, u, v, r int, c color.RGBA) {
		n := max(1, int(math.Hypot(float64(x-u), float64(y-v))))
		for i := 0; i <= n; i++ {
			dot(x+(u-x)*i/n, y+(v-y)*i/n, r, c)
		}
	}
	node := func(x, y, r int, c color.RGBA) {
		dot(x+9, y+10, r, ink)
		dot(x, y, r, c)
		dot(x, y, r*2/3, paper)
		dot(x, y, r/3, c)
	}
	count := 3 + int(hash[1]%3)
	switch relation {
	case "converge", "diverge":
		flip := func(x int) int {
			if relation == "diverge" {
				return 960 - x
			}
			return x
		}
		for j := 0; j < count; j++ {
			y := 80 + 380*j/(count-1)
			for x := 160; x < 800; x++ {
				v := float64(x-160) / 640
				cy := 270 + int(float64(y-270)*(.5+.5*math.Cos(v*math.Pi)))
				dot(flip(x), cy, 5, ink)
			}
			node(flip(160), y, 34, ink)
		}
		node(flip(800), 270, 102, accent)
	case "cycle":
		for i := 0; i < 360; i++ {
			a := float64(i) * math.Pi / 180
			dot(480+int(294*math.Cos(a)), 270+int(166*math.Sin(a)), 5, ink)
		}
		for i := 0; i < count; i++ {
			a := float64(i) * 2 * math.Pi / float64(count)
			c := ink
			if i == 0 {
				c = accent
			}
			node(480+int(294*math.Cos(a)), 270+int(166*math.Sin(a)), 61, c)
		}
	case "bridge":
		for j := 0; j < count; j++ {
			y := 118 + j*304/(count-1)
			line(125, y, 310, 270, 4, ink)
			line(835, y, 650, 270, 4, ink)
			node(125, y, 29, ink)
			node(835, y, 29, ink)
		}
		for i := -2; i <= 2; i++ {
			line(310, 270+i*18, 650, 270+i*18, 5, accent)
		}
		node(310, 270, 73, ink)
		node(650, 270, 73, ink)
		node(480, 270, 52, accent)
	case "contrast":
		for i := 0; i < 13; i++ {
			dot(355, 270, 211-i*16, []color.RGBA{ink, paper}[i%2])
		}
		for y := 58; y <= 482; y++ {
			for x := 394; x <= 816; x++ {
				if (x-605)*(x-605)+(y-270)*(y-270) <= 211*211 {
					c := accent
					if (x+y)%26 < 9 {
						c = paper
					}
					im.SetRGBA(x, y, c)
				}
			}
		}
	default:
		return nil
	}
	return im
}

func rendition(im image.Image, width int) ([]byte, error) {
	b := im.Bounds()
	w := min(b.Dx(), width)
	h := max(1, b.Dy()*w/b.Dx())
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.Set(x, y, im.At(b.Min.X+x*b.Dx()/w, b.Min.Y+y*b.Dy()/h))
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 88}); err != nil {
		return nil, fmt.Errorf("encode preview: %w", err)
	}
	_, err := jpeg.Decode(bytes.NewReader(out.Bytes()))
	return out.Bytes(), err
}
func preparePreview(a Artwork, seed string) (editorial.Preview, []byte, error) {
	p := editorial.Preview{Fit: "contain", Alt: strings.TrimSpace(a.Alt), Credit: "Orb", Kind: "illustration", Rights: "Orb", Relation: a.Relation}
	invalid := func() (editorial.Preview, []byte, error) { return editorial.Preview{}, nil, editorial.ErrInvalid }
	if len([]rune(p.Alt)) < 6 || len(p.Alt) > 900 {
		return invalid()
	}
	var im image.Image
	if len(a.Original) > 0 {
		if len(a.Original) > maxAssetBytes || !a.Reviewed || a.Credit == "" || a.Rights == "" {
			return invalid()
		}
		switch a.Kind {
		case "photo":
			p.Fit = "cover"
		case "chart", "screenshot", "poster":
		default:
			return invalid()
		}
		c, _, err := image.DecodeConfig(bytes.NewReader(a.Original))
		if err != nil || c.Width < 320 || c.Height < 180 || c.Width > 8192 || c.Height > 8192 || c.Width*c.Height > 16000000 {
			return invalid()
		}
		im, _, err = image.Decode(bytes.NewReader(a.Original))
		if err != nil {
			return invalid()
		}
		p.Credit, p.Kind, p.Rights, p.Relation = a.Credit, a.Kind, a.Rights, ""
	} else {
		im = illustration(a.Relation, seed)
	}
	if im == nil {
		return invalid()
	}
	large, err := rendition(im, 1440)
	if err != nil {
		return invalid()
	}
	small, err := rendition(im, 384)
	if err != nil || len(small) > 180000 {
		return invalid()
	}
	p.Width = min(im.Bounds().Dx(), 1440)
	p.Height = im.Bounds().Dy() * p.Width / im.Bounds().Dx()
	p.Digest = fmt.Sprintf("%x", sha256.Sum256(large))
	p.Asset = "assets/" + p.Digest + ".jpg"
	p.Small = "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(small)
	p.SmallDigest = fmt.Sprintf("%x", sha256.Sum256(small))
	return p, large, nil
}
func decodable(data []byte, digest string) bool {
	if len(data) > maxAssetBytes || fmt.Sprintf("%x", sha256.Sum256(data)) != digest {
		return false
	}
	_, err := jpeg.Decode(bytes.NewReader(data))
	return err == nil
}
