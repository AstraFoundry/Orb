package editorial

import (
	"net/url"
	"strings"
	"testing"
	"unicode"
)

func TestCatalogPublicSources(t *testing.T) {
	all := Catalog()
	if len(all) < 12 || len(all) > 16 {
		t.Fatalf("unexpected catalog size %d", len(all))
	}
	ids, urls := map[string]bool{}, map[string]bool{}
	for _, src := range all {
		if src.ID == "" || ids[src.ID] || src.Name == "" || len(src.Topics) == 0 || len(src.Keywords) == 0 || (src.Lang != "en" && src.Lang != "zh-Hans") {
			t.Errorf("invalid catalog entry %+v", src)
		}
		ids[src.ID] = true
		p := Defaults()
		p.Sources = []string{src.URL}
		u, err := url.Parse(src.URL)
		key := strings.ToLower(src.URL)
		if err != nil || !p.Valid() || !strings.HasPrefix(src.URL, "https://") || strings.ContainsAny(src.URL, "?#") || strings.IndexFunc(src.URL, unicode.IsSpace) >= 0 || u.User != nil || u.Port() != "" || urls[key] {
			t.Errorf("invalid or duplicate source %q", src.URL)
		}
		urls[key] = true
	}
}

func TestCatalogIndependentCopies(t *testing.T) {
	a, b := Catalog(), Catalog()
	a[0].URL, a[0].Topics[0], a[0].Keywords[0] = "", "", ""
	if b[0].URL == "" || b[0].Topics[0] == "" || b[0].Keywords[0] == "" {
		t.Fatal("catalog entries share mutable data")
	}
}
