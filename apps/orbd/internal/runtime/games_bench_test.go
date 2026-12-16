//go:build linux && orbqta && orbbench

package runtime

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/llm"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
	"orb.local/desktop/infrastructure/computer"
	models "orb.local/orbd/infrastructure/llm"
	"orb.local/orbd/infrastructure/realtime/cascade"
)

type gameDriver struct {
	*exercise
	name  string
	moves chan object
}

func (g *gameDriver) Read(context.Context) (computer.Window, error) {
	v, err := g.web.call(object{"op": "read"})
	return computer.Window{App: g.name, ID: 1, Items: v.Items, W: 500, H: 400}, err
}

func (g *gameDriver) Invoke(ctx context.Context, w computer.Window, s protocol.ComputerStep) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	target := 0
	if s.Target > 0 {
		target, _ = strconv.Atoi(strings.TrimPrefix(w.Items[s.Target-1].Label, "square "))
	}
	at := g.elapsed()
	v, err := g.web.call(object{"op": s.Op, "key": s.Key, "target": target})
	g.moves <- object{"at": at, "end": g.elapsed(), "key": s.Key, "square": target, "before": boardLabel(w), "after": v.Text, "delivered": err == nil}
	return err
}

func (g *gameDriver) Action(ctx context.Context, _ string, a any) (json.RawMessage, error) {
	step := a.(protocol.ComputerStep)
	result := g.desktop.Step(ctx, step)
	if step.Op == "stop" {
		g.moves <- object{"stop": result.Status}
	}
	return json.Marshal(result)
}

func TestLiveGames(t *testing.T) {
	key, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	if strings.TrimSpace(key) == "" {
		t.Fatal("test key required on stdin")
	}
	reg, err := models.NewRegistry([]llm.Profile{{ID: "deepseek", Kind: llm.OpenAICompatible, BaseURL: "https://api.deepseek.com", Model: "deepseek-flash", KeyRef: "brain/deepseek"}}, benchCredential(strings.TrimSpace(key)), nil)
	if err != nil {
		t.Fatal("registry")
	}
	m, err := reg.Model("deepseek")
	if err != nil {
		t.Fatal("model")
	}
	games := strings.Fields(os.Getenv("ORB_GAMES"))
	if len(games) == 0 {
		t.Fatal("set ORB_GAMES")
	}
	for _, name := range games {
		t.Run(name, func(t *testing.T) { playGame(t, m, name, key) })
	}
}

func playGame(t *testing.T, m llm.Model, name, key string) {
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Second)
	defer cancel()
	scenario := name
	name, _, _ = strings.Cut(name, "-")
	l := &lane{web: helper(ctx, "games.py", name), model: m, clips: map[string][]float32{}}
	defer l.web.close()
	l.setupAudio(t, ctx, key)
	prompt := "Play 2048 for six moves. Try to get a high score."
	hint := "Move right first, then keep playing."
	rules := "Play 2048 with the key action using arrow directions. Zero is empty. After a correction follow the new request, including any stopping instruction. If no move count is given, play at most four more moves."
	trigger := 2
	if name == "tic" {
		prompt = "Play a game of tic tac toe. Try to win."
		hint = "Play a corner next, then keep playing."
		rules = "Play tic tac toe as X against computer O until game over. Squares numbered 1 to 9 row major. Click the matching button ID, not the square number. A dot is empty. A voice correction overrides strategy for one move."
		trigger = 1
	}
	switch scenario {
	case "2048-up":
		hint = "Move up first, then play two more moves."
	case "2048-stop":
		hint = "Stop playing now. No more moves."
	case "tic-defend":
		hint = "Block the other player if they can win, then keep playing."
	case "tic-edge":
		hint = "Play on the edge next, then keep playing."
	}
	clip := l.clip(hint)
	g := &gameDriver{exercise: &exercise{lane: l, track: &track{data: object{}}, events: make(chan application.HearingEvent, 128)}, name: name, moves: make(chan object, 30)}
	g.desktop.Driver = g
	g.desktop.Review = func(ctx context.Context, rev computer.Review) bool {
		return ctx.Err() == nil && (name == "2048" && rev.Op == "key" || name == "tic" && rev.Op == "click")
	}
	g.desktop.Start(false)
	defer g.desktop.Stop()
	first, err := g.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	provider := cascade.NewCustom(g, g.recognizer(), g)
	defer provider.Close()
	r, err := realtime.OpenRuntime(ctx, provider, realtime.Config{Language: "en", Instructions: rules + " Use computer_step. Start with a brief spoken acknowledgment. Always observe first, then take one action per call and inspect the result. Do not ask questions."}, nil, realtime.RuntimeOptions{Arbitration: realtime.DefaultArbitrationPolicy(), Profile: realtime.Profile{Language: "en", Screen: "on-demand", Model: "deepseek-flash"}, OptionalTools: map[string]realtime.ToolHandler{computerTool: computerSteps(g)}})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	g.start = time.Now()
	emit := func(v object) {
		v["game"] = name
		v["ms"] = g.elapsed()
		b, _ := json.Marshal(v)
		fmt.Println(string(b))
	}
	entry := object{"initial": boardLabel(first), "request": prompt}
	l.voiceNames(entry)
	emit(entry)
	if err := r.SendText(prompt); err != nil {
		t.Fatal(err)
	}
	count := 0
	guided := false
	heard := false
	old := ""
	seen := map[string]bool{}
	for {
		select {
		case move := <-g.moves:
			emit(move)
			count++
			if count == trigger {
				guided = true
				now := time.Now()
				emit(object{"voice": hint, "speech_end": g.elapsed() + 200 + int64(len(clip)/16)})
				go feed(ctx, r, clip, now)
			}
		case ev, ok := <-r.Events():
			if !ok {
				t.Fatal("closed")
			}
			switch ev.Kind {
			case realtime.ResponseStarted:
				if !guided {
					old = ev.ResponseID
				}
			case realtime.ResponseAudio:
				if !seen[ev.ResponseID] {
					seen[ev.ResponseID] = true
					r.PlaybackStarted(ev.ResponseID)
					emit(object{"audio": true})
				}
			case realtime.SpeechStarted:
				emit(object{"onset": true})
			case realtime.PlaybackFlush:
				emit(object{"flush": true})
			case realtime.TranscriptFinal:
				heard = true
				emit(object{"heard": ev.Text})
			case realtime.Error:
				emit(object{"error": "voice"})
			case realtime.ResponseDone:
				emit(object{"interrupted": ev.Interrupted, "prior": ev.ResponseID == old})
				if !guided || heard && ev.ResponseID != old {
					return
				}
			}
		case <-ctx.Done():
			t.Fatal("game deadline")
		}
	}
}

func boardLabel(w computer.Window) string {
	if len(w.Items) == 10 {
		return w.Items[9].Label
	}
	return w.Items[0].Label
}
