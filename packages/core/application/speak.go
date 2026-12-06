package application

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// normalizeSpoken turns text Orb will say into speakable prose. The displayed
// turn keeps the original; callers advance Turn.Spoken by the original clause
// length so the index still addresses Turn.Text.
func normalizeSpoken(s string, lang Language) string {
	if lang != SimplifiedChinese && hasHan(s) {
		lang = SimplifiedChinese
	}
	s = stripMarkdown(s)
	s = replaceURLs(s)
	s = replacePaths(s, lang)
	return collapseSpace(s)
}

func hasHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func stripMarkdown(s string) string {
	s = fenceRE.ReplaceAllString(s, "$1")
	s = codeRE.ReplaceAllString(s, "$1")
	s = imageRE.ReplaceAllString(s, "$1")
	s = linkRE.ReplaceAllString(s, "$1")
	s = headRE.ReplaceAllString(s, "")
	s = listRE.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "**", "")
	s = strings.ReplaceAll(s, "__", "")
	s = strings.ReplaceAll(s, "~~", "")
	s = strings.ReplaceAll(s, "*", "")
	s = underRE.ReplaceAllString(s, "${1}${2}")
	s = strings.ReplaceAll(s, "`", "")
	return s
}

func replaceURLs(s string) string {
	return urlRE.ReplaceAllStringFunc(s, func(m string) string {
		raw := m
		var trail string
		for len(raw) > 0 {
			r, size := utf8.DecodeLastRuneInString(raw)
			if !strings.ContainsRune(".,;:!?)", r) {
				break
			}
			trail = string(r) + trail
			raw = raw[:len(raw)-size]
		}
		host := urlHost(raw)
		if host == "" {
			return m
		}
		return host + trail
	})
}

func urlHost(raw string) string {
	// Avoid importing net/url's path cleaning surprises on partial strings.
	rest := raw
	switch {
	case strings.HasPrefix(rest, "https://"):
		rest = rest[len("https://"):]
	case strings.HasPrefix(rest, "http://"):
		rest = rest[len("http://"):]
	default:
		return ""
	}
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		rest = rest[:i]
	}
	if i := strings.LastIndex(rest, "@"); i >= 0 {
		rest = rest[i+1:]
	}
	if strings.HasPrefix(rest, "[") {
		if j := strings.Index(rest, "]"); j >= 0 {
			return rest[1:j]
		}
	}
	if h, _, ok := strings.Cut(rest, ":"); ok {
		return h
	}
	return rest
}

func replacePaths(s string, lang Language) string {
	return pathRE.ReplaceAllStringFunc(s, func(tok string) string {
		lead, core, trail := peelPath(tok)
		if !strings.ContainsAny(core, `/\`) {
			return tok
		}
		spoken := speakPath(core, lang)
		if spoken == core {
			return tok
		}
		return lead + spoken + trail
	})
}

func peelPath(tok string) (lead, core, trail string) {
	i, j := 0, len(tok)
	for i < j {
		r, size := utf8.DecodeRuneInString(tok[i:])
		if !isPathWrapper(r) {
			break
		}
		i += size
	}
	for j > i {
		r, size := utf8.DecodeLastRuneInString(tok[:j])
		if !isPathWrapper(r) {
			break
		}
		j -= size
	}
	return tok[:i], tok[i:j], tok[j:]
}

func isPathWrapper(r rune) bool {
	switch r {
	case '"', '\'', '(', ')', '[', ']', '{', '}', '<', '>', ',', ';', ':', '!', '?',
		'。', '！', '？', '，', '、', '；', '：', '…':
		return true
	default:
		return false
	}
}

func speakPath(p string, lang Language) string {
	trail := ""
	if strings.HasSuffix(p, ".") {
		inner := strings.TrimSuffix(p, ".")
		if fileExt(inner) != "" {
			p = inner
			trail = "."
		}
	}
	base := pathBase(p)
	if base == "" || base == "." || base == ".." || fileExt(base) == "" {
		return origPath(p, trail)
	}
	return speakFile(base, lang) + trail
}

// origPath puts a peeled sentence period back when the token is not a file.
func origPath(p, trail string) string {
	if trail == "" {
		return p
	}
	return p + trail
}

func pathBase(p string) string {
	p = strings.ReplaceAll(p, `\`, `/`)
	p = strings.TrimRight(p, "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

func speakFile(base string, lang Language) string {
	ext := fileExt(base)
	if ext == "" {
		return base
	}
	name := strings.TrimSuffix(base, "."+ext)
	return name + extSep(lang) + ext
}

func fileExt(path string) string {
	base := pathBase(path)
	dot := strings.LastIndex(base, ".")
	if dot <= 0 || dot == len(base)-1 {
		return ""
	}
	ext := base[dot+1:]
	for _, r := range ext {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return ""
		}
	}
	return ext
}

func extSep(lang Language) string {
	if lang == SimplifiedChinese {
		return " 点 "
	}
	return " dot "
}

func collapseSpace(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			space = true
			continue
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
		b.WriteRune(r)
	}
	return b.String()
}

// segmentSep is the join between two segments of one Orb turn. It is empty
// before CJK punctuation and between CJK characters.
func segmentSep(prev, next string) string {
	if prev == "" || next == "" {
		return ""
	}
	pr, _ := utf8.DecodeLastRuneInString(prev)
	nr, _ := utf8.DecodeRuneInString(next)
	if unicode.IsSpace(pr) || unicode.IsSpace(nr) {
		return ""
	}
	if isCJKPunct(nr) || isClosingPunct(nr) {
		return ""
	}
	if isCJKRune(pr) && isCJKRune(nr) {
		return ""
	}
	return " "
}

func isCJKRune(r rune) bool {
	return unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r)
}

func isCJKPunct(r rune) bool {
	switch r {
	case '，', '。', '！', '？', '、', '；', '：', '）', '】', '》', '」', '』', '…':
		return true
	default:
		return false
	}
}

func isClosingPunct(r rune) bool {
	switch r {
	case '.', ',', '!', '?', ';', ':', ')', ']', '}', '"', '\'':
		return true
	default:
		return false
	}
}

var (
	fenceRE = regexp.MustCompile("(?s)```[a-zA-Z0-9_-]*\n?(.*?)```")
	codeRE  = regexp.MustCompile("`([^`]*)`")
	imageRE = regexp.MustCompile(`!\[([^\]]*)\]\([^)]*\)`)
	linkRE  = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	headRE  = regexp.MustCompile(`(?m)^#{1,6}[ \t]*`)
	listRE  = regexp.MustCompile(`(?m)^[ \t]*(?:[-*+]|\d+[.)])[ \t]+`)
	underRE = regexp.MustCompile(`(^|[\s])_([^_\n]+)_`)
	urlRE   = regexp.MustCompile(`https?://[^\s<>\]]+`)
	pathRE  = regexp.MustCompile(`[^\s]*[/\\][^\s]*`)
)
