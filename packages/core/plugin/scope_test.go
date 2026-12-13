package plugin

import (
	"errors"
	"sync"
	"testing"
	"time"

	"orb.local/core/domain"
)

func TestScopeDisposeOrder(t *testing.T) {
	var order []int
	scope := &Scope{}
	scope.Add(func() error { order = append(order, 1); return nil })
	scope.Add(func() error { order = append(order, 2); return errors.New("second") })
	scope.Add(func() error { order = append(order, 3); return errors.New("third") })
	err := scope.Dispose()
	if err == nil || !errors.Is(err, err) {
		t.Fatal(err)
	}
	if order[0] != 3 || order[1] != 2 || order[2] != 1 {
		t.Fatal(order)
	}
	if scope.Dispose() != nil {
		t.Fatal("second dispose")
	}
	ran := false
	scope.Add(func() error { ran = true; return nil })
	if !ran {
		t.Fatal("add after dispose should run now")
	}
}

func TestHostSwap(t *testing.T) {
	host := &Host{}
	var live *Scope
	if err := host.Swap("focus-timer", func(scope *Scope) error {
		live = scope
		scope.Add(func() error { return nil })
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	disposed := false
	live.Add(func() error { disposed = true; return nil })
	failed := false
	err := host.Swap("focus-timer", func(scope *Scope) error {
		scope.Add(func() error { failed = true; return nil })
		return errors.New("stage")
	})
	if err == nil || !stringsContains(err.Error(), "stage") {
		t.Fatal(err)
	}
	if !failed {
		t.Fatal("staged scope was not disposed")
	}
	if disposed {
		t.Fatal("live scope was disposed after a failed stage")
	}
	if err := host.Swap(domain.PluginID("focus-timer"), func(scope *Scope) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if !disposed {
		t.Fatal("old scope should dispose after a successful swap")
	}
	if err := host.Stop("focus-timer"); err != nil {
		t.Fatal(err)
	}
	if err := host.Stop("focus-timer"); err != nil {
		t.Fatal(err)
	}
}

func TestHostSwapDoesNotBlockOtherPlugins(t *testing.T) {
	host := &Host{}
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})
	go func() {
		_ = host.Swap("slow", func(*Scope) error {
			close(started)
			<-release
			return nil
		})
		close(done)
	}()
	<-started
	finished := make(chan struct{})
	go func() {
		_ = host.Swap("fast", func(*Scope) error { return nil })
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("a slow plugin blocked another plugin's stage")
	}
	close(release)
	<-done
}

func TestHostSwapRace(t *testing.T) {
	host := &Host{}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			id := domain.PluginID("p")
			if n%2 == 0 {
				_ = host.Swap(id, func(scope *Scope) error {
					scope.Add(func() error { return nil })
					return nil
				})
				return
			}
			_ = host.Stop(id)
		}(i)
	}
	wg.Wait()
	_ = host.Stop("p")
}

func stringsContains(s, part string) bool {
	return len(s) >= len(part) && (s == part || len(part) == 0 || containsString(s, part))
}

func containsString(s, part string) bool {
	for i := 0; i+len(part) <= len(s); i++ {
		if s[i:i+len(part)] == part {
			return true
		}
	}
	return false
}
