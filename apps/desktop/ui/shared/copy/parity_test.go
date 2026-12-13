package copy

import "testing"

// TestEveryKeyInBothLanguages: every string the window shows has English
// and Simplified Chinese, so no screen falls back to a bare key.
func TestEveryKeyInBothLanguages(t *testing.T) {
	for k, v := range en {
		if v == "" {
			t.Errorf("empty English for %s", k)
		}
		if zh[k] == "" {
			t.Errorf("no Chinese for %s", k)
		}
	}
	for k := range zh {
		if en[k] == "" {
			t.Errorf("no English for %s", k)
		}
	}
}
