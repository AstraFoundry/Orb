package speech

import (
	"regexp"
	"strconv"
	"strings"

	"orb.local/core/application"
)

// The multi-language Kokoro pack has Chinese number rules and a fixed
// English lexicon. A skipped negation or amount can reverse the meaning
// of a receipt. Normalize only the copy given to this synthesizer.
var kokoroQuotes = strings.NewReplacer("’", "'", "‘", "'", "“", "", "”", "", "\"", "", "—", ", ")
var numericToken = regexp.MustCompile(`^\$?([0-9]{1,3}(,[0-9]{3})+|[0-9]+)(\.[0-9]+)?$|^[0-9]{1,4}/[0-9]{1,2}/[0-9]{1,4}$`)

func kokoroText(text string, lang application.Language) string {
	if DetectLanguage(text, lang) != application.English {
		return text
	}
	text = kokoroQuotes.Replace(text)
	var out strings.Builder
	for _, word := range strings.Fields(text) {
		if out.Len() > 0 {
			out.WriteByte(' ')
		}
		core := strings.TrimRight(word, ",.?!;:")
		if !numericToken.MatchString(core) {
			out.WriteString(word)
			continue
		}
		value := strings.TrimPrefix(core, "$")
		if strings.Contains(value, "/") {
			// Preserve order without assigning a locale to ambiguous dates.
			parts := strings.Split(value, "/")
			for i, part := range parts {
				parts[i] = englishInteger(part)
			}
			out.WriteString(strings.Join(parts, " slash "))
		} else {
			whole, fraction, _ := strings.Cut(strings.ReplaceAll(value, ",", ""), ".")
			out.WriteString(englishInteger(whole))
			if fraction != "" {
				out.WriteString(" point " + digitWords(fraction))
			}
			if core != value {
				if whole == "1" && strings.Trim(fraction, "0") == "" {
					out.WriteString(" dollar")
				} else {
					out.WriteString(" dollars")
				}
			}
		}
		out.WriteString(word[len(core):])
	}
	return out.String()
}

var smallNumbers = [...]string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten", "eleven", "twelve", "thirteen", "fourteen", "fifteen", "sixteen", "seventeen", "eighteen", "nineteen"}
var tens = [...]string{"", "", "twenty", "thirty", "forty", "fifty", "sixty", "seventy", "eighty", "ninety"}

func digitWords(digits string) string {
	var words []string
	for _, d := range digits {
		words = append(words, smallNumbers[d-'0'])
	}
	return strings.Join(words, " ")
}

// Only ASCII digit strings from numericToken reach this helper. Preserve
// leading zeroes and avoid interpreting long digit strings as quantities.
func englishInteger(s string) string {
	if len(s) > 9 || len(s) > 1 && s[0] == '0' {
		return digitWords(s)
	}
	n, _ := strconv.Atoi(s)
	return cardinal(n)
}

func cardinal(n int) string {
	if n < 20 {
		return smallNumbers[n]
	}
	words, rest := "", 0
	switch {
	case n >= 1000000:
		words, rest = cardinal(n/1000000)+" million", n%1000000
	case n >= 1000:
		words, rest = cardinal(n/1000)+" thousand", n%1000
	case n >= 100:
		words, rest = smallNumbers[n/100]+" hundred", n%100
	default:
		words, rest = tens[n/10], n%10
	}
	if rest > 0 {
		words += " " + cardinal(rest)
	}
	return words
}
