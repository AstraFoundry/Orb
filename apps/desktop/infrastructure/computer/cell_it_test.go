package computer

import (
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Read-only replay of a real application image and AT-SPI client bounds.
// No model, screen capture, driver, event file or synthetic controls.
func TestRecognizeGridFromSavedWindow(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || runtime.GOOS == "linux" && (os.Getenv("ORB_TEST_DISPLAY") == "" || os.Getenv("ORB_TEST_DISPLAY") != os.Getenv("DISPLAY")) {
		t.Skip("set ORB_IT=1 and select the isolated desktop on Linux")
	}
	read := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "docs", "quality", "duplex", "calendar", name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	var w Window
	if err := json.Unmarshal(read("before.json"), &w); err != nil {
		t.Fatal(err)
	}
	raw := read("base.jpg")
	_, size := pictureDigest(raw)
	words := readCellWords(t.Context(), raw, size)
	var grid Item
	for _, it := range w.Items {
		if focusedGrid(it) {
			grid = it
		}
	}
	// Independently read from before.png at client resolution. These
	// rectangles are assertions only and never reach the input driver.
	for token, box := range map[string]image.Rectangle{
		"17": image.Rect(122, 92, 143, 109),
		"22": image.Rect(66, 111, 87, 128),
		"23": image.Rect(94, 111, 115, 128),
	} {
		hit, ok := matchCell(w, grid, size, words, token)
		point := image.Pt(hit.X+hit.W/2-w.X, hit.Y+hit.H/2-w.Y)
		if !ok || !point.In(box) {
			t.Errorf("word %s at %v, expected inside %v", token, point, box)
		}
	}
	if _, ok := matchCell(w, grid, size, words, "OK"); ok {
		t.Fatal("accepted a label outside the grid")
	}
}
