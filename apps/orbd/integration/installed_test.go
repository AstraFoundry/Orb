//go:build darwin && cgo

// Package integration tests a packaged daemon in a fresh profile. Unlike an
// in-process provider test, the driver imports neither Cascade nor the server.
package integration

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/ink"
	"orb.local/core/llm"
	"orb.local/core/protocol"
	"orb.local/desktop/infrastructure/computer"
	"orb.local/desktop/infrastructure/orbclient"
	"orb.local/orbd/infrastructure/brain"
)

// Port the display-only gate from display_session_darwin_test.go. The
// installed process can never read a real window or send device input here.
type canvas struct {
	device *duplex
	board  computer.DisplayBoard
	mu     sync.Mutex
	frames []ink.Scene
	events []string
}

func (c *canvas) action(ctx context.Context, a protocol.Action) (any, error) {
	// The live audio session warms its window cache before it has an
	// instruction. Match a desktop with no active window lease. Neither
	// prefetch request supplies a picture or authorizes a command.
	switch a.Name {
	case protocol.ActionWarmWindow:
		return struct{}{}, nil
	case protocol.ActionComputerFrame:
		return protocol.ScreenSnapshot{}, nil
	}
	if a.Name == protocol.ActionDiscardInk {
		var req protocol.WindowPreview
		if err := json.Unmarshal(a.Args, &req); err != nil {
			return nil, err
		}
		c.board.Discard(req.Frame)
		return struct{}{}, nil
	}
	var step protocol.ComputerStep
	valid := a.Name == protocol.ActionComputer && json.Unmarshal(a.Args, &step) == nil
	// Match Session.Step on a host with no active control lease. A safety
	// pause is not a desktop command, but still fails an unexpected turn.
	if valid && step == (protocol.ComputerStep{Op: protocol.PauseComputer}) {
		c.mu.Lock()
		c.events = append(c.events, "safety_pause")
		c.mu.Unlock()
		return computer.Result{Status: "inactive"}, nil
	}
	if !valid || (step.Op != protocol.DisplayBegin && step.Op != protocol.DisplayInk && step.Op != protocol.DisplayClear) {
		c.mu.Lock()
		c.events = append(c.events, "refused")
		c.mu.Unlock()
		return nil, errors.New("only offscreen drawing is allowed")
	}
	r := c.board.Step(ctx, step)
	c.mu.Lock()
	code, _, _ := strings.Cut(r.Status, ":")
	c.events = append(c.events, code)
	c.mu.Unlock()
	return r, nil
}

func (c *canvas) collect() ([]ink.Scene, []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	frames, events := c.frames, c.events
	c.frames, c.events = nil, nil
	return frames, events
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func save(t *testing.T, path string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	check(t, err)
	check(t, os.WriteFile(path, b, 0600))
}

func wait(t *testing.T, limit time.Duration, stage string, ready func() bool) {
	t.Helper()
	until := time.Now().Add(limit)
	for time.Now().Before(until) {
		if ready() {
			return
		}
		time.Sleep(40 * time.Millisecond)
	}
	t.Fatalf("%s timed out", stage)
}

func TestInstalled(t *testing.T) {
	installedTrials(t, append(scenarios, memoryCase))
}

func installedTrials(t *testing.T, cases []scenario) {
	packagedTrials(t, cases, nil)
}

func packagedTrials(t *testing.T, cases []scenario, exercise func(*testing.T, scenario, string, string, string)) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_INSTALLED_IT") != "1" {
		t.Skip("opt-in packaged daemon trial")
	}
	out := os.Getenv("ORB_TRIAL_OUTPUT")
	if !filepath.IsAbs(out) {
		t.Fatal("ORB_TRIAL_OUTPUT must be an absolute, private output directory")
	}
	check(t, os.MkdirAll(out, 0700))
	exe := os.Getenv("ORB_TRIAL_DAEMON")
	if exe == "" {
		exe = "/Applications/Orb.app/Contents/Resources/orbd"
	}
	if !filepath.IsAbs(exe) || !protocol.Packaged(exe) {
		t.Fatal("expected an absolute packaged daemon path")
	}
	raw, err := os.ReadFile(exe)
	check(t, err)
	sum := fmt.Sprintf("%x", sha256.Sum256(raw))
	actor, err := trialActor()
	check(t, err)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			out, err := os.MkdirTemp(out, tc.name+"-")
			check(t, err)
			t.Logf("daemon=%s sha256=%s evidence=%s", exe, sum, out)
			save(t, filepath.Join(out, "build.json"), map[string]any{
				"binary": exe, "sha256": sum, "actor": actor.Model, "profile": actor.ID, "explicit_effort": actor.SendReasoningEffort, "tool_choice_capability": actor.SupportsToolChoice, "scenario": tc.name, "speech": tc.audio, "start": time.Now(),
			})
			defer func() {
				save(t, filepath.Join(out, "result.json"), map[string]any{"machine_checks_passed": !t.Failed(), "expected_turns": len(tc.turns), "semantic_review": "required", "end": time.Now()})
			}()
			dir := t.TempDir()
			if exercise != nil {
				exercise(t, tc, dir, out, exe)
			} else if tc.name == memoryCase.name {
				checkMemory(t, tc, dir, out, exe)
			} else if tc.name == relay.name {
				checkCheckpoint(t, tc, dir, out, exe)
			} else if tc.name == archive.name {
				checkArchive(t, tc, dir, out, exe)
			} else if tc.name == recallCase.name {
				checkRecall(t, tc, dir, out, exe)
			} else {
				session(t, tc, dir, out, exe, func(client *orbclient.Client, c *canvas) {
					trial(t, tc, out, client, c)
				})
				if tc.name == depotCase.name {
					checkDepotMemory(t, out)
				}
			}
		})
	}
}

