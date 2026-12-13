package plugin

import (
	"strings"

	"orb.local/core/domain"
)

func hasProblem(problems []domain.PluginProblem, needle string) bool {
	for _, item := range problems {
		if strings.Contains(item.Message, needle) || strings.Contains(item.Hint, needle) {
			return true
		}
	}
	return false
}

func problemText(problems []domain.PluginProblem) string {
	var b strings.Builder
	for _, item := range problems {
		b.WriteString(item.File)
		b.WriteByte(' ')
		b.WriteString(item.Message)
		b.WriteByte('\n')
	}
	return b.String()
}
