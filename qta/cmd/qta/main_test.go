package main

import (
	"errors"
	"testing"

	"orb.local/qta/catalog"
)

func TestRunDefaultSelectsHermetic(t *testing.T) {
	cases := []catalog.Case{
		ready("hearing.enders", catalog.Hearing, catalog.Hermetic, "cases/hearing"),
		ready("speech.live", catalog.Speech, catalog.Live, "cases/speech"),
	}
	var ran []string
	code := Run([]string{"test"}, cases, func(cmd catalog.Command) error {
		ran = append(ran, cmd.Args[len(cmd.Args)-1])
		return nil
	})
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if len(ran) != 1 || ran[0] != "./cases/hearing/" {
		t.Fatalf("ran %v", ran)
	}
}

func TestRunTagAndDoesNotIncludeTheOtherLayer(t *testing.T) {
	cases := []catalog.Case{
		ready("hearing.enders", catalog.Hearing, catalog.Hermetic, "cases/hearing"),
		ready("hearing.live", catalog.Hearing, catalog.Live, "cases/hearing"),
	}
	var runs []string
	code := Run([]string{"test", "--tag", "Hearing", "--tag", "Live"}, cases, func(cmd catalog.Command) error {
		runs = append(runs, cmd.Args[8])
		return nil
	})
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if len(runs) != 1 || runs[0] != "^(TestEnds)$" {
		t.Fatalf("run filter %v", runs)
	}
}

func TestRunMissingTagExitsOne(t *testing.T) {
	called := false
	code := Run([]string{"test", "--tag", "Hearing"}, nil, func(catalog.Command) error {
		called = true
		return nil
	})
	if code != 1 || called {
		t.Fatalf("exit %d called %v", code, called)
	}
}

func TestRunEmptyDefaultExitsZero(t *testing.T) {
	code := Run([]string{"test"}, nil, func(catalog.Command) error {
		t.Fatal("ran a command")
		return nil
	})
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
}

func TestRunFailedTestExitsOne(t *testing.T) {
	cases := []catalog.Case{ready("hearing.enders", catalog.Hearing, catalog.Hermetic, "cases/hearing")}
	code := Run([]string{"test"}, cases, func(catalog.Command) error {
		return errors.New("fail")
	})
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
}

func ready(id string, surface, layer catalog.Tag, dir string) catalog.Case {
	return catalog.Case{
		ID: id, TimeoutMin: 1, Priority: catalog.High, Status: catalog.Ready,
		Tags: []catalog.Tag{surface, layer}, Test: "TestEnds", Dir: dir,
	}
}