func session(t *testing.T, tc scenario, dir, out, exe string, exercise func(*orbclient.Client, *canvas)) {
	sessionWithHost(t, tc, dir, out, exe, nil, exercise)
}

func sessionWithHost(t *testing.T, tc scenario, dir, out, exe string, action func(context.Context, protocol.Action) (any, error), exercise func(*orbclient.Client, *canvas)) {
	profile, err := trialActor()
	check(t, err)
	defer observeTrial(t, &profile, out)()
	check(t, brain.WriteProfiles(dir, []llm.Profile{profile}))
	cmd := exec.Command(exe, "-data-dir", dir)
	cmd.Dir = dir
	// Use only Keychain references in the isolated daemon. Do not inherit
	// developer model overrides, unrelated tokens or user-supplied recordings.
	cmd.Env = []string{"HOME=" + os.Getenv("HOME"), "PATH=/usr/bin:/bin:/usr/sbin:/sbin", "ORB_DATA_DIR=" + dir, "ORB_IT=1", "TMPDIR=" + os.TempDir()}
	c := new(canvas)
	if tc.audio {
		c.device = microphone(t, dir, tc)
		check(t, os.Mkdir(filepath.Join(dir, "models"), 0700))
		vad, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), "Library/Application Support/Orb/models/silero_vad.onnx"))
		check(t, err)
		check(t, os.WriteFile(filepath.Join(dir, "models/silero_vad.onnx"), vad, 0600))
		switch os.Getenv("ORB_TRIAL_SPEECH") {
		case "", "deepseek":
			cmd.Env = append(cmd.Env, "ORB_SPEECH_PROVIDER=deepseek")
		case "local":
			for _, pair := range [][2]string{{"Arion", "qwen3-asr-1.7b-gguf-q8"}, {"Orb", "qwen3-tts-0.6b-gguf-q8"}} {
				src := filepath.Join(os.Getenv("HOME"), "Library/Application Support", pair[0], "models", pair[1])
				_, err := os.Stat(src)
				check(t, err)
				check(t, os.Symlink(src, filepath.Join(dir, "models", pair[1])))
			}
		default:
			t.Fatal("unsupported trial speech source")
		}
	}
	check(t, cmd.Start())
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	defer func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("daemon exit: %v", err)
			}
		case <-time.After(10 * time.Second):
			_ = cmd.Process.Kill()
			<-done
			t.Error("daemon shutdown timed out")
		}
		// Only synthetic trial data and the sanitized runtime trace survive.
		if trace, err := os.ReadFile(filepath.Join(dir, "computer.jsonl")); err == nil {
			check(t, os.WriteFile(filepath.Join(out, "computer.jsonl"), trace, 0600))
		} else {
			t.Error("missing runtime trace")
		}
	}()
	wait(t, 25*time.Second, "endpoint", func() bool {
		endpoint, err := protocol.ReadEndpoint(dir)
		if err != nil {
			return false
		}
		expected, err := protocol.ReadBuild(exe, endpoint.Build.Version)
		check(t, err)
		if endpoint.PID != cmd.Process.Pid || endpoint.Build != expected {
			t.Fatal("endpoint process or build mismatch")
		}
		return true
	})
	c.board.Current = func(context.Context) (computer.Display, error) { return computer.Display{ID: 1, W: 1600, H: 1000}, nil }
	c.board.Revision = func() uint64 { return 1 }
	c.board.Paint = func(_ context.Context, _ computer.Display, s ink.Scene, _ uint64) error {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.frames = append(c.frames, s)
		return nil
	}
	opts := orbclient.Options{Dir: dir, Action: c.action}
	if action != nil {
		opts.Action = action
	}
	if tc.audio {
		opts.NewAudio = func() application.AudioDuplex { return c.device }
	}
	client := orbclient.New(opts)
	defer client.Disconnect()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	check(t, client.WaitReady(ctx))
	check(t, client.UpdateSettings(func(s *application.Settings) {
		s.Workspace = dir
		s.Language = tc.lang
		s.Realtime = "cascade"
		s.Visual = "live"
		s.Proactivity = application.Quiet
		if tc.audio && os.Getenv("ORB_TRIAL_SPEECH") == "local" {
			s.ASRSource, s.ASRModel = "local:qwen3-asr-1.7b", "qwen3-asr-1.7b"
			s.TTSSource, s.TTSModel = "local:qwen3-tts-0.6b", "qwen3-tts-0.6b"
		}
	}))
	wait(t, 8*time.Second, "profile", func() bool {
		s := client.Snapshot().Settings
		return s.Language == tc.lang && s.Visual == "live" && s.Realtime == "cascade" && s.BrainModel == profile.Model
	})
	s := client.Snapshot().Settings
	if tc.audio && os.Getenv("ORB_TRIAL_SPEECH") == "local" && (s.ASRSource != "local:qwen3-asr-1.7b" || s.TTSSource != "local:qwen3-tts-0.6b") {
		t.Fatal("local speech profile mismatch")
	}
	save(t, filepath.Join(out, "settings.json"), map[string]any{"language": s.Language, "visual": s.Visual, "profile": s.BrainProfile, "model": s.BrainModel, "realtime": s.Realtime, "speech": tc.audio, "asr": s.ASRSource, "tts": s.TTSSource})
	if tc.audio {
		client.Listen(true)
		defer client.Listen(false)
	}
	defer func() {
		var dialogue []map[string]any
		for _, turn := range client.Snapshot().Conversation {
			dialogue = append(dialogue, map[string]any{"at": turn.At, "speaker": turn.Speaker, "text": turn.Text, "spoken": turn.Spoken, "done": turn.Done, "interrupted": turn.Interrupted})
		}
		save(t, filepath.Join(out, "synthetic-dialogue.json"), dialogue)
	}()
	exercise(client, c)
}

