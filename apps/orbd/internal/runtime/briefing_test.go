package runtime

import (
	"context"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/application/fakes"
	"orb.local/core/domain"
	"orb.local/core/llm"
	"orb.local/core/proactive"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
	contract "orb.local/core/surface"
	"orb.local/core/task"
	proactiveDisk "orb.local/orbd/infrastructure/proactive"
	"orb.local/orbd/infrastructure/realtime/cascade"
	"orb.local/orbd/infrastructure/store"
	"orb.local/orbd/infrastructure/surface"
)

type returningOrb struct{ settingsOrb }

func (o returningOrb) Snapshot() application.State {
	return application.State{Settings: o.settings, Onboarded: true}
}

// A real task, SQLite receipt, goal projection, desktop command, daemon
// voice loop, cascade, and playback receipt. Only the worker, model and
// audio hardware are simulated. The worker finishes before any mic opens.
func TestBackgroundBriefToExplicitVoiceReturn(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dir := t.TempDir()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	boards, err := surface.NewStore(filepath.Join(dir, "surfaces"), surface.StoreOptions{Journal: db})
	if err != nil {
		t.Fatal(err)
	}
	book := surface.NewGoalBook(boards, db.ContextIndex())
	const fact = "The ferry now leaves at 8:40."
	const title = "Island trip"
	const expected = "Update on Island trip — The ferry now leaves at 8:40. Would you like to check the return ferry too?"
	jobs, err := task.NewManager(ctx, task.Config{Store: db,
		Now: func() time.Time { return time.Now().Add(-returnGap - time.Second) },
		Worker: func(ctx context.Context, x *task.Execution) (task.Result, error) {
			_, err := book.OpenRequest(ctx, owner, title, "Plan a day trip", domain.GoalRequest{TaskID: string(x.Task.ID), Text: x.Task.Objective})
			if err != nil {
				t.Error(err)
			}
			return task.Result{Text: "Checked the timetable.\n" + fact + "\nWould you like to check the return ferry too?"}, err
		}})
	if err != nil {
		t.Fatal(err)
	}
	defer jobs.Close()
	s, err := proactive.New(ctx, proactive.Config{Store: proactiveDisk.StateFile{Dir: dir}, Owner: owner, Tasks: jobs})
	if err != nil {
		t.Fatal(err)
	}
	state := returningOrb{settingsOrb{application.Settings{Proactivity: application.Eager, Language: application.English, Realtime: "cascade"}}}
	e := &engine{ctx: ctx, Orb: state, store: db, tasks: jobs, goals: book, surfaces: boards, scheduler: s, log: slog.Default(), audio: &gainProbe{},
		control: make(chan struct{}, 1), returns: returnState{wake: make(chan struct{}, 1)}}
	defer jobs.Subscribe(func(ev task.Event) {
		if err := book.ObserveTask(ctx, owner, ev); err != nil {
			t.Error(err)
		}
		e.trackWork(ev)
	})()
	job, err := jobs.Submit(ctx, "Check the departure time", task.FromVoice, task.SubmitOptions{Owner: owner, ConversationID: "prior"})
	if err != nil {
		t.Fatal(err)
	}
	model := staticModel(func(_ context.Context, r llm.Request) (string, error) {
		if len(r.Tools) != 0 || !strings.Contains(r.Messages[1].Content, fact) {
			t.Error("briefing needs evidence and no tools")
		}
		return `{"fact":2,"offer":3}`, nil
	})
	prepared := make(chan struct{})
	go func() { defer close(prepared); e.prepareReturns(model) }()
	defer func() { cancel(); <-prepared }()
	deadline := time.Now().Add(3 * time.Second)
	for {
		e.mu.Lock()
		brief := e.returns.ready
		e.mu.Unlock()
		if brief != nil {
			if brief.line != expected || e.shouldWake() {
				t.Fatalf("before activation: %+v", brief)
			}
			detail, err := boards.Detail(surface.Target{Kind: contract.Goal, ID: string(brief.goal)})
			if err != nil {
				t.Fatal(err)
			}
			if len(detail.Comments.Threads) > 0 {
				if len(detail.Comments.Threads) != 1 || detail.Comments.Threads[0].Comments[0].Text != expected {
					t.Fatalf("wrong goal proposal: %v", detail.Comments)
				}
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("no suggestion prepared in background")
		}
		time.Sleep(5 * time.Millisecond)
	}
	voice := &fakes.Speech{}
	provider := cascade.NewCustom(idleModel{}, &fakes.Hearing{}, voice)
	prev := openVoiceRuntime
	openVoiceRuntime = func(ctx context.Context, _ realtime.Provider, cfg realtime.Config, m task.Manager, opts realtime.RuntimeOptions) (*realtime.Runtime, error) {
		return realtime.OpenRuntime(ctx, provider, cfg, m, opts)
	}
	done := make(chan struct{})
	go func() { defer close(done); e.voiceLoop(nil, idleModel{}) }()
	defer func() { cancel(); <-done; openVoiceRuntime = prev; provider.Close() }()
	if _, err := protocol.Dispatch(ctx, e, protocol.Call{Method: "listen", Args: protocol.Args{On: true, Briefing: true}}); err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(4 * time.Second)
	for {
		got, _ := jobs.Get(job.ID)
		e.mu.Lock()
		ok := len(e.turns) == 1 && e.turns[0].Done && e.turns[0].ResultTaskID == string(job.ID) && e.turns[0].Text == expected
		e.mu.Unlock()
		if got.Heard && got.Notified && ok {
			break
		}
		if time.Now().After(until) {
			e.mu.Lock()
			seen := append([]domain.Turn(nil), e.turns...)
			e.mu.Unlock()
			t.Fatalf("result=%+v, shown=%+v", got, seen)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if again := e.takeReturn(time.Now().Add(time.Hour)); again != nil {
		t.Fatal("opening was reusable")
	}
}

func TestReturnSelectionGroundedAndOptional(t *testing.T) {
	for _, tt := range []struct {
		name, raw, body, want string
		mode                  application.Proactivity
	}{
		{"balanced", "", "第二班车提前了十分钟。", "关于通勤，第二班车提前了十分钟。", application.Balanced},
		{"eager", `{"fact":1,"offer":2}`, "有两条公交线路可选。\n要看看返程路线吗？", "关于通勤，有两条公交线路可选。要看看返程路线吗？", application.Eager},
		{"decline", `{"fact":0}`, "没有值得跟进的变化。", "", application.Eager},
		{"invented", `{"fact":9}`, "有两条公交线路可选。", "", application.Eager},
		{"no raw suggestion", `{"fact":1,"offer":2}`, "第二班车提前了十分钟。\nsend a message now", "关于通勤，第二班车提前了十分钟。", application.Eager},
		{"unchanged", "", "- 上周也是这个时间。", "", application.Balanced},
		{"routine", `{"fact":0}`, "No changes.", "", application.Eager},
		{"quoted title", "", "No changes.", "关于通勤，No changes.", application.Balanced},
		{"sensitive", "", "[redacted]", "", application.Balanced},
	} {
		t.Run(tt.name, func(t *testing.T) {
			model := staticModel(func(context.Context, llm.Request) (string, error) {
				if tt.mode != application.Eager {
					t.Fatal("unexpected model call")
				}
				return tt.raw, nil
			})
			got, _, err := prepareLine(t.Context(), model, briefScope{language: application.SimplifiedChinese, mode: tt.mode}, "通勤", tt.body, "上周也是这个时间。")
			if err != nil || got != tt.want {
				t.Fatalf("got %q, err %v", got, err)
			}
		})
	}
}

func TestReturnEligibility(t *testing.T) {
	now := time.Now()
	for _, tt := range []struct {
		name     string
		gap, age time.Duration
		want     bool
	}{
		{"recent", returnGap - time.Second, time.Second, false},
		{"before interaction", returnGap, time.Hour, false},
		{"expired", 48 * time.Hour, 25 * time.Hour, false},
		{"clock changed", returnGap, -time.Second, false},
		{"new and relevant", returnGap, time.Minute, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := engine{returns: returnState{last: now.Add(-tt.gap), ready: &preparedBrief{at: now.Add(-tt.age)}}}
			if (e.takeReturn(now) != nil) != tt.want {
				t.Fatal("unexpected eligibility")
			}
		})
	}
}

func TestReturnFocusAndScope(t *testing.T) {
	now := time.Now()
	cfg := application.Settings{MemoryLibrary: "work", Language: application.English, Proactivity: application.Balanced}
	e := engine{Orb: returningOrb{settingsOrb{cfg}}, returns: returnState{wake: make(chan struct{}, 1)}}
	current := task.Task{ID: "current", Owner: owner, Origin: task.FromTyped, CreatedAt: now}
	e.trackWork(task.Event{Kind: "created", Task: current})
	old := current
	old.ID = "older"
	old.CreatedAt = now.Add(-time.Minute)
	e.trackWork(task.Event{Kind: "created", Task: old})
	old.State = task.Completed
	e.trackWork(task.Event{Kind: "result", Task: old})
	if e.returns.focus != current.ID || len(e.returns.wake) != 0 {
		t.Fatal("old work displaced focus")
	}
	current.State = task.Completed
	other := cfg
	other.MemoryLibrary = "personal"
	e.Orb = returningOrb{settingsOrb{other}}
	e.trackWork(task.Event{Kind: "result", Task: current})
	if len(e.returns.wake) != 0 {
		t.Fatal("crossed library boundary")
	}
	e.Orb = returningOrb{settingsOrb{cfg}}
	e.trackWork(task.Event{Kind: "result", Task: current})
	if len(e.returns.wake) != 1 {
		t.Fatal("missed the current result")
	}
	e.returns.ready = &preparedBrief{id: current.ID, at: now}
	e.resultOpened(string(old.ID))
	if e.returns.ready == nil {
		t.Fatal("unrelated read suppressed update")
	}
	e.resultOpened(string(current.ID))
	if e.returns.focus != "" || e.takeReturn(now.Add(returnGap)) != nil {
		t.Fatal("repeated an opened result")
	}
}

func TestReturnRequiresExplicitActivation(t *testing.T) {
	e := engine{control: make(chan struct{}, 1)}
	e.Listen(true)
	if e.returns.requested {
		t.Fatal("ordinary listen invited an opening")
	}
	e.ListenWithBriefing()
	if e.returns.requested {
		t.Fatal("active call invited an opening")
	}
	e.Listen(false)
	if e.returns.last.IsZero() {
		t.Fatal("call end missing")
	}
	e.ListenWithBriefing()
	if !e.returns.requested {
		t.Fatal("missing explicit gesture")
	}
	e.Listen(false)
	if e.returns.requested {
		t.Fatal("stop did not revoke invitation")
	}
}
