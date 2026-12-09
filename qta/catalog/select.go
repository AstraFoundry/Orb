package catalog

import (
	"regexp"
	"strings"
	"time"
)

// Command is one go test invocation for a directory of selected cases.
type Command struct {
	Args    []string
	Timeout time.Duration
}

// Select returns Ready cases. With no tags, only Hermetic cases are returned.
// Every tag must be present on a case.
func Select(cases []Case, tags []Tag) []Case {
	var out []Case
	for _, c := range cases {
		if c.Status != Ready {
			continue
		}
		if len(tags) == 0 {
			if !has(c, Hermetic) {
				continue
			}
		} else if !hasAll(c, tags) {
			continue
		}
		out = append(out, c)
	}
	return out
}

// TestCommands builds one go test command per case directory.
// The timeout is the sum of those cases' minutes, and at least one minute.
func TestCommands(cases []Case) []Command {
	type group struct {
		dir   string
		cases []Case
	}
	var groups []group
	index := map[string]int{}
	for _, c := range cases {
		i, ok := index[c.Dir]
		if !ok {
			index[c.Dir] = len(groups)
			groups = append(groups, group{dir: c.Dir})
			i = len(groups) - 1
		}
		groups[i].cases = append(groups[i].cases, c)
	}
	cmds := make([]Command, 0, len(groups))
	for _, g := range groups {
		mins := 0
		names := make([]string, len(g.cases))
		for i, c := range g.cases {
			mins += c.TimeoutMin
			names[i] = regexp.QuoteMeta(c.Test)
		}
		if mins < 1 {
			mins = 1
		}
		timeout := time.Duration(mins) * time.Minute
		run := "^(" + strings.Join(names, "|") + ")$"
		dir := g.dir
		if !strings.HasPrefix(dir, "./") {
			dir = "./" + dir
		}
		if !strings.HasSuffix(dir, "/") {
			dir += "/"
		}
		cmds = append(cmds, Command{
			Timeout: timeout,
			Args: []string{
				"go", "test", "-tags", "orbqta", "-count=1",
				"-timeout", timeout.String(), "-run", run, dir,
			},
		})
	}
	return cmds
}

func hasAll(c Case, tags []Tag) bool {
	for _, tag := range tags {
		if !has(c, tag) {
			return false
		}
	}
	return true
}
