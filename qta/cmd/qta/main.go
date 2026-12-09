package main

import (
	"fmt"
	"os"
	"os/exec"

	_ "orb.local/qta/cases/imports"
	"orb.local/qta/catalog"
)

func main() {
	os.Exit(Run(os.Args[1:], catalog.All(), execute))
}

func execute(cmd catalog.Command) error {
	c := exec.Command(cmd.Args[0], cmd.Args[1:]...)
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	return c.Run()
}

// Run selects cases and runs one go test command per directory.
// A tag that matches nothing exits 1. An empty default set exits 0.
func Run(args []string, cases []catalog.Case, run func(catalog.Command) error) int {
	if len(args) == 0 || args[0] != "test" {
		fmt.Fprintln(os.Stderr, "usage: qta test [--tag Name]...")
		return 2
	}
	var tags []catalog.Tag
	for i := 1; i < len(args); i++ {
		if args[i] != "--tag" || i+1 >= len(args) {
			fmt.Fprintln(os.Stderr, "usage: qta test [--tag Name]...")
			return 2
		}
		i++
		tags = append(tags, catalog.Tag(args[i]))
	}
	selected := catalog.Select(cases, tags)
	if len(selected) == 0 {
		if len(tags) > 0 {
			fmt.Fprintln(os.Stderr, "no qta cases matched")
			return 1
		}
		return 0
	}
	for _, cmd := range catalog.TestCommands(selected) {
		if err := run(cmd); err != nil {
			return 1
		}
	}
	return 0
}
