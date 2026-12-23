package macos

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"math"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"orb.local/core/ink"
)

// Use a separate main thread for AppKit without starting NSApplication.
// Exercise the real scene parser, JSON bridge, preview and committed paths.
func offscreenCanvas(t *testing.T) func(ink.Scene) image.Image {
	t.Helper()
	render := filepath.Join(t.TempDir(), "render")
	build := exec.CommandContext(t.Context(), "xcrun", "clang", "-fobjc-arc", "-framework", "Cocoa", "-framework", "ApplicationServices",
		"-framework", "CoreText", "-framework", "QuartzCore", "-framework", "Carbon", "testdata/render_canvas.m", "-o", render)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build offscreen renderer: %v\n%s", err, out)
	}
	return func(scene ink.Scene) image.Image {
		t.Helper()
		data, err := json.Marshal(scene)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), render)
		cmd.Stdin = bytes.NewReader(data)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("render offscreen: %v", err)
		}
		img, err := png.Decode(bytes.NewReader(out))
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
}

func TestCanvasGlyphsOffscreen(t *testing.T) {
	paint := offscreenCanvas(t)
	// The square grid is centered in a 600x400 bitmap. Include a non-BMP
	// symbol, an asymmetric upright triangle and a normal line after a lift.
	symbols := []rune("♔♕♖♗♘♙♚♛♜♝♞♟★♥𝄞▲")
	var paths []string
	for i, symbol := range symbols {
		x, y := 250*(i%4)+20, 250*(i/4)+25
		color := []string{"white", "black", "red"}[i%3]
		paths = append(paths, fmt.Sprintf("%s@%X:%d,%d %d,%d", color, symbol, x, y, x+210, y+200))
	}
	paths = append(paths, "blue:0,0 1000,0")
	preview, _, err := (ink.Scene{}).Apply(ink.Update{ID: "test", Phase: "begin", Tool: "pen", Square: true, Width: 4, Path: strings.Join(paths, " | ")})
	if err != nil {
		t.Fatal(err)
	}
	ready, _, err := preview.Apply(ink.Update{ID: "test", Phase: "ready", Seq: 1})
	if err != nil {
		t.Fatal(err)
	}
	before, after := paint(preview), paint(ready)
	if before.Bounds() != image.Rect(0, 0, 600, 400) || after.Bounds() != before.Bounds() {
		t.Fatal("unexpected bitmap geometry")
	}
	for y := 0; y < 400; y++ {
		for x := 0; x < 600; x++ {
			if before.At(x, y) != after.At(x, y) {
				t.Fatalf("preview changed at %d,%d", x, y)
			}
		}
	}
	if _, _, b, a := after.At(300, 0).RGBA(); b < 30000 || a < 60000 {
		t.Fatal("lost normal stroke following a glyph")
	}
	// Display playback can stop on the first corner after a lift, or
	// round one axis of the advancing second corner back to the first.
	for _, count := range []int{1, 3, 4} {
		tip := *preview.Preview
		tip.Points = append([]ink.Point(nil), tip.Points[:count]...)
		if count == 4 {
			tip.Points[3].X = tip.Points[2].X
		}
		frame := paint(ink.Scene{Preview: &tip})
		for y := 4; y < 96; y++ {
			for x := 100; x < 300; x++ {
				if count > 1 && x < 200 {
					if frame.At(x, y) != before.At(x, y) {
						t.Fatal("partial symbol damaged the preceding symbol")
					}
				} else if _, _, _, a := frame.At(x, y).RGBA(); a != 0 {
					t.Fatal("partial symbol painted a dot or line")
				}
			}
		}
	}
	seen := map[string]rune{}
	for i, symbol := range symbols {
		center := image.Pt(150+100*(i%4), 50+100*(i/4))
		var bounds image.Rectangle
		var shape []byte
		var white, black, red, upper, lower int
		for y := -46; y <= 45; y++ {
			for x := -46; x <= 45; x++ {
				r, g, b, a := after.At(center.X+x, center.Y+y).RGBA()
				shape = append(shape, byte(a>>8))
				if a < 32768 {
					continue
				}
				bounds = bounds.Union(image.Rect(x, y, x+1, y+1))
				if r > 3*a/4 && g > 3*a/4 && b > 3*a/4 {
					white++
				}
				if r < a/4 && g < a/4 && b < a/4 {
					black++
				}
				if r > 2*g && r > 2*b {
					red++
				}
				if y < 0 {
					upper++
				} else {
					lower++
				}
			}
		}
		if !bounds.In(image.Rect(-42, -40, 42, 40)) || bounds.Dx() < 78 && bounds.Dy() < 76 ||
			math.Abs(float64(bounds.Min.X+bounds.Max.X)) > 2 || math.Abs(float64(bounds.Min.Y+bounds.Max.Y)) > 2 {
			t.Fatalf("%c is not centered and fitted: %v", symbol, bounds)
		}
		if i%3 == 0 && white < 100 || i%3 == 1 && black < 100 || i%3 == 2 && red < 100 {
			t.Fatalf("%c missing its requested ink color", symbol)
		}
		if i%3 != 2 && (white < 25 || black < 25) {
			t.Fatalf("%c missing contrasting edge", symbol)
		}
		if symbol == '▲' && lower <= upper {
			t.Fatal("upward triangle was flipped")
		}
		if other, ok := seen[string(shape)]; ok {
			t.Fatalf("%c and %c rendered identically", symbol, other)
		}
		seen[string(shape)] = symbol
	}
	t.Logf("%d distinct, centered symbols matched between preview and commit", len(seen))
}
