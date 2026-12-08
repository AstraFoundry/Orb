package connector

import (
	"encoding/base64"
	"testing"

	"orb.local/core/domain"
)

const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><rect width="24" height="24" rx="6" fill="#4f46e5"/></svg>`

func data(mime, body string) string {
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString([]byte(body))
}

func TestPickFollowsThemeAndSize(t *testing.T) {
	light := domain.Icon{Src: data("image/png", "x"), Sizes: []string{"96x96"}, Theme: "light"}
	dark := domain.Icon{Src: data("image/png", "x"), Sizes: []string{"96x96"}, Theme: "dark"}
	small := domain.Icon{Src: data("image/png", "x"), Sizes: []string{"16x16"}}
	big := domain.Icon{Src: data("image/png", "y"), Sizes: []string{"48x48"}}
	if got, _ := Pick([]domain.Icon{light, dark}, 20, true); got.Theme != "dark" {
		t.Errorf("dark window picked %+v", got)
	}
	if _, ok := Pick([]domain.Icon{dark}, 20, false); ok {
		t.Error("a light window took an icon drawn for dark")
	}
	if got, _ := Pick([]domain.Icon{small, big}, 20, false); got.Sizes[0] != "48x48" {
		t.Errorf("picked %v for 20 DIPs", got.Sizes)
	}
	remote := domain.Icon{Src: "https://example.com/icon.png"}
	if _, ok := Pick([]domain.Icon{remote}, 20, false); ok {
		t.Error("a remote icon was accepted")
	}
}

func TestDecodeChecksBytes(t *testing.T) {
	if Decode(domain.Icon{Src: data("image/svg+xml", svg)}) == nil {
		t.Error("a plain SVG did not decode")
	}
	if Decode(domain.Icon{Src: data("image/png", svg)}) != nil {
		t.Error("an SVG claiming to be PNG decoded")
	}
	bad := `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24"><script>alert(1)</script></svg>`
	if Decode(domain.Icon{Src: data("image/svg+xml", bad)}) != nil {
		t.Error("an SVG with a script decoded")
	}
	if Decode(domain.Icon{Src: "javascript:alert(1)"}) != nil {
		t.Error("a javascript: source decoded")
	}
}
