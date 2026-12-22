package runtime

import (
	"os"
	"slices"
	"testing"

	"orb.local/core/ink"
	"orb.local/core/llm"
	"orb.local/orbd/infrastructure/keychain"
	models "orb.local/orbd/infrastructure/llm"
)

func liveLayerModel(t *testing.T) llm.Model {
	t.Helper()
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_VISUAL_MODEL_IT") != "1" || os.Getenv("ORB_STROKE_IT") != "1" {
		t.Skip("opt-in synthetic drawing test")
	}
	profile := llm.Profile{ID: "deepseek", Kind: llm.OpenAICompatible, BaseURL: "https://api.deepseek.com", Model: "deepseek-flash", KeyRef: "brain/deepseek"}
	reg, err := models.NewRegistry([]llm.Profile{profile}, &keychain.Store{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	model, err := reg.Model(profile.ID)
	if err != nil {
		t.Fatal(err)
	}
	return model
}

// Grade the host's actual paint frames. runLayeredInk also checks the
// original geometry throughout playback and the host's private layer keys.
func TestLiveLayeredLabel(t *testing.T) {
	h := runLayeredInk(t, liveLayerModel(t),
		"在桌面左侧画一个蓝色的空心矩形。",
		"保留这个矩形，在它的正中心写上红色文字「North」。",
		"只把刚才那行字改成绿色，内容、大小和位置都不要变。")
	var labels []ink.Stroke
	for _, scene := range h.paints {
		if scene.Preview == nil && len(scene.Marks) == 2 {
			labels = append(labels, scene.Marks[1])
		}
	}
	if len(labels) != 2 {
		t.Fatalf("expected two label commits, got %d", len(labels))
	}
	before, after := labels[0], labels[1]
	if before.Tool != "text" || before.Text != "North" || before.Color != "red" || len(before.Points) != 1 {
		t.Fatal("wrong initial label or style")
	}
	if after.Color != "green" || before.Tool != after.Tool || before.Text != after.Text || before.Width != after.Width || before.Square != after.Square || !slices.Equal(before.Points, after.Points) {
		t.Fatal("recolor changed label geometry or content, or missed the requested color")
	}
	base := h.paints[len(h.paints)-1].Marks[0]
	x0, y0, x1, y1 := 1000, 1000, 0, 0
	for _, p := range base.Points {
		x0, y0, x1, y1 = min(x0, p.X), min(y0, p.Y), max(x1, p.X), max(y1, p.Y)
	}
	x, y := (x0+x1)/2, (y0+y1)/2
	point := before.Points[0]
	if base.Color != "blue" || x >= 450 || x1-x0 < 50 || y1-y0 < 50 || max(x-point.X, point.X-x) > (x1-x0)/10 || max(y-point.Y, point.Y-y) > (y1-y0)/10 {
		t.Fatalf("base=%s (%d,%d)..(%d,%d), label origin=(%d,%d)", base.Color, x0, y0, x1, y1, point.X, point.Y)
	}
	t.Logf("center=(%d,%d), origin=(%d,%d), %s to %s", x, y, point.X, point.Y, before.Color, after.Color)
}
