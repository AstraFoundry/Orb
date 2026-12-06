package bootstrap

import (
	"testing"
)

func TestDaemonCommandDetachesFromTheHost(t *testing.T) {
	cmd := daemonCommand("/usr/bin/true", t.TempDir(), nil)
	if cmd.SysProcAttr == nil || !cmd.SysProcAttr.Setsid {
		t.Fatal("orbd must start in a new session so closing the host does not signal it")
	}
	if len(cmd.Args) != 3 || cmd.Args[1] != "-data-dir" {
		t.Fatalf("args %v", cmd.Args)
	}
}
