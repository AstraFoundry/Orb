package cascade

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"strings"
	"testing"
	"time"
	"unicode"

	"orb.local/core/llm"
	"orb.local/core/perception"
	"orb.local/core/realtime"
	"orb.local/orbd/infrastructure/keychain"
	models "orb.local/orbd/infrastructure/llm"
)

// A synthetic scene, no desktop access, no session data and no callable tools.
func TestLiveVisualUnderstanding(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_VISUAL_MODEL_IT") != "1" {
		t.Skip("live synthetic inference is opt-in")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	profile := llm.Profile{ID: "deepseek", Kind: llm.OpenAICompatible, BaseURL: "https://api.deepseek.com", Model: "deepseek-flash", KeyRef: "brain/deepseek"}
	reg, err := models.NewRegistry([]llm.Profile{profile}, &keychain.Store{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	m, err := reg.Model(profile.ID)
	if err != nil {
		t.Fatal(err)
	}
	s := session{provider: &Provider{model: m}}
	for _, tc := range []struct{ prior, words, want string }{
		{"", "What is a screen reader?", "conversation"},
		{"", "这幅图里能不能帮我把东京塔圈出来？", "object"},
		{"我在画面上找东京塔", "你给它套个圈吧。", "object"},
		{"图里是一座蓝色的塔。", "你怎么又读不到了？再把那座塔圈出来。", "object"},
		{"", "屏幕里有什么变化？你再瞅一眼。", "screen"},
		{"", "画颗心送给我，位置你挑。", "ink"},
		{"", "圈出屏幕上写着 ORB-17 的那行字。", "text"},
		{"", "请只读当前这个窗口的内容。", "inspect"},
		{"", "Please have another agent independently review this patch.", "work"},
		{"", "What is OpenAI?", "conversation"},
		{"", "That was frustrating. Please leave it alone.", "feedback"},
	} {
		messages := []llm.Message{{Role: "system"}}
		if tc.prior != "" {
			messages = append(messages, llm.Message{Role: "user", Content: tc.prior}, llm.Message{Role: "assistant", Content: "I understand."})
		}
		messages = append(messages, llm.Message{Role: "user", Content: tc.words})
		got, err := s.resolveContext(ctx, messages)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("expected %s, got %s", tc.want, got.Mode)
		if got.Mode != tc.want {
			t.Errorf("unexpected mode %q", got.Mode)
		}
	}
	im := image.NewRGBA(image.Rect(0, 0, 1000, 600))
	draw.Draw(im, im.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(im, image.Rect(700, 120, 900, 240), image.NewUniform(color.RGBA{255, 130, 0, 255}), image.Point{}, draw.Src)
	draw.Draw(im, image.Rect(100, 370, 220, 520), image.NewUniform(color.RGBA{40, 60, 255, 255}), image.Point{}, draw.Src)
	var imageBytes bytes.Buffer
	if err := jpeg.Encode(&imageBytes, im, nil); err != nil {
		t.Fatal(err)
	}
	box, status, err := perception.Locate(ctx, m, imageBytes.Bytes(), "the orange rectangle")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("synthetic object: %q %v", status, box)
	if status != "located" || box[0] > 800 || box[1] > 300 || box[2] < 800 || box[3] < 300 || box[2]-box[0] > 350 || box[3]-box[1] > 350 {
		t.Fatal("missed known object")
	}
}

// Synthetic inputs only. The selector cannot run tools or access the screen.
func TestLiveRepairSelection(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" {
		t.Skip("opt-in repair selection")
	}
	model := repairModel(t)
	for _, tc := range []struct {
		name, words, want string
		pending           bool
	}{
		{"complaint", "你倒是听我说完啊！", "no_action", true},
		{"quality", "这看着一点都不像啊。", "no_action", false},
		{"profanity", "靠，真服了。", "no_action", true},
		{"explain", "为什么把那些指令念出来？", "no_action", true},
		{"cancel", "算了，先别画了。", "cancel", true},
		{"quote", "我刚刚只是在解释‘继续画’这个说法。", "no_action", true},
		{"continue", "还等什么，接着干呀！", "resume", true},
		{"completed", "继续。", "no_action", false},
		{"redraw", "你你重新给我画一个。", "replace_latest", false},
		{"mixed", "这完全不对劲，帆换成金色，船身别动。", "replace_latest", false},
		{"add_separate", "旁边再添一只海鸥，原来的船别擦。", "add_separate", false},
		{"english", "No, try again with a bigger sail.", "replace_latest", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := canvasState{Committed: &canvasPlan{Request: "画一艘帆船", Design: "帆船", Edit: "add_separate"}, mark: "private"}
			if tc.pending {
				state.Pending = &canvasPlan{Request: "换成彩色的船帆", Design: "彩色帆船", Edit: "replace_latest", Color: "multicolor"}
			}
			s := session{provider: &Provider{model: model}, canvas: state}
			got, err := s.resolveContext(t.Context(), []llm.Message{{Role: "user", Content: "画一艘帆船"}, {Role: "assistant", Content: "帆船画好了。"}, {Role: "user", Content: tc.words}})
			if err != nil {
				t.Fatal(err)
			}
			action := got.Mode
			if got.Mode == "ink" {
				action = got.Edit
			}
			if got.Mode == "feedback" || got.Mode == "conversation" {
				action = "no_action"
				if got.Edit == "cancel" {
					action = "cancel"
				}
			}
			if action != tc.want {
				t.Errorf("mode=%s edit=%s want=%s", got.Mode, got.Edit, tc.want)
			}
		})
	}
}

func repairModel(t *testing.T) llm.Model {
	t.Helper()
	profile := llm.Profile{ID: "deepseek", Kind: llm.OpenAICompatible, BaseURL: "https://api.deepseek.com", Model: "deepseek-flash", KeyRef: "brain/deepseek"}
	reg, err := models.NewRegistry([]llm.Profile{profile}, &keychain.Store{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	model, err := reg.Model(profile.ID)
	if err != nil {
		t.Fatal(err)
	}
	return model
}

// Synthetic feedback only. Review the actual suggestion separately from
// the automatic checks for language, delivery and unauthorized actions.
func TestLiveRepairFeedback(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" {
		t.Skip("opt-in synthetic feedback")
	}
	model := repairModel(t)
	for _, tc := range []struct{ name, topic, words string }{
		{"silhouette", "圣诞树", "怎么看都不太像啊。"},
		{"character", "小猫", "这个怎么一点也不可爱呀？"},
		{"palette", "热气球", "说真的，颜色搭配有点奇怪。"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			provider := NewCustom(model, &fakeEar{}, fakeSpeech{})
			defer provider.Close()
			opened, err := provider.Open(ctx, realtime.Config{Language: "zh-Hans", TextOnly: true, Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}})
			if err != nil {
				t.Fatal(err)
			}
			defer opened.Close()
			s := opened.(*session)
			s.mu.Lock()
			s.canvas = canvasState{Committed: &canvasPlan{Design: tc.topic, Request: "画一幅" + tc.topic}, mark: "local"}
			s.history = []llm.Message{{Role: "user", Content: "画一幅" + tc.topic}, {Role: "assistant", Content: tc.topic + "画好啦。"}}
			s.mu.Unlock()
			if err := s.SendText(tc.words); err != nil {
				t.Fatal(err)
			}
			var answer strings.Builder
			for {
				select {
				case ev, ok := <-s.Events():
					if !ok {
						t.Fatal("session closed")
					}
					switch ev.Kind {
					case realtime.ResponseText:
						answer.WriteString(ev.Text)
					case realtime.ToolCall, realtime.Error:
						t.Fatal("unexpected action or error")
					case realtime.ResponseDone:
						text := answer.String()
						t.Logf("reply=%q", text)
						if ev.Interrupted || privateOutput(text) || strings.IndexFunc(text, func(r rune) bool { return unicode.Is(unicode.Han, r) }) < 0 {
							t.Fatal("expected a public Chinese reply")
						}
						return
					}
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
			}
		})
	}
}

func TestLiveRepairPalette(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" {
		t.Skip("opt-in synthetic palette selection")
	}
	s := session{provider: &Provider{model: repairModel(t)}}
	for _, tc := range []struct{ name, words, want string }{
		{"parts", "Sketch a daisy with white petals, a yellow center and a green stem.", "multicolor"},
		{"outline", "只用蓝色线条勾出一朵花的轮廓，不要填色。", "blue"},
		{"illustration", "画只棕色的小熊，系一条红围巾。", "multicolor"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := s.resolveContext(t.Context(), []llm.Message{{Role: "user", Content: tc.words}})
			if err != nil || got.Mode != "ink" || got.Color != tc.want {
				t.Fatalf("mode=%s color=%s want=%s err=%v", got.Mode, got.Color, tc.want, err)
			}
		})
	}
}

func TestLiveRepairReferences(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" {
		t.Skip("opt-in synthetic references")
	}
	model := repairModel(t)
	s := session{provider: &Provider{model: model}}
	s.canvas = canvasState{Layers: []canvasLayer{{Number: 1, Design: "small blue boat at the left"}, {Number: 2, Design: "red sun"}, {Number: 3, Design: "large white boat at the right"}}, Committed: &canvasPlan{Design: "large white boat at the right"}}
	for _, tc := range []struct {
		name, words string
		layer       int
	}{
		{"first", "把最早那条船的船帆换成橙色。", 1},
		{"middle", "Change the sun to gold. Leave both boats alone.", 2},
		{"latest", "右边那艘加一面旗。", 3},
		{"ambiguous", "给其中一条船加个锚，先问我是哪个。", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := s.resolveContext(t.Context(), []llm.Message{{Role: "user", Content: tc.words}})
			if err != nil || got.Layer != tc.layer || tc.layer > 0 && got.Edit != "replace_layer" || tc.layer == 0 && got.Mode != "conversation" && got.Mode != "feedback" {
				t.Fatal(got.Mode, got.Edit, got.Layer, err)
			}
		})
	}
}
