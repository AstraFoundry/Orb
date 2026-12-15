package editorial

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Propose recognizes deliberately narrow requests. It never persists text.
// Unclear language belongs in the editable form, not an inferred rule.
var (
	duration = regexp.MustCompile(`(?i)(?:for (?:the )?(?:next )?|未来|最近|接下来|接下来的)([0-9]{1,3}|one|two|一|两|二) *(days?|weeks?|天|周)`)
	request  = regexp.MustCompile(`(?i)^(?:(?:please|orb|请|以后|今后|帮我|给我)[ ,，]*)*(more(?: articles)? (?:about |on )?|follow |prioritize |show less (?:about |on )?|less (?:about |on )?|only (?:show )?|exclude |skip |多推荐|多推送|多推|重点关注|关注|少推送|少推|少推荐|只看|屏蔽|不要再推|不要推)(.+)$`)
)

func Propose(input, topic string, now time.Time) string {
	if len(input) > 1024 || strings.ContainsAny(input, "\n\r?|？“”\"") {
		return ""
	}
	input = strings.TrimSpace(strings.TrimRight(strings.TrimSpace(input), ".!。！"))
	var suffix string
	if m := duration.FindStringSubmatch(input); m != nil {
		n, _ := strconv.Atoi(m[1])
		switch strings.ToLower(m[1]) {
		case "one", "一":
			n = 1
		case "two", "两", "二":
			n = 2
		}
		if strings.HasPrefix(strings.ToLower(m[2]), "week") || m[2] == "周" {
			n *= 7
		}
		if n < 1 || n > 365 {
			return ""
		}
		suffix = " | until=" + now.AddDate(0, 0, n).UTC().Format(time.RFC3339)
		input = strings.Trim(strings.Replace(input, m[0], "", 1), " ,，")
	}
	m := request.FindStringSubmatch(input)
	if m == nil {
		return ""
	}
	kind := "focus"
	switch v := strings.ToLower(m[1]); {
	case strings.Contains(v, "less") || strings.HasPrefix(v, "少"):
		kind = "less"
	case strings.HasPrefix(v, "only") || v == "只看":
		kind = "only"
	case v == "exclude " || v == "skip " || v == "屏蔽" || strings.HasPrefix(v, "不要"):
		kind = "exclude"
	}
	value := strings.TrimSpace(m[2])
	for _, word := range []string{"一些", "关于", "有关"} {
		value = strings.TrimSpace(strings.TrimPrefix(value, word))
	}
	for _, word := range []string{"的消息", "的新闻", "的文章", "的内容", "方面", "相关"} {
		value = strings.TrimSpace(strings.TrimSuffix(value, word))
	}
	if topic != "" && (value == topic+"新闻" || value == topic+"文章") {
		value = topic
	}
	if strings.EqualFold(value, "like this") || value == "类似" || value == "这类" || value == "这样的" {
		value = topic
	}
	if value == "" || len(value) > 256 || strings.ContainsAny(value, "\n\r|，,。；;") || strings.Contains(strings.ToLower(value), " but ") {
		return ""
	}
	return "- " + kind + ": " + value + suffix
}
