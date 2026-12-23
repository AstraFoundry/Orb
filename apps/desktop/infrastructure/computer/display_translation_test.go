package computer

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"orb.local/core/ink"
	"orb.local/core/inputgate"
	"orb.local/core/protocol"
)

func TestDisplayTranslation(t *testing.T) {
	const start = "red!:100,100 200,100 150,200 100,100 | blue@2602:600,100 690,190"
	const end = "red!:500,700 600,700 550,800 500,700 | blue@2602:600,100 690,190"
	for _, mode := range []string{"commit", "cancel", "dismiss", "reject", "hold"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := Display{ID: 1, W: 1600, H: 1000}
				epoch := uint64(1)
				b := DisplayBoard{screen: d, epoch: epoch, Current: func(context.Context) (Display, error) { return d, nil }, Revision: func() uint64 { return epoch }}
				for _, u := range []ink.Update{
					{ID: "group", Phase: "ready", Tool: "pen", Path: start},
					{ID: "label", Phase: "ready", Tool: "text", Text: "Plan", Path: "25,50"},
					{ID: "mistake", Phase: "ready", Tool: "pen", Path: "red!:500,700 600,700 550,800 500,700"},
				} {
					var err error
					b.scene, _, err = b.scene.Apply(u)
					if err != nil {
						t.Fatal(err)
					}
					b.keys = append(b.keys, u.ID)
				}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				var frames []ink.Scene
				var holds int
				ctx = inputgate.With(ctx, func(context.Context) (bool, error) {
					if mode == "hold" && len(frames) == 2 && holds < 2 {
						holds++
						time.Sleep(time.Second)
						return true, nil
					}
					return false, nil
				})
				b.Paint = func(_ context.Context, _ Display, s ink.Scene, _ uint64) error {
					frames = append(frames, s)
					if len(frames) == 2 {
						switch mode {
						case "cancel":
							cancel()
						case "dismiss":
							epoch++
						}
					}
					return nil
				}
				frame := b.Step(ctx, step{Op: protocol.DisplayBegin}).Frame
				original := b.scene
				keys := slices.Clone(b.keys)
				send := func(prior, retire, path string) Result {
					return b.Step(ctx, step{Op: protocol.DisplayInk, Frame: frame, PriorInk: prior, RetireInk: retire, TranslateInk: true, Ink: &ink.Update{
						ID: "moved", Phase: "ready", Tool: "pen", Path: path, Replace: prior != "",
					}})
				}
				if mode == "reject" {
					for _, bad := range [][3]string{
						{"group", "label", end}, {"group", "group", end}, {"group", "stale", end},
						{"", "mistake", end}, {"group", "mistake", start}, {"group", "mistake", "blue:10,10 20,20"},
						{"group", "mistake", "red!:500,700 600,700 550,800 500,700 | blue@2605:600,100 690,190"},
					} {
						if r := send(bad[0], bad[1], bad[2]); r.Status == "ink_ready" || r.Translated || r.Retired || len(frames) != 0 || !reflect.DeepEqual(b.scene, original) || !slices.Equal(keys, b.keys) {
							t.Fatalf("bad correction disturbed the scene: %v", r)
						}
					}
				}
				r := send("group", "mistake", end)
				if mode == "cancel" || mode == "dismiss" {
					if r.Status == "ink_ready" || r.Translated || r.Retired || !reflect.DeepEqual(b.scene, original) || !slices.Equal(keys, b.keys) || b.frame != "" {
						t.Fatal("interruption committed a partial transition")
					}
					if mode == "cancel" && (len(frames) != 3 || !reflect.DeepEqual(frames[2], original)) || mode == "dismiss" && len(frames) != 2 {
						t.Fatal("rollback lost a layer or repainted a dismissed board")
					}
					return
				}
				if r.Status != "ink_ready" || !r.Translated || !r.Retired || !slices.Equal(b.keys, []string{"moved", "label"}) || len(frames) < 5 || mode == "hold" && holds != 2 {
					t.Fatalf("missing transition or retirement: result=%v frames=%d holds=%d", r, len(frames), holds)
				}
				var x, y int
				for i, scene := range frames {
					if scene.Preview != nil || len(scene.Marks) != 2 || !reflect.DeepEqual(scene.Marks[1], original.Marks[1]) {
						t.Fatalf("frame %d exposed a duplicate, partial mark or altered label", i)
					}
					p := scene.Marks[0].Points
					if len(p) != 6 || !slices.Equal(p[4:], original.Marks[0].Points[4:]) || p[0] != (ink.Point{X: p[0].X, Y: p[0].Y, Fill: true, Color: "red"}) ||
						p[1].X-p[0].X != 100 || p[1].Y != p[0].Y || p[2].X-p[0].X != 50 || p[2].Y-p[0].Y != 100 || p[3].X != p[0].X || p[3].Y != p[0].Y {
						t.Fatalf("frame %d changed the member shape, style or sibling", i)
					}
					if p[0].X < x || p[0].Y < y || i == 0 && (p[0].X <= 100 || p[0].X >= 500) {
						t.Fatalf("frame %d skipped or reversed travel", i)
					}
					x, y = p[0].X, p[0].Y
				}
				if x != 500 || y != 700 || !reflect.DeepEqual(frames[len(frames)-1].Marks, b.scene.Marks) || send("group", "mistake", end).Status == "ink_ready" {
					t.Fatal("wrong terminal scene or stale correction replay")
				}
			})
		})
	}
}

