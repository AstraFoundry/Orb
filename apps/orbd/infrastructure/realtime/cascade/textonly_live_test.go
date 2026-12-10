package cascade

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"orb.local/core/llm"
	"orb.local/core/realtime"
	"orb.local/core/task"
	"orb.local/orbd/infrastructure/keychain"
	models "orb.local/orbd/infrastructure/llm"
)

// countingModel is the real provider model with a count of announcement
// requests. The stale token is only present in result deliveries.
type countingModel struct {
	inner         llm.Model
	mu            sync.Mutex
	announcements int
}

func (m *countingModel) Stream(ctx context.Context, req llm.Request) (<-chan llm.Delta, error) {
	for _, msg := range req.Messages {
		if msg.Role == "user" && strings.Contains(msg.Content, staleResultToken) {
			m.mu.Lock()
			m.announcements++
			m.mu.Unlock()
			break
		}
	}
	return m.inner.Stream(ctx, req)
}

func (m *countingModel) announcementCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.announcements
}

const staleResultToken = "STALE-RESULT-7F3A"

// TestLiveTextOnlyDoesNotReplayStaleResults drives the typed-turn path through
// the real DeepSeek model the desktop uses. A text-only session must answer
// the typed question and announce an unheard result once.
func TestLiveTextOnlyDoesNotReplayStaleResults(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" {
		t.Skip("set ORB_IT=1 to run the typed-turn path against deepseek-flash")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	keys := &keychain.Store{}
	if key, err := keys.Lookup(ctx, "brain/deepseek"); err != nil || key == "" {
		t.Skip("no login keychain credential for brain/deepseek")
	}
	registry, err := models.NewRegistry([]llm.Profile{{
		ID: "deepseek", Kind: llm.OpenAICompatible, BaseURL: "https://api.deepseek.com",
		Model: "deepseek-flash", KeyRef: "brain/deepseek",
	}}, keys, nil)
	if err != nil {
		t.Fatal(err)
	}
	inner, err := registry.Model("deepseek")
	if err != nil {
		t.Fatal(err)
	}
	counted := &countingModel{inner: inner}
	provider := NewCustom(counted, &fakeEar{}, fakeSpeech{})
	mgr := &oneResult{task: task.Task{
		ID: "t1", Owner: "owner", ConversationID: "c", State: task.Completed,
		Result: "Unheard task result " + staleResultToken,
	}}
	rt, err := realtime.OpenRuntime(ctx, provider, realtime.Config{TextOnly: true, Language: "en"}, mgr, realtime.RuntimeOptions{
		Owner: "owner", ConversationID: "c", Profile: realtime.Profile{Language: "en"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	var mu sync.Mutex
	var texts []string
	go func() {
		for ev := range rt.Events() {
			if ev.Kind != realtime.ResponseText || ev.Text == "" {
				continue
			}
			mu.Lock()
			texts = append(texts, ev.Text)
			mu.Unlock()
		}
	}()
	if err := rt.SendText("Reply with exactly the single word apricot. Do not call any tools."); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) && counted.announcementCount() < 1 {
		mu.Lock()
		joined := strings.Join(texts, "")
		mu.Unlock()
		if strings.Contains(strings.ToLower(joined), "apricot") && counted.announcementCount() >= 1 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	time.Sleep(3 * time.Second)
	if counted.announcementCount() != 1 {
		t.Fatalf("stale result was announced %d times", counted.announcementCount())
	}
	mu.Lock()
	joined := strings.ToLower(strings.Join(texts, ""))
	mu.Unlock()
	if !strings.Contains(joined, "apricot") {
		t.Fatal("typed question was not answered")
	}
	if strings.Count(joined, strings.ToLower(staleResultToken)) > 1 {
		t.Fatalf("stale result was spoken more than once: %s", joined)
	}
}
