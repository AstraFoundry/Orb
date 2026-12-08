package mcpicon

import (
	"context"
	"errors"
	"testing"

	"orb.local/core/domain"
)

func TestLoaderReusesLiveSession(t *testing.T) {
	reg := NewRegistry()
	png := dataOf("image/png", pngBytes(t, 3, 3))
	reg.Attach("mcp:live", []Declared{{
		Src: png, MimeType: "image/png", Sizes: []string{"24x24"}, Theme: "dark",
	}})
	loader := &Loader{
		Dir:      t.TempDir(),
		Registry: reg,
		Dial: func(context.Context, Endpoint) ([]Declared, error) {
			t.Fatal("spawned a server that is already connected")
			return nil, nil
		},
	}
	got := loader.Load(context.Background(), Endpoint{ID: "mcp:live", Transport: "stdio", Command: "should-not-run"})
	if len(got) != 1 || got[0].Theme != "dark" || len(got[0].Sizes) != 1 || got[0].Sizes[0] != "24x24" {
		t.Fatalf("icons = %+v", got)
	}
	if !domainIconOK(got[0]) {
		t.Fatalf("src = %s", got[0].Src)
	}
	reg.Detach("mcp:live")
	var dialed int
	loader.Dial = func(context.Context, Endpoint) ([]Declared, error) {
		dialed++
		return []Declared{{Src: png, MimeType: "image/png", Theme: "light"}}, nil
	}
	again := loader.Load(context.Background(), Endpoint{ID: "mcp:live", Transport: "stdio", Command: "demo"})
	if dialed != 1 || len(again) != 1 || again[0].Theme != "light" {
		t.Fatalf("dialed %d icons %+v", dialed, again)
	}
}

func TestLoaderSkipsDialWhenConfigUnchanged(t *testing.T) {
	var dialed int
	png := dataOf("image/png", pngBytes(t, 2, 2))
	loader := &Loader{
		Dir: t.TempDir(),
		Dial: func(context.Context, Endpoint) ([]Declared, error) {
			dialed++
			return []Declared{{Src: png, MimeType: "image/png", Sizes: []string{"any"}, Theme: "light"}}, nil
		},
	}
	ep := Endpoint{ID: "mcp:demo", Transport: "stdio", Command: "demo", URL: "https://one.example/mcp"}
	first := loader.Load(context.Background(), ep)
	second := loader.Load(context.Background(), ep)
	if dialed != 1 || len(first) != 1 || second[0].Src != first[0].Src || second[0].Theme != "light" {
		t.Fatalf("dialed %d first %+v second %+v", dialed, first, second)
	}
	ep.URL = "https://two.example/mcp"
	third := loader.Load(context.Background(), ep)
	if dialed != 2 || len(third) != 1 {
		t.Fatalf("dialed %d third %+v", dialed, third)
	}
}

func TestLoaderKeepsLastIcons(t *testing.T) {
	dir := t.TempDir()
	png := dataOf("image/png", pngBytes(t, 2, 2))
	ok := &Loader{
		Dir: dir,
		Dial: func(context.Context, Endpoint) ([]Declared, error) {
			return []Declared{{Src: png, MimeType: "image/png", Sizes: []string{"32x32"}, Theme: "dark"}}, nil
		},
	}
	ep := Endpoint{ID: "mcp:down", Transport: "http", URL: "https://mcp.example/mcp"}
	first := ok.Load(context.Background(), ep)
	if len(first) != 1 || first[0].Theme != "dark" {
		t.Fatalf("first = %+v", first)
	}
	failed := &Loader{
		Dir: dir,
		Dial: func(context.Context, Endpoint) ([]Declared, error) {
			return nil, errors.New("mcp initialize: server did not start")
		},
	}
	ep.URL = "https://mcp.example/v2"
	got := failed.Load(context.Background(), ep)
	if len(got) != 1 || got[0].Src != first[0].Src || got[0].Theme != "dark" || got[0].Sizes[0] != "32x32" {
		t.Fatalf("last known = %+v", got)
	}
}

func domainIconOK(icon domain.Icon) bool {
	return len(icon.Src) > len("data:image/png;base64,") && icon.MimeType == "image/png"
}
