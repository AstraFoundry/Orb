package editorial

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	defaultEnglish = "Make me a feed about my interests. Keep the tone clear and direct. Ensure it is quick to skim. Try to avoid clickbait."
	defaultChinese = "根据我的兴趣为我推荐内容。表达清晰直接，方便快速浏览，尽量避免标题党。"
)

// DefaultInstructions is display text for an unedited Feed, never a topic.
func DefaultInstructions(lang string) string {
	if strings.EqualFold(lang, "zh") || strings.HasPrefix(strings.ToLower(lang), "zh-") {
		return defaultChinese
	}
	return defaultEnglish
}

func IsDefaultInstructions(s string) bool {
	s = strings.Join(strings.Fields(s), " ")
	return s == defaultEnglish || s == defaultChinese
}

type SeedPlan struct {
	Interests, Sources, MatchedTopics []string
	Seeded                            bool
}

type sourceMatch struct {
	url, topic string
	score      int
}

// Inherited agent instructions are hidden comments in USER.md. A URL alone
// (including a preferred source rule) is never evidence of a reading interest.
var ignoredSeedText = regexp.MustCompile(`(?is)<!--.*?(?:-->|$)|https?://[^\s<>]+`)

// "go" is also an everyday verb. Accept it as a standalone interest or a
// capitalized language name, including next to Han text.
var goLanguage = regexp.MustCompile(`(?:^|[^\p{Latin}\d])Go(?:$|[^\p{Latin}\d])`)

func topicalText(text string) string {
	var out strings.Builder
	for line := range strings.SplitSeq(ignoredSeedText.ReplaceAllString(text, " "), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || IsDefaultInstructions(line) {
			continue
		}
		out.WriteString(line)
		out.WriteByte('\n')
	}
	return out.String()
}

func containsFold(list []string, term string) bool {
	return slices.ContainsFunc(list, func(s string) bool { return strings.EqualFold(s, term) })
}

func matchCatalog(text string, p Profile) ([]sourceMatch, []string) {
	text = topicalText(text)
	lower := strings.ToLower(text)
	var matches []sourceMatch
	for _, src := range Catalog() {
		topic := src.Topics[0]
		if containsFold(p.MutedSources, src.URL) || containsFold(p.MutedTopics, topic) {
			continue
		}
		score := 0
		for _, term := range append(src.Topics, src.Keywords...) {
			if containsFold(p.MutedTopics, term) || !matchesInterest(lower, term) {
				continue
			}
			// Avoid interpreting the everyday verb as the language.
			if term == "Go" && !goLanguage.MatchString(text) && strings.TrimSpace(lower) != "go" {
				continue
			}
			score++
		}
		if score > 0 {
			matches = append(matches, sourceMatch{src.URL, topic, score})
		}
	}
	slices.SortStableFunc(matches, func(a, b sourceMatch) int { return cmp.Compare(b.score, a.score) })
	var topics []string
	for _, m := range matches {
		if !slices.Contains(topics, m.topic) {
			topics = append(topics, m.topic)
		}
	}
	return matches, topics
}

// ExtractTopics returns only catalog labels, ordered by the strongest matching
// source for each topic. Repetition of a keyword adds no weight.
func ExtractTopics(text string) []string {
	_, topics := matchCatalog(text, Profile{})
	return topics
}

// PlanAutoSeed uses only positive coverage rules. Exclusions, source hints and
// presentation instructions cannot independently trigger a network check.
func PlanAutoSeed(current Profile, prefText string, optedOut bool) SeedPlan {
	if optedOut || current.Paused || len(current.Sources) != 0 {
		return SeedPlan{}
	}
	parts := []string{prefText}
	if !IsDefaultInstructions(current.Instructions) {
		plan, err := Compile(current.Instructions, time.Now())
		if err != nil {
			return SeedPlan{}
		}
		for _, rule := range plan.Rules {
			switch rule.Kind {
			case "focus", "only", "cover":
				parts = append(parts, rule.Value)
			}
		}
	}
	parts = append(parts, current.Interests...)
	matches, topics := matchCatalog(strings.Join(parts, "\n"), current)
	if len(matches) == 0 {
		return SeedPlan{}
	}

	// Reserve one slot per topic before adding another source on a subject.
	selected := make(map[string]bool)
	for _, topic := range topics[:min(4, len(topics))] {
		for _, m := range matches {
			if m.topic == topic {
				selected[m.url] = true
				break
			}
		}
	}
	var sources []string
	for _, m := range matches {
		if len(selected) < 4 {
			selected[m.url] = true
		}
		if selected[m.url] {
			sources = append(sources, m.url)
		}
	}
	p := Defaults()
	p.Sources = sources
	p.Interests = slices.Clone(topics[:min(6, len(topics))])
	if !p.Valid() {
		return SeedPlan{}
	}
	return SeedPlan{Interests: p.Interests, Sources: sources, MatchedTopics: topics, Seeded: true}
}
