package copy

import (
	"testing"

	"orb.local/core/orbstyle"
)

func TestAppearanceCopy(t *testing.T) {
	check := func(kind string, values []string) {
		for _, v := range values {
			k := Vocab(kind, v)
			if _, ok := en[k]; !ok {
				t.Errorf("no English for %s", k)
			}
			if _, ok := zh[k]; !ok {
				t.Errorf("no Chinese for %s", k)
			}
		}
	}
	check("material", orbstyle.Names(orbstyle.Materials))
	check("eyes", orbstyle.Names(orbstyle.EyeStyles))
	check("mood", orbstyle.Names(orbstyle.Expressions))
}
