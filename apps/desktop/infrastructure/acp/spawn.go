package acp

import (
	"bytes"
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
	stderrText() string
	kill()
}

// child is a real OS process in its own process group. A small watcher
// holds a pipe whose write end lives in this process; when Orb exits for
// any reason the pipe closes and the watcher signals the group.
type child struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    io.ReadCloser
	errBuf *tailBuf
	pgid   int
	watch  *exec.Cmd
	hold   *os.File
	done   chan struct{}
	once   sync.Once
}

func (c *child) stdin() io.WriteCloser { return c.in }
func (c *child) stdout() io.ReadCloser { return c.out }
func (c *child) stderrText() string {
	if c.errBuf == nil {
		return ""
	}
	return c.errBuf.string()
}

func (c *child) kill() {
	c.once.Do(func() {
		if c.watch != nil && c.watch.Process != nil && c.watch.Process.Pid > 1 {
			_ = syscall.Kill(-c.watch.Process.Pid, syscall.SIGKILL)
		}
		if c.in != nil {
			_ = c.in.Close()
		}
		if c.pgid > 1 {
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
		if c.hold != nil {
			_ = c.hold.Close()
		}
		if c.out != nil {
			_ = c.out.Close()
		}
	})
}

func startChild(ctx context.Context, argv []string, dir string, env []string) (process, error) {
	if len(argv) == 0 {
		return nil, errMissing
	}
	cmd := exec.Command(argv[0], argv[1:]...)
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
	errBuf := &tailBuf{max: 8 << 10}
	cmd.Stderr = errBuf
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, err
	}
	ch := &child{
		cmd:    cmd,
		in:     stdin,
		out:    stdout,
		errBuf: errBuf,
		pgid:   cmd.Process.Pid,
		done:   make(chan struct{}),
	}
	go func() {
		_ = cmd.Wait()
		close(ch.done)
	}()
	ch.startWatch()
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
    exit 0 unless kill 0, $pgid;
    if ($sel->can_read(0.5)) {
        kill 'TERM', -$pgid;
        select undef, undef, undef, 0.4;
        kill 'KILL', -$pgid;
        exit 0;
    }
}
`

func (c *child) startWatch() {
	perl := "/usr/bin/perl"
	if !executable(perl) {
		return
	}
	r, w, err := os.Pipe()
	if err != nil {
		return
	}
	cmd := exec.Command(perl, "-e", watchScript, "--", strconv.Itoa(c.pgid))
	cmd.ExtraFiles = []*os.File{r}
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		_ = r.Close()
		_ = w.Close()
		return
	}
	_ = r.Close()
	c.watch = cmd
	c.hold = w
	go func() { _ = cmd.Wait() }()
}

type tailBuf struct {
	mu  sync.Mutex
	b   []byte
	max int
}

func (t *tailBuf) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if t.max > 0 && len(t.b) > t.max {
		t.b = append([]byte(nil), t.b[len(t.b)-t.max:]...)
	}
	return len(p), nil
}

func (t *tailBuf) string() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(bytes.TrimSpace(t.b))
}
