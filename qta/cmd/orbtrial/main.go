//go:build orbqta

// Command orbtrial drives Orb's MyGo views with a pixel-only operator.
// Setup and surfaces use preview fixtures. Conversation uses live DeepSeek.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/desktop/ui/app"
	"orb.local/desktop/ui/pages/onboarding"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/typography"
)

func main() {
	lang := flag.String("lang", "zh-Hans", "en or zh-Hans")
	fresh := flag.Bool("fresh", false, "begin at first launch")
	dir := flag.String("out", "", "new private output directory")
	client := flag.String("probe", "", "test one isolated ACP client")
	mount := flag.Bool("worker", false, "mount isolated OpenCode for delegated tasks")
	library := flag.String("library", "", "disposable trial library directory")
	flag.Parse()
	if *client != "" {
		if err := probe(*client); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if err := run(*dir, application.Language(*lang), *fresh, *mount, *library); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(dir string, lang application.Language, fresh, mount bool, library string) error {
	if lang != application.English && lang != application.SimplifiedChinese {
		return errors.New("unsupported language")
	}
	o, err := newTrial(lang, fresh)
	if err != nil {
		return err
	}
	o.library = library
	if mount {
		if fresh {
			return errors.New("worker trials require a configured profile")
		}
		err := o.mount()
		if o.work != nil {
			defer o.work.close()
		}
		if err != nil {
			return err
		}
	}
	defer o.close()
	if err := os.Mkdir(dir, 0700); err != nil {
		return fmt.Errorf("create private directory: %w", err)
	}
	typography.Register()
	store := runtime.New(o)
	queue := make(chan func(), 128)
	store.Dispatch = func(fn func()) { queue <- fn }
	store.Surfaces = o.Surfaces()
	opts := ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}}
	var tt *ui.Tester
	done := !fresh
	if fresh {
		page := onboarding.New(store, func() { done = true })
		tt = ui.NewTesterWith(page.View, onboarding.Width, onboarding.Height, opts)
	}
	scan := bufio.NewScanner(os.Stdin)
	var start time.Time
	action := "screen"
	enc := json.NewEncoder(os.Stdout)
	for i := 0; i <= 60; i++ {
		before := time.Now()
		o.stats = measures{}
		if action == "screen" {
			o.poll()
			if o.err != nil {
				return o.err
			}
		} else {
			if err := input(tt, o, action); err != nil {
				return err
			}
			if o.err != nil {
				return o.err
			}
		}
		for len(queue) > 0 {
			(<-queue)()
		}
		store.Refresh()
		if done {
			done = false
			if err := store.SyncSurfaces(); err != nil {
				return fmt.Errorf("load surfaces: %w", err)
			}
			tt = ui.NewTesterWith(app.New(store, "/").View, 1240, 800, opts)
		}
		tt.Frame()
		tt.Advance(100 * time.Millisecond)
		tt.Frame()
		name := fmt.Sprintf("%02d.png", i)
		file, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return fmt.Errorf("open frame: %w", err)
		}
		err = png.Encode(file, tt.Image())
		closeErr := file.Close()
		if err != nil || closeErr != nil {
			return errors.New("save frame failed")
		}
		if start.IsZero() {
			start = time.Now()
		}
		if o.work != nil {
			o.stats.Dispatches = o.work.calls.Load()
			o.stats.WorkerEnds = o.work.ended.Load()
			if tasks := o.work.manager.List(); len(tasks) > 0 {
				o.stats.TaskState = string(tasks[0].State)
			}
		}
		if err := enc.Encode(struct {
			Frame, Action     string
			ElapsedMS, StepMS int64
			Onboarded         bool
			measures
		}{name, strings.Fields(action)[0], time.Since(start).Milliseconds(), time.Since(before).Milliseconds(), store.State.Onboarded, o.stats}); err != nil {
			return fmt.Errorf("write metrics: %w", err)
		}
		if !scan.Scan() {
			return scan.Err()
		}
		action = scan.Text()
		if action == "quit" {
			return nil
		}
	}
	return errors.New("action limit reached")
}

func input(tt *ui.Tester, o *trial, line string) error {
	cmd, args, _ := strings.Cut(line, " ")
	var x, y, dy float32
	switch cmd {
	case "click", "move":
		if _, err := fmt.Sscan(args, &x, &y); err != nil {
			return errors.New("expected x y")
		}
		if cmd == "click" {
			tt.ClickAt(x, y)
		} else {
			tt.Move(x, y)
		}
	case "scroll":
		if _, err := fmt.Sscan(args, &x, &y, &dy); err != nil {
			return errors.New("expected x y dy")
		}
		tt.Scroll(x, y, 0, dy)
	case "key":
		key, ok := map[string]ui.Key{"enter": ui.KeyEnter, "tab": ui.KeyTab, "esc": ui.KeyEscape, "space": ui.KeySpace, "backspace": ui.KeyBackspace, "up": ui.KeyUp, "down": ui.KeyDown, "left": ui.KeyLeft, "right": ui.KeyRight}[args]
		if !ok {
			return errors.New("unsupported key")
		}
		tt.Key(0, key)
	case "type":
		tt.Type(args)
	case "speak":
		return o.submit(args, true)
	default:
		return errors.New("unsupported action")
	}
	return nil
}
