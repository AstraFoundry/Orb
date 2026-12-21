package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
)

// Keep standing input permissions local to the Mac. Neither the model's
// page tools nor a remote settings update can grant automatic navigation.
func readControlPolicy(path string) (enabled, automatic bool, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return true, false, nil
	}
	if err != nil {
		return false, false, fmt.Errorf("read computer preference: %w", err)
	}
	switch strings.TrimSpace(string(data)) {
	case "off":
		return false, false, nil
	case "manual":
		return true, false, nil
	case "navigation":
		return true, true, nil
	}
	return false, false, errors.New("invalid computer preference")
}

// Match the existing private-file replacement used by voice protection.
func saveControlPolicy(path string, enabled, automatic bool) error {
	value := "manual"
	if !enabled {
		value = "off"
	} else if automatic {
		value = "navigation"
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".control-*")
	if err != nil {
		return fmt.Errorf("create computer preference: %w", err)
	}
	defer os.Remove(file.Name())
	_, err = file.WriteString(value + "\n")
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(file.Name(), path)
	}
	if err != nil {
		return fmt.Errorf("save computer preference: %w", err)
	}
	return nil
}

func (a *App) mountControlPolicy() {
	cc, store := &a.computer, a.store
	report := func(err error) {
		a.opts.Log.Warn("computer preference unavailable", "err", err)
		store.Notice(runtime.Notice{Text: store.Copy().Text(copy.ControlPreferenceError), Type: "error"})
	}
	enabled, auto, err := readControlPolicy(cc.preference)
	if err != nil {
		report(err)
	}
	store.ComputerEnabled, store.AutoNavigation = enabled, auto
	cc.automatic.Store(auto)
	store.SetComputerPolicy = func(on, automatic bool) {
		automatic = automatic && on
		if err := saveControlPolicy(cc.preference, on, automatic); err != nil {
			report(err)
			// A failed write cannot enable anything. A revocation still
			// takes effect for the rest of this process.
			on = on && store.ComputerEnabled
			automatic = automatic && store.AutoNavigation
		}
		revoke := cc.automatic.Swap(automatic) && !automatic
		store.ComputerEnabled, store.AutoNavigation = on, automatic
		if (!on || revoke) && store.ComputerActive {
			a.endComputer()
			a.orb.Interrupt()
		}
		store.Apply(func() {})
	}
}

// The default-on switch enables control on demand. Never raise the pill,
// sample windows, or prompt for permissions at sign-in or on a passive prime.
func (a *App) ensureControl(ctx context.Context) bool {
	ready := make(chan bool, 1)
	mygo.RunOnMain(func() {
		s := a.store
		if ctx.Err() != nil || s == nil || !s.ComputerEnabled {
			ready <- false
			return
		}
		if !s.ComputerActive {
			a.startComputer(false)
		}
		ready <- s.ComputerActive
	})
	select {
	case ok := <-ready:
		return ok && ctx.Err() == nil
	case <-ctx.Done():
		return false
	}
}
