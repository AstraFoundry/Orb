package shell

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

func TestFrontendServesShellAndFonts(t *testing.T) {
	fsys := Frontend()
	index, err := fs.ReadFile(fsys, "index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, src := range regexp.MustCompile(`(?:src|href)="([^"]+)"`).FindAllStringSubmatch(string(index), -1) {
		if _, err := fs.Stat(fsys, src[1]); err != nil {
			t.Errorf("index.html links %s: %v", src[1], err)
		}
	}
	css, err := fs.ReadFile(fsys, "style.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, font := range regexp.MustCompile(`url\("(fonts/[^"]+)"\)`).FindAllStringSubmatch(string(css), -1) {
		if _, err := fs.Stat(fsys, font[1]); err != nil {
			t.Errorf("style.css loads %s: %v", font[1], err)
		}
	}
}

// TestI18NKeysMatch keeps the shell's two languages in step.
func TestI18NKeysMatch(t *testing.T) {
	data, err := fs.ReadFile(Assets, "i18n.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)
	zh := strings.Index(src, `"zh-Hans": {`)
	if zh < 0 {
		t.Fatal("no zh-Hans dictionary")
	}
	key := regexp.MustCompile(`(?m)(?:^\s*|[{,]\s*)"?([a-zA-Z][\w.-]*)"?:\s`)
	keys := func(s string) map[string]bool {
		out := map[string]bool{}
		for _, m := range key.FindAllStringSubmatch(s, -1) {
			out[m[1]] = true
		}
		return out
	}
	en, cn := keys(src[:zh]), keys(src[zh+len(`"zh-Hans": {`):])
	delete(en, "en")
	for k := range en {
		if !cn[k] {
			t.Errorf("zh-Hans lacks %q", k)
		}
	}
	for k := range cn {
		if !en[k] {
			t.Errorf("en lacks %q", k)
		}
	}
}