func trial(t *testing.T, tc scenario, out string, client *orbclient.Client, c *canvas) {
	var prior ink.Scene
	for i, tr := range tc.turns {
		if !tc.audio {
			client.Say(tr.request)
		} else {
			select {
			case c.device.queue <- c.device.clips[i]:
			case <-time.After(2 * time.Second):
				t.Fatal("speech capture did not start")
			}
		}
		var input, answer domain.Turn
		wait(t, 38*time.Second, fmt.Sprintf("turn %d", i+1), func() bool {
			snap := client.Snapshot()
			if snap.Voice.Problem != "" {
				t.Fatalf("turn %d voice error, phase %s", i+1, snap.Voice.Phase)
			}
			turns := snap.Conversation
			if len(turns) < 2*i+2 {
				return false
			}
			input, answer = turns[2*i], turns[2*i+1]
			return answer.Done
		})
		var delivery error
		samples := 0
		if tc.audio {
			samples = c.device.received()
			if samples == 0 || c.device.Playing() {
				delivery = errors.New("missing or incomplete playback")
			}
		}
		frames, events := c.collect()
		after := prior
		if len(frames) > 0 {
			after = frames[len(frames)-1]
		}
		var err error
		switch {
		case strings.HasPrefix(tr.effect, "geometry_"):
			err = checkGeometryTransfer(tc.name, i+1, tr.effect, prior, after, frames, events)
		case strings.HasPrefix(tr.effect, "permission_"):
			err = checkPermissionTransfer(tc.name, i+1, tr.effect, prior, after, frames, events)
		case strings.HasPrefix(tr.effect, "transfer_"):
			err = checkSpatialTransfer(tr.effect, prior, after, frames, events)
		case strings.HasPrefix(tr.effect, "scene_"):
			err = checkSceneActivity(tc.name, tr.effect, prior, after, frames, events)
		case tc.name == overlayTransfer.name:
			err = checkOverlayTransfer(tr.effect, prior, after, frames, events)
		case strings.HasPrefix(tr.effect, "tray_"), strings.HasPrefix(tr.effect, "swatch_"):
			err = checkCollection(tr.effect, prior, after, frames, events)
		case strings.HasPrefix(tr.effect, "palette_"):
			err = checkTransferPaint(tc, i+1, prior, after, frames, events)
		case strings.HasPrefix(tr.effect, "pieces_"):
			err = checkPiecePaint(tr.effect, prior, after, frames, events)
		default:
			var stateErr error
			if tc.name == printLine.name || tc.name == aquarium.name {
				stateErr = checkLineFrame(tc, i+1, after, answer.Text)
			} else {
				stateErr = checkPosition(tc.name, i+1, tr.effect, prior, after)
			}
			err = errors.Join(assess(tr.effect, prior, after, frames, events), stateErr)
		}
		if input.Speaker != domain.SpeakerUser || answer.Speaker != domain.SpeakerOrb || input.Typed == tc.audio || answer.Interrupted || answer.Text == "" || (!tc.audio && input.Text != tr.request) || (tc.audio && answer.Spoken == 0) {
			delivery = errors.Join(delivery, errors.New("missing or interrupted input/output pair"))
		}
		var incomplete string
		if delivery != nil {
			incomplete = delivery.Error()
			t.Errorf("turn %d: %v", i+1, delivery)
		}
		t.Logf("turn=%d want=%s paints=%d layers=%d input=%q response=%q", i+1, tr.effect, len(frames), len(after.Marks), input.Text, answer.Text)
		var failure string
		if err != nil {
			failure = err.Error()
			t.Errorf("turn %d: %v", i+1, err)
		}
		marks := append([]ink.Stroke(nil), after.Marks...)
		for j := range marks {
			marks[j].ID = ""
		}
		save(t, filepath.Join(out, fmt.Sprintf("turn-%02d.json", i+1)), map[string]any{
			"request": tr.request, "input": input.Text, "expected": tr.effect, "response": answer.Text,
			"interrupted": answer.Interrupted, "spoken": answer.Spoken, "pcm_samples": samples,
			"events": events, "paint_count": len(frames), "final": marks, "geometry_error": failure, "delivery_error": incomplete,
		})
		prior = after
	}
}

func TestInactiveTrialHostOnlyAcceptsBarePause(t *testing.T) {
	c := new(canvas)
	for _, step := range []protocol.ComputerStep{{Op: protocol.PauseComputer}, {Op: protocol.PauseComputer, VisibleText: "unexpected"}, {Op: "observe"}} {
		raw, err := json.Marshal(step)
		check(t, err)
		got, err := c.action(t.Context(), protocol.Action{Name: protocol.ActionComputer, Args: raw})
		frames, ops := c.collect()
		if len(frames) != 0 || len(ops) != 1 || assess("still", ink.Scene{}, ink.Scene{}, frames, ops) == nil {
			t.Fatal("unexpected host event counted as success", ops)
		}
		if step == (protocol.ComputerStep{Op: protocol.PauseComputer}) {
			if err != nil || got.(computer.Result).Status != "inactive" || ops[0] != "safety_pause" {
				t.Fatal(got, err, ops)
			}
		} else if err == nil || ops[0] != "refused" {
			t.Fatal("unexpected dispatch", got, ops)
		}
	}
}
