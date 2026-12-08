package brain

import (
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// Filter and the default follow Arion's cloudpolish/models.go. Republic lists
// what the provider offers; these rules keep general chat models and start on
// the fast tier (GPT Luna, Claude Haiku, DeepSeek Flash, Gemini Flash-Lite).
// An undated alias wins over its dated snapshot. ChatGPT is not a provider.

var unsuited = []string{"preview", "exp", "realtime", "audio", "tts", "image", "transcribe", "embed", "search", "vision"}

// tiers lists, per provider, the model families to start on when the user did
// not choose one. Each tier is a set of substrings a model id must all
// contain. Earlier tiers win.
var tiers = map[string][][]string{
	"openai":               {{"luna"}, {"mini"}},
	"chatgpt":              {{"luna"}, {"mini"}, {"gpt"}},
	"openai-compatible":    {{"luna"}, {"mini"}},
	"anthropic":            {{"haiku"}},
	"anthropic-compatible": {{"haiku"}},
	"google":               {{"flash-lite"}, {"flash"}},
	"deepseek":             {{"flash"}, {"deepseek-chat"}},
	"dashscope":            {{"qwen-flash"}, {"qwen-turbo"}, {"qwen-plus"}, {"qwen"}},
	"openrouter":           {{"openai/", "luna"}, {"anthropic/", "haiku"}, {"deepseek/", "flash"}, {"google/", "flash-lite"}},
}

// filterModels drops ids that are not general chat models. The result is sorted.
func filterModels(ids []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, id := range ids {
		if id == "" || seen[id] || !suitable(id) {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func suitable(id string) bool {
	low := strings.ToLower(id)
	for _, word := range unsuited {
		if strings.Contains(low, word) {
			return false
		}
	}
	return true
}

// DefaultModel picks the newest model of the first matching tier. It returns
// "" when no tier matches.
func DefaultModel(provider string, models []string) string {
	for _, tier := range tiers[provider] {
		best := ""
		for _, id := range models {
			if matches(strings.ToLower(id), tier) && (best == "" || newer(id, best)) {
				best = id
			}
		}
		if best != "" {
			return best
		}
	}
	return ""
}

func matches(id string, tier []string) bool {
	for _, word := range unsuited {
		if strings.Contains(id, word) {
			return false
		}
	}
	for _, part := range tier {
		if !strings.Contains(id, part) {
			return false
		}
	}
	return true
}

// newer orders by version numbers, then prefers the shorter id: the alias
// over its dated snapshot.
func newer(a, b string) bool {
	va, vb := version(a), version(b)
	for i := 0; i < len(va) && i < len(vb); i++ {
		if va[i] != vb[i] {
			return va[i] > vb[i]
		}
	}
	if len(va) != len(vb) {
		return len(va) > len(vb)
	}
	return len(a) < len(b)
}

// dated matches a snapshot date: 2026-07-01, or 20251001 and other runs of
// four digits or more.
var dated = regexp.MustCompile(`\d{4}-\d{2}-\d{2}|\d{4,}`)

func version(id string) []int {
	var out []int
	for _, field := range strings.FieldsFunc(dated.ReplaceAllString(id, ""), func(r rune) bool { return !unicode.IsDigit(r) }) {
		n, _ := strconv.Atoi(field)
		out = append(out, n)
	}
	return out
}

// pick is the model Connect stores. A named model must be in a non-empty
// catalog. An empty catalog keeps the static fallback. A catalog with no
// tier match starts on the first listed name so the profile still has a model.
func pick(provider, requested string, listed []string) (string, error) {
	requested = strings.TrimSpace(requested)
	if requested != "" {
		if len(listed) > 0 && !slices.Contains(listed, requested) {
			return "", errModel
		}
		return requested, nil
	}
	if len(listed) == 0 {
		spec, ok := specByID(provider)
		if !ok || spec.DefaultModel == "" {
			return "", errModel
		}
		return spec.DefaultModel, nil
	}
	if chosen := DefaultModel(provider, listed); chosen != "" {
		return chosen, nil
	}
	return listed[0], nil
}
