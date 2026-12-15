package cascade

import (
	"regexp"
	"strings"

	"orb.local/core/application"
	"orb.local/core/realtime"
)

// Only look for a product immediately after an assignment verb. A product
// mentioned as the subject of a review does not select a worker.
var spokenAssignee = regexp.MustCompile(`(?i)(?:请|叫|让|委托|交给|指派|派给|找|用|\bask |\bhave |\bdelegate to |\bassign to )\s*([a-z][a-z0-9-]*(?: +[a-z][a-z0-9-]*)?)`)

// A shared prefix can be an ASR collision (OpenClaw vs OpenCode). Never
// rewrite the transcript or dispatch a fuzzy match. Keep the question in
// history so that a follow-up can resolve it without repeating the task.
func clarifyHand(text string, cfg realtime.Config) string {
	compact := func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), "")) }
	for _, m := range spokenAssignee.FindAllStringSubmatch(text, -1) {
		heard := compact(m[1])
		var candidate string
		for _, name := range cfg.Hands {
			key := compact(name)
			if key == heard || key == compact(strings.Fields(m[1])[0]) {
				candidate = ""
				break
			}
			if len(key) > 4 && len(heard) >= 4 && key[:4] == heard[:4] {
				candidate = name
			}
		}
		if candidate != "" {
			return application.Phrase(application.Language(cfg.Language), "I may have misheard the name. Did you mean "+candidate+"?", "我可能听错了名字。你说的是 "+candidate+" 吗？")
		}
	}
	return ""
}
