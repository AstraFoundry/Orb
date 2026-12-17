package cascade

import (
	"strings"
	"testing"
)

func TestBandsCoverSilhouette(t *testing.T) {
	for _, tc := range []struct{ direction, want string }{
		{"", "red!:100,200 300,200 300,800 100,800 100,200 | blue!:300,200 500,200 500,800 300,800 300,200"},
		{`,"horizontal":true`, "red!:100,500 100,200 500,200 500,500 100,500 | blue!:100,500 500,500 500,800 100,800 100,500"},
	} {
		raw := `{"fill":true,"color":"red","path":"M100 200 L500 200 L500 800 L100 800 Z","bands":["red","blue"]` + tc.direction + `}`
		got, ok := contourPath([]byte(raw))
		if !ok || got != tc.want {
			t.Errorf("coverage mismatch %s", got)
		}
	}
	// The recorded balloon collapsed all but one color into its top cap.
	// Every central band must now cross the waist of the balloon.
	raw := `{"fill":true,"color":"red","path":"M 500 120 C 610 120 700 210 700 320 C 700 400 640 450 590 490 L 410 490 C 360 450 300 400 300 320 C 300 210 390 120 500 120 Z","bands":["red","orange","yellow","green","blue","purple"]}`
	got, ok := contourPath([]byte(raw))
	if !ok || strings.Count(got, "!:") != 6 || !strings.Contains(got, "500,490") {
		t.Fatal("incomplete bands", got)
	}
	for _, bad := range []string{strings.Replace(raw, "orange", "invalid", 1), strings.Replace(raw, "true", "false", 1), strings.Replace(raw, " Z", " Z M 120 150 L 250 230 L 130 420 Z", 1)} {
		if _, ok := contourPath([]byte(bad)); ok {
			t.Fatal("bad pattern accepted")
		}
	}
}
