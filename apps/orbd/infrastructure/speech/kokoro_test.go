package speech

import (
	"testing"

	"orb.local/core/application"
)

func TestKokoroKeepsNegationAndQuantities(t *testing.T) {
	for input, want := range map[string]string{
		"I couldn’t complete that step.": "I couldn't complete that step.",
		"I can’t see it.":                "I can't see it.",
		"It costs $1,884.05.":            "It costs one thousand eight hundred eighty four point zero five dollars.",
		"$1.00 and $20":                  "one point zero zero dollar and twenty dollars",
		"12/11/2016, 08/09/03":           "twelve slash eleven slash two thousand sixteen, zero eight slash zero nine slash zero three",
		"“2001”":                         "two thousand one",
		"v4.01 build-9":                  "v4.01 build-9",
		"ID 0009":                        "ID zero zero zero nine",
		"房租 $1200":                       "房租 $1200",
	} {
		if got := kokoroText(input, application.English); got != want {
			t.Errorf("%q got %q want %q", input, got, want)
		}
	}
}
