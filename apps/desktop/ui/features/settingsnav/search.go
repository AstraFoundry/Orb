package settingsnav

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"orb.local/desktop/ui/shared/copy"
)

// Search scoring and tokenization are ported from Orca's
// src/renderer/src/components/settings/search/settings-search.ts.
// Per CLAUDE.md rule 5, we reuse Orca's tiered whole-query ranking
// (section title > entry title > description > keyword > all-words fallback),
// CJK/unsegmented script splitting, and short-token prefix guard.
// Deliberately different: uses only Go stdlib (no sibling features/search
// import per FSD rules, and no NFD table without pulling
// golang.org/x/text/unicode/norm directly) and always indexes the opposite
// locale's copy in the keyword tier for seamless cross-locale EN + zh-Hans lookup.
const (
	maxQueryBytes     = 2 * 1024
	noMatchScore      = 0
	allWordsScore     = 100
	allWordsMaxTokens = 8
	// Shorter Latin tokens must equal a word so "on us" cannot hit "optional"/"status".
	prefixMinLength = 3
)

type scoreTier struct {
	exact     int
	prefix    int
	substring int
}

var (
	sectionTitleTier = scoreTier{exact: 900, prefix: 850, substring: 800}
	entryTitleTier   = scoreTier{exact: 700, prefix: 650, substring: 600}
	descriptionTier  = scoreTier{exact: 500, prefix: 450, substring: 400}
	keywordTier      = scoreTier{exact: 300, prefix: 250, substring: 200}
)

// MatchField identifies which field produced the winning score for a result.
type MatchField string

const (
	MatchSection  MatchField = "section"
	MatchTitle    MatchField = "title"
	MatchDesc     MatchField = "description"
	MatchKeyword  MatchField = "keyword"
	MatchAllWords MatchField = "all_words"
)

// Result is one ranked search hit for a Settings entry.
type Result struct {
	Entry        Entry
	Section      Section
	Score        int
	MatchedField MatchField
}

type queryToken struct {
	text        string
	unsegmented bool
}

type queryState struct {
	normalized     string
	allWordsTokens []queryToken // nil for single-word or over-long queries
}

// Search ranks Settings entries matching query in lang while keeping both
// English and Simplified Chinese copy and keywords searchable regardless of
// the active UI language. Results are ordered by descending score, then
// catalog order.
func Search(query string, lang copy.Lang) []Result {
	if len(query) > maxQueryBytes {
		return nil
	}
	normalized := foldText(query)
	if normalized == "" {
		return nil
	}
	qs := queryState{
		normalized:     normalized,
		allWordsTokens: buildAllWordsTokens(normalized),
	}

	activeCat := copy.For(string(lang))
	otherLang := copy.Chinese
	if activeCat.Zh() {
		otherLang = copy.English
	}
	otherCat := copy.For(string(otherLang))

	secByID := make(map[string]Section, len(sections))
	for _, s := range sections {
		secByID[s.ID] = s
	}

	type candidate struct {
		result Result
		index  int
	}
	var hits []candidate
	for idx, e := range entries {
		sec, ok := secByID[e.SectionID]
		if !ok {
			continue
		}
		score, field := scoreEntry(qs, sec, e, activeCat, otherCat)
		if score > noMatchScore {
			hits = append(hits, candidate{
				result: Result{
					Entry:        e,
					Section:      sec,
					Score:        score,
					MatchedField: field,
				},
				index: idx,
			})
		}
	}
	slices.SortFunc(hits, func(a, b candidate) int {
		if c := cmp.Compare(b.result.Score, a.result.Score); c != 0 {
			return c
		}
		return cmp.Compare(a.index, b.index)
	})
	if len(hits) == 0 {
		return nil
	}
	out := make([]Result, len(hits))
	for i, h := range hits {
		out[i] = h.result
	}
	return out
}

func foldText(s string) string {
	folded := strings.ToLower(strings.Join(strings.Fields(s), " "))
	if folded == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(folded))
	for _, r := range folded {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if r == 'ı' {
			r = 'i'
		}
		b.WriteRune(r)
	}
	return b.String()
}

func isUnsegmentedScript(r rune) bool {
	return unicode.Is(unicode.Han, r) ||
		unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) ||
		unicode.Is(unicode.Hangul, r) ||
		r == '\u30fc' // Katakana-Hiragana prolonged sound mark (ー)
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsNumber(r)
}

// splitWords mirrors Orca's splitSettingsSearchWords: splits runs of
// letters/marks/numbers and splits again where unspaced CJK scripts meet
// spaced scripts (e.g. "ai额度" -> ["ai", "额度"]), keeping marks attached
// to their preceding base character.
func splitWords(folded string) []string {
	var words []string
	var cur strings.Builder
	inWord := false
	curUnseg := false
	hasBase := false

	flush := func() {
		if cur.Len() > 0 {
			words = append(words, cur.String())
			cur.Reset()
		}
		hasBase = false
	}

	for _, r := range folded {
		if !isWordRune(r) {
			if inWord {
				flush()
				inWord = false
			}
			continue
		}
		inWord = true
		if unicode.IsMark(r) {
			cur.WriteRune(r)
			continue
		}
		unseg := isUnsegmentedScript(r)
		if hasBase && unseg != curUnseg {
			flush()
		}
		curUnseg = unseg
		hasBase = true
		cur.WriteRune(r)
	}
	if inWord {
		flush()
	}
	return words
}