func TestMovementPreservesProjection(t *testing.T) {
	d := Display{ID: 1, W: 1200, H: 800}
	mark := func(path string) ink.Scene {
		s, _, err := (ink.Scene{}).Apply(ink.Update{ID: "test", Phase: "ready", Tool: "pen", Color: "red", Path: path})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	const outlined = "red!:100,100 200,100 150,200 100,100 | white:100,100 200,100 150,200 100,100"
	const plain = "red!:400,400 500,400 450,500 400,400"
	for _, pair := range [][2]string{
		{outlined, plain}, {plain, outlined},
		{"100,100 200,100", "red:400,400 500,400"},
		{"red:100,100 200,100", "400,400 500,400"},
	} {
		from, to := mark(pair[0]), mark(pair[1])
		m := layerTransition{slot: 1}
		if !m.plan(d, from.Marks[0], to.Marks[0]) {
			t.Fatal("lost correspondence", pair)
		}
		at := m.at(from, to, m.duration/2).Marks[0].Points
		if at[0].X != 250 || at[0].Y != 250 || len(at) != len(from.Marks[0].Points) || len(at) == 8 && (at[4].X != 250 || at[4].Y != 250 || at[4].Color != "white") {
			t.Fatal("movement lost the original geometry or contrast", at)
		}
	}
}

func TestRetireAdditionWithoutMovement(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := Display{ID: 1, W: 1600, H: 900}
		var frames []ink.Scene
		b := DisplayBoard{Current: func(context.Context) (Display, error) { return d, nil }, Revision: func() uint64 { return 1 },
			Paint: func(_ context.Context, _ Display, s ink.Scene, _ uint64) error {
				frames = append(frames, s)
				return nil
			}}
		issue := func(id, base, prior, retire string) Result {
			frame := b.Step(t.Context(), step{Op: protocol.DisplayBegin, PriorInk: base}).Frame
			return b.Step(t.Context(), step{Op: protocol.DisplayInk, Frame: frame, PriorInk: prior, RetireInk: retire, Ink: &ink.Update{ID: id, Phase: "ready", Tool: "pen", Path: "teal:150,300 250,300", Replace: prior != ""}})
		}
		if issue("original", "", "", "").Status != "ink_ready" || issue("extra", "original", "", "").Status != "ink_ready" {
			t.Fatal("failed duplicate setup")
		}
		frames = nil
		r := issue("kept", "", "original", "extra")
		if r.Status != "ink_ready" || !r.Retired || r.Translated || len(frames) != 1 || len(frames[0].Marks) != 1 || !slices.Equal(b.keys, []string{"kept"}) {
			t.Fatal("withdrawal alone must not imply a displacement", r)
		}
	})
}
