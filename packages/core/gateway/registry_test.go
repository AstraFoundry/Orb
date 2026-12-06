package gateway

import (
	"context"
	"sync"
	"testing"
	"time"
)

type fakePort struct {
	desc   Descriptor
	health func(context.Context) Descriptor
	events Events
	closed bool
}

func (f *fakePort) Describe() Descriptor        { return f.desc }
func (f *fakePort) Start(context.Context) error { return nil }
func (f *fakePort) Health(ctx context.Context) Descriptor {
	if f.health != nil {
		return f.health(ctx)
	}
	return f.desc
}
func (f *fakePort) Submit(context.Context, Work) (Outcome, error) {
	return Outcome{}, ErrUnsupported
}
func (f *fakePort) Update(context.Context, string, string) error { return ErrUnsupported }
func (f *fakePort) Cancel(context.Context, string) error         { return nil }
func (f *fakePort) RespondAuthorization(context.Context, string, string, string) error {
	return ErrUnsupported
}
func (f *fakePort) RespondInput(context.Context, string, string, string) error {
	return ErrUnsupported
}
func (f *fakePort) Sessions(context.Context) ([]SessionInfo, error) { return nil, nil }
func (f *fakePort) Subscribe(fn func(Event)) func()                 { return f.events.Subscribe(fn) }
func (f *fakePort) Close() error {
	f.closed = true
	return nil
}

func TestRegistryProbeKeepsFailedPorts(t *testing.T) {
	ready := &fakePort{desc: Descriptor{ID: "codex", Name: "Codex", Availability: Ready}}
	hold := make(chan struct{})
	slow := &fakePort{desc: Descriptor{ID: "claude", Name: "Claude"}}
	slow.health = func(context.Context) Descriptor {
		<-hold
		return Descriptor{ID: "claude", Availability: Broken, Problem: "The agent did not start."}
	}
	registry, err := NewRegistry(ready, slow)
	if err != nil {
		t.Fatal(err)
	}
	probeDone := make(chan []Descriptor)
	go func() { probeDone <- registry.Probe(context.Background()) }()
	deadline := time.Now().Add(time.Second)
	for {
		agents := registry.Agents()
		if len(agents) == 2 && agents[0].ID == "claude" && agents[0].Availability == Probing {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("agents during probe = %+v", registry.Agents())
		}
		time.Sleep(time.Millisecond)
	}
	close(hold)
	agents := <-probeDone
	if agents[0].Availability != Broken || agents[1].ID != "codex" || agents[1].Availability != Ready {
		t.Fatalf("probed = %+v", agents)
	}
	if _, ok := registry.Port("claude"); !ok {
		t.Fatal("failed probe removed the port")
	}

	got := make(chan Event, 1)
	registry.Subscribe(func(event Event) { got <- event })
	ready.events.Publish(Event{Kind: EvText, Text: "hello"})
	select {
	case event := <-got:
		if event.Agent != "codex" || event.Text != "hello" {
			t.Fatalf("event = %+v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("event was not forwarded")
	}
	if err := registry.Close(); err != nil {
		t.Fatal(err)
	}
	if !ready.closed || !slow.closed {
		t.Fatal("ports were not closed")
	}
	if err := registry.Mount(&fakePort{desc: Descriptor{ID: "new"}}); err != ErrClosed {
		t.Fatalf("mount after close = %v", err)
	}
}

func TestRegistryRejectsDuplicateMounts(t *testing.T) {
	if _, err := NewRegistry(&fakePort{desc: Descriptor{}}); err == nil {
		t.Fatal("empty id was mounted")
	}
	first := &fakePort{desc: Descriptor{ID: "codex"}}
	registry, err := NewRegistry(first)
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Mount(&fakePort{desc: Descriptor{ID: "codex"}}); err == nil {
		t.Fatal("duplicate id was mounted")
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		registry.Probe(context.Background())
	}()
	wg.Wait()
	_ = registry.Close()
}

func TestRegistryProbeEachReportsBeforeSlowAgents(t *testing.T) {
	ready := &fakePort{desc: Descriptor{ID: "codex", Availability: Ready}}
	hold := make(chan struct{})
	var calls sync.WaitGroup
	calls.Add(2) // the first probe and its retry
	slow := &fakePort{desc: Descriptor{ID: "qwen"}}
	slow.health = func(context.Context) Descriptor {
		calls.Done()
		<-hold
		return Descriptor{Availability: Broken}
	}
	registry, err := NewRegistry(ready, slow)
	if err != nil {
		t.Fatal(err)
	}
	reported := make(chan Descriptor, 2)
	done := make(chan struct{})
	go func() {
		registry.ProbeEach(context.Background(), func(d Descriptor) { reported <- d })
		close(done)
	}()
	select {
	case d := <-reported:
		if d.ID != "codex" || d.Availability != Ready {
			t.Fatalf("first report = %+v", d)
		}
	case <-time.After(time.Second):
		t.Fatal("the ready agent waited for the slow one")
	}
	hold <- struct{}{}
	hold <- struct{}{}
	calls.Wait()
	<-done
	if d := <-reported; d.ID != "qwen" || d.Availability != Broken {
		t.Fatalf("slow report = %+v", d)
	}
}