func hasUnsegmented(s string) bool {
	for _, r := range s {
		if !unicode.IsMark(r) && isUnsegmentedScript(r) {
			return true
		}
	}
	return false
}

func buildAllWordsTokens(normalized string) []queryToken {
	words := splitWords(normalized)
	if len(words) < 2 {
		return nil
	}
	seen := make(map[string]struct{}, len(words))
	tokens := make([]queryToken, 0, len(words))
	for _, w := range words {
		if _, dup := seen[w]; dup {
			continue
		}
		seen[w] = struct{}{}
		tokens = append(tokens, queryToken{
			text:        w,
			unsegmented: hasUnsegmented(w),
		})
	}
	if len(tokens) > allWordsMaxTokens {
		return nil
	}
	return tokens
}

func containsAtWordStart(folded, query string) bool {
	start := 0
	for {
		idx := strings.Index(folded[start:], query)
		if idx < 0 {
			return false
		}
		pos := start + idx
		if pos == 0 {
			return true
		}
		prev, _ := utf8.DecodeLastRuneInString(folded[:pos])
		if !isWordRune(prev) {
			return true
		}
		_, size := utf8.DecodeRuneInString(folded[pos:])
		start = pos + size
	}
}

func scoreField(query, folded string, tier scoreTier, requireWordStart bool) int {
	if folded == "" {
		return noMatchScore
	}
	if folded == query {
		return tier.exact
	}
	if strings.HasPrefix(folded, query) {
		return tier.prefix
	}
	if requireWordStart {
		if containsAtWordStart(folded, query) {
			return tier.substring
		}
		return noMatchScore
	}
	if strings.Contains(folded, query) {
		return tier.substring
	}
	return noMatchScore
}

func scoreEntry(qs queryState, sec Section, e Entry, activeCat, otherCat copy.Catalog) (int, MatchField) {
	secTitle := foldText(activeCat.Text(sec.TitleKey))
	entryTitle := foldText(activeCat.Text(e.TitleKey))
	entryDesc := ""
	if e.DescKey != "" {
		entryDesc = foldText(activeCat.Text(e.DescKey))
	}

	otherSecTitle := foldText(otherCat.Text(sec.TitleKey))
	otherEntryTitle := foldText(otherCat.Text(e.TitleKey))
	otherEntryDesc := ""
	if e.DescKey != "" {
		otherEntryDesc = foldText(otherCat.Text(e.DescKey))
	}

	best := noMatchScore
	bestField := MatchField("")
	consider := func(s int, f MatchField) {
		if s > best {
			best = s
			bestField = f
		}
	}

	consider(scoreField(qs.normalized, secTitle, sectionTitleTier, false), MatchSection)
	consider(scoreField(qs.normalized, entryTitle, entryTitleTier, false), MatchTitle)
	consider(scoreField(qs.normalized, entryDesc, descriptionTier, false), MatchDesc)

	keywords := make([]string, 0, len(sec.Keywords)+len(e.Keywords)+3)
	for _, v := range []string{otherSecTitle, otherEntryTitle, otherEntryDesc} {
		if v != "" {
			keywords = append(keywords, v)
		}
	}
	for _, kw := range sec.Keywords {
		if f := foldText(kw); f != "" {
			keywords = append(keywords, f)
		}
	}
	for _, kw := range e.Keywords {
		if f := foldText(kw); f != "" {
			keywords = append(keywords, f)
		}
	}
	requireWordStart := !hasUnsegmented(qs.normalized)
	for _, kw := range keywords {
		consider(scoreField(qs.normalized, kw, keywordTier, requireWordStart), MatchKeyword)
	}

	if best > noMatchScore || len(qs.allWordsTokens) == 0 {
		return best, bestField
	}

	fields := make([]string, 0, len(keywords)+3)
	for _, v := range []string{secTitle, entryTitle, entryDesc} {
		if v != "" {
			fields = append(fields, v)
		}
	}
	fields = append(fields, keywords...)
	if matchesAllWords(qs.allWordsTokens, fields) {
		return allWordsScore, MatchAllWords
	}
	return noMatchScore, ""
}

func matchesAllWords(tokens []queryToken, fields []string) bool {
	var fieldWords map[string]struct{}
	ensureWords := func() {
		if fieldWords != nil {
			return
		}
		fieldWords = make(map[string]struct{})
		for _, f := range fields {
			for _, w := range splitWords(f) {
				fieldWords[w] = struct{}{}
			}
		}
	}

	for _, tok := range tokens {
		if tok.unsegmented {
			found := false
			for _, f := range fields {
				if strings.Contains(f, tok.text) {
					found = true
					break
				}
			}
			if !found {
				return false
			}
			continue
		}
		ensureWords()
		if utf8.RuneCountInString(tok.text) < prefixMinLength {
			if _, ok := fieldWords[tok.text]; !ok {
				return false
			}
			continue
		}
		found := false
		for w := range fieldWords {
			if strings.HasPrefix(w, tok.text) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
