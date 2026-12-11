package acp

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"syscall"
	"time"
)

// errMissing means the catalog command is not installed.
var errMissing = errors.New("not installed")

// process is one ACP child. kill ends its process group.
type process interface {
	stdin() io.WriteCloser
	stdout() io.ReadCloser
	kill()
}

// child is a real OS process in its own process group. A small watcher
// holds a pipe whose write end lives in this process; when Orb exits for
// any reason the pipe closes and the watcher signals the group.
type child struct {
	in      io.WriteCloser
	out     io.ReadCloser
	pgid    int
	watch   *exec.Cmd
	hold    *os.File
	done    chan struct{}
	watched chan struct{}
	leased  bool
	once    sync.Once
}

func (c *child) stdin() io.WriteCloser { return c.in }
func (c *child) stdout() io.ReadCloser { return c.out }
func (c *child) kill() {
	c.once.Do(func() {
		if !c.leased && c.watch != nil && c.watch.Process != nil && c.watch.Process.Pid > 1 {
			_ = syscall.Kill(-c.watch.Process.Pid, syscall.SIGKILL)
		}
		if c.hold != nil {
			_ = c.hold.Close()
		}
		if c.in != nil {
			_ = c.in.Close()
		}
		if c.pgid > 1 && (!c.leased || c.watched == nil) {
			_ = syscall.Kill(-c.pgid, syscall.SIGTERM)
		}
		select {
		case <-c.done:
		case <-time.After(500 * time.Millisecond):
			if c.pgid > 1 {
				_ = syscall.Kill(-c.pgid, syscall.SIGKILL)
			}
			select {
			case <-c.done:
			case <-time.After(500 * time.Millisecond):
			}
		}
		if c.leased && c.watched != nil {
			select {
			case <-c.watched:
			case <-time.After(time.Second):
				// An unconfirmed group keeps its lease in the watcher.
			}
		}
		if c.out != nil {
			_ = c.out.Close()
		}
	})
}

func startChild(ctx context.Context, argv []string, dir string, env []string, lease *os.File) (process, error) {
	if len(argv) == 0 {
		return nil, errMissing
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	var gate *os.File
	if lease != nil {
		// A crash before watcher startup closes the gate without running the
		// provider. After startup both the watcher and child hold the lock.
		read, write, err := os.Pipe()
		if err != nil {
			return nil, err
		}
		defer read.Close()
		defer write.Close()
		gate = write
		cmd = exec.Command("/bin/sh", append([]string{"-c",
			"IFS= read -r ready <&3 && exec 3<&- && exec \"$@\"", "orb-acp"}, argv...)...)
		cmd.ExtraFiles = []*os.File{read, lease}
	}
	cmd.Dir = dir
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, err
	}
	ch := &child{
		in:     stdin,
		out:    stdout,
		pgid:   cmd.Process.Pid,
		done:   make(chan struct{}),
		leased: lease != nil,
	}
	go func() {
		_ = cmd.Wait()
		close(ch.done)
	}()
	if err := ch.startWatch(lease); err != nil && lease != nil {
		ch.kill()
		return nil, err
	}
	if gate != nil {
		if _, err := io.WriteString(gate, "start\n"); err != nil {
			ch.kill()
			return nil, err
		}
	}
	if ctx.Err() != nil {
		ch.kill()
		return nil, ctx.Err()
	}
	return ch, nil
}

// watchScript polls the parent liveness pipe (fd 3). EOF means Orb is gone.
const watchScript = `
use strict;
use IO::Select;
my $pgid = shift @ARGV;
exit 0 unless defined $pgid && $pgid =~ /^\d+$/ && $pgid > 1;
open my $fh, '<&=3' or exit 0;
my $sel = IO::Select->new($fh);
while (1) {
    exit 0 unless kill 0, -$pgid;
    if ($sel->can_read(0.5) || !kill 0, $pgid) {
        kill 'TERM', -$pgid;
        for (1..8) {
            exit 0 unless kill 0, -$pgid;
            select undef, undef, undef, 0.05;
        }
        kill 'KILL', -$pgid;
        if ($ARGV[0]) {
            while (kill 0, -$pgid) { select undef, undef, undef, 0.1; }
        }
        exit 0;
    }
}
`

func (c *child) startWatch(lease *os.File) error {
	perl := "/usr/bin/perl"
	if !executable(perl) {
		return errors.New("ACP process watcher is unavailable")
	}
	r, w, err := os.Pipe()
	if err != nil {
		return err
	}
	cmd := exec.Command(perl, "-e", watchScript, "--", strconv.Itoa(c.pgid))
	cmd.ExtraFiles = []*os.File{r}
	if lease != nil {
		cmd.Args = append(cmd.Args, "leased")
		cmd.ExtraFiles = append(cmd.ExtraFiles, lease)
	}
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		_ = r.Close()
		_ = w.Close()
		return err
	}
	_ = r.Close()
	c.watch = cmd
	c.hold = w
	c.watched = make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(c.watched)
	}()
	return nil
}
