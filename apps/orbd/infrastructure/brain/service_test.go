package brain

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/llm"
	"orb.local/orbd/infrastructure/keychain"
	models "orb.local/orbd/infrastructure/llm"
)

func TestProfileDefaults(t *testing.T) {
	if models.CatalogTimeout != 15*time.Second {
		t.Fatalf("catalog timeout %s", models.CatalogTimeout)
	}
	cases := []struct {
		provider, model, base string
		kind                  llm.Kind
	}{
		{"deepseek", modelDeepSeek, "https://api.deepseek.com", llm.OpenAICompatible},
		{"openai", modelOpenAI, "https://api.openai.com/v1", llm.OpenAICompatible},
		{"anthropic", modelAnthropic, "", llm.Anthropic},
		{"google", modelGemini, "", llm.Gemini},
		{"openrouter", modelRouter, "https://openrouter.ai/api/v1", llm.OpenAICompatible},
		{"openai-compatible", modelOpenAI, "https://models.example/v1", llm.OpenAICompatible},
		{"anthropic-compatible", modelAnthropic, "https://models.example/v1", llm.Anthropic},
		{"local", modelLocal, "http://127.0.0.1:8080/v1", llm.OpenAICompatible},
	}
	for _, tc := range cases {
		base := ""
		if tc.provider == "openai-compatible" || tc.provider == "anthropic-compatible" || tc.provider == "local" {
			base = tc.base
		}
		got, err := ProfileFor(tc.provider, "", base)
		if err != nil {
			t.Fatalf("%s: %v", tc.provider, err)
		}
		if got.Model != tc.model || got.BaseURL != tc.base || got.Kind != tc.kind || got.ID != tc.provider {
			t.Fatalf("%s: %+v", tc.provider, got)
		}
		if tc.provider == "local" && got.KeyRef != "" {
			t.Fatalf("local key ref %q", got.KeyRef)
		}
		if tc.provider != "local" && got.KeyRef != "brain/"+tc.provider {
			t.Fatalf("%s key ref %q", tc.provider, got.KeyRef)
		}
		if !strings.HasPrefix(Detail(got), Label(tc.provider)) || !strings.Contains(Detail(got), tc.model) {
			t.Fatalf("detail %q", Detail(got))
		}
	}
	got, err := ProfileFor("chatgpt", "", "")
	if err != nil || got.Kind != llm.Codex || got.KeyRef != "brain/chatgpt" {
		t.Fatalf("chatgpt: %+v err=%v", got, err)
	}
}

func TestConnectChecksTheKeyAndPublishesAName(t *testing.T) {
	const secret = "sk-test-do-not-echo"
	const want = "deepseek-v4-flash"
	var sawAuth, sawPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth = r.Header.Get("Authorization")
		sawPath = r.URL.Path
		if r.Method != http.MethodGet {
			t.Errorf("method %s", r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"id":"deepseek-chat"},{"id":"deepseek-v4-flash"},{"id":"deepseek-v4-flash-20260301"},{"id":"deepseek-vl-vision"}]}`)
	}))
	defer srv.Close()

	dir := t.TempDir()
	keys := &memoryKeychain{items: map[string]string{}, serviceSecret: map[string]string{}, attr: map[string]string{}}
	var rebuilt llm.Profile
	var applied llm.Profile
	var published []domain.BrainSource
	svc := testService(dir, keys)
	svc.ProbeBase = func(string) string { return srv.URL }
	svc.Rebuild = func(_ context.Context, profiles []llm.Profile, active string) error {
		for _, p := range profiles {
			if p.ID == active {
				rebuilt = p
			}
		}
		return nil
	}
	svc.Apply = func(p llm.Profile) error { applied = p; return nil }
	svc.Publish = func(s []domain.BrainSource) { published = s }

	if err := svc.Connect(context.Background(), application.BrainConnect{Provider: "deepseek", Key: secret}); err != nil {
		t.Fatal(err)
	}
	if sawAuth != "Bearer "+secret || sawPath != "/models" {
		t.Fatalf("list auth %q path %q", sawAuth, sawPath)
	}
	if keys.items[keychain.Service+"\x00brain/deepseek"] != secret {
		t.Fatalf("stored %#v", keys.items)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "models.json"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(secret)) {
		t.Fatal("models.json contains the key")
	}
	profiles, err := ReadProfiles(dir)
	if err != nil || len(profiles) != 1 {
		t.Fatalf("profiles %+v %v", profiles, err)
	}
	if profiles[0].Model != want || profiles[0].KeyRef != "brain/deepseek" || profiles[0].BaseURL != "https://api.deepseek.com" {
		t.Fatalf("saved %+v", profiles[0])
	}
	if rebuilt.BaseURL != "https://api.deepseek.com" || applied.ID != "deepseek" {
		t.Fatalf("rebuild %+v apply %+v", rebuilt, applied)
	}
	if len(published) != 1 || published[0].ID != "orb:deepseek" || !published[0].InUse || published[0].From != "orb" || published[0].Model != want {
		t.Fatalf("published %+v", published)
	}
	if strings.Join(published[0].Models, ",") != "deepseek-chat,deepseek-v4-flash,deepseek-v4-flash-20260301" {
		t.Fatalf("models %+v", published[0].Models)
	}
	if Detail(profiles[0]) != "DeepSeek · "+want {
		t.Fatalf("detail %q", Detail(profiles[0]))
	}
	if keys.revealedSecret(secret) {
		t.Fatal("connect revealed the key through a password read")
	}
}

func TestConnectReportsRejectionWithoutTheKey(t *testing.T) {
	const secret = "sk-rejected-secret"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, secret)
	}))
	defer srv.Close()
	keys := &memoryKeychain{items: map[string]string{}, serviceSecret: map[string]string{}, attr: map[string]string{}}
	svc := testService(t.TempDir(), keys)
	svc.ProbeBase = func(string) string { return srv.URL }
	err := svc.Connect(context.Background(), application.BrainConnect{Provider: "openai", Key: secret})
	if !errors.Is(err, errRejected) || strings.Contains(err.Error(), secret) {
		t.Fatalf("%v", err)
	}
	if len(keys.items) != 0 {
		t.Fatalf("stored %#v", keys.items)
	}
}

func TestConnectReportsAnUnknownModel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"model not found"}`, http.StatusNotFound)
	}))
	defer srv.Close()
	svc := testService(t.TempDir(), &memoryKeychain{items: map[string]string{}, serviceSecret: map[string]string{}, attr: map[string]string{}})
	svc.ProbeBase = func(string) string { return srv.URL }
	err := svc.Connect(context.Background(), application.BrainConnect{Provider: "deepseek", Model: "no-such-model", Key: "sk-ok"})
	if !errors.Is(err, errModel) {
		t.Fatalf("%v", err)
	}
}

func TestConnectReportsNetworkFailure(t *testing.T) {
	svc := testService(t.TempDir(), &memoryKeychain{items: map[string]string{}, serviceSecret: map[string]string{}, attr: map[string]string{}})
	svc.ProbeBase = func(string) string { return "http://127.0.0.1:1" }
	err := svc.Connect(context.Background(), application.BrainConnect{Provider: "deepseek", Key: "sk-ok"})
	if !errors.Is(err, errReach) {
		t.Fatalf("%v", err)
	}
}

func TestConnectHidesAKeyInTheSaveError(t *testing.T) {
	const secret = "sk-save-secret"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"id":"deepseek-flash"}]}`)
	}))
	defer srv.Close()
	keys := &memoryKeychain{items: map[string]string{}, serviceSecret: map[string]string{}, attr: map[string]string{}, failWrite: secret}
	svc := testService(t.TempDir(), keys)
	svc.ProbeBase = func(string) string { return srv.URL }
	err := svc.Connect(context.Background(), application.BrainConnect{Provider: "deepseek", Key: secret})
	if !errors.Is(err, errKeySave) || strings.Contains(err.Error(), secret) {
		t.Fatalf("%v", err)
	}
}

func TestConnectLocalNeedsNoKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Errorf("authorization %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[]}`)
	}))
	defer srv.Close()
	keys := &memoryKeychain{items: map[string]string{}, serviceSecret: map[string]string{}, attr: map[string]string{}}
	svc := testService(t.TempDir(), keys)
	svc.ProbeBase = func(string) string { return srv.URL }
	if err := svc.Connect(context.Background(), application.BrainConnect{Provider: "local", BaseURL: "http://127.0.0.1:8080/v1"}); err != nil {
		t.Fatal(err)
	}
	if len(keys.items) != 0 {
		t.Fatalf("stored %#v", keys.items)
	}
}

func TestSetModelRejectsUnlistedNames(t *testing.T) {
	const secret = "sk-set-model"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"id":"deepseek-v4-flash"},{"id":"deepseek-chat"}]}`)
	}))
	defer srv.Close()
	dir := t.TempDir()
	keys := &memoryKeychain{items: map[string]string{}, serviceSecret: map[string]string{}, attr: map[string]string{}}
	var published []domain.BrainSource
	svc := testService(dir, keys)
	svc.ProbeBase = func(string) string { return srv.URL }
	svc.Publish = func(s []domain.BrainSource) { published = s }
	if err := svc.Connect(context.Background(), application.BrainConnect{Provider: "deepseek", Key: secret}); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetModel(context.Background(), "orb:deepseek", "not-listed"); !errors.Is(err, errModel) {
		t.Fatalf("unlisted: %v", err)
	}
	if err := svc.SetModel(context.Background(), "orb:deepseek", "deepseek-chat"); err != nil {
		t.Fatal(err)
	}
	profiles, err := ReadProfiles(dir)
	if err != nil || len(profiles) != 1 || profiles[0].Model != "deepseek-chat" {
		t.Fatalf("%+v %v", profiles, err)
	}
	if len(published) == 0 || published[len(published)-1].Model != "deepseek-chat" {
		t.Fatalf("published %+v", published)
	}
}

func TestBootRefreshesTheList(t *testing.T) {
	const secret = "sk-boot-refresh"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"id":"deepseek-v4-flash"},{"id":"deepseek-chat"}]}`)
	}))
	defer srv.Close()
	dir := t.TempDir()
	keys := &memoryKeychain{items: map[string]string{}, serviceSecret: map[string]string{}, attr: map[string]string{}}
	keys.items[keychain.Service+"\x00brain/deepseek"] = secret
	profile, err := ProfileFor("deepseek", "retired-model", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteProfiles(dir, []llm.Profile{profile}); err != nil {
		t.Fatal(err)
	}
	var published []domain.BrainSource
	svc := testService(dir, keys)
	svc.ProbeBase = func(string) string { return srv.URL }
	svc.Publish = func(s []domain.BrainSource) { published = s }
	if err := svc.Boot(context.Background(), application.Settings{BrainProfile: "deepseek"}); err != nil {
		t.Fatal(err)
	}
	profiles, err := ReadProfiles(dir)
	if err != nil || len(profiles) != 1 || profiles[0].Model != "deepseek-v4-flash" {
		t.Fatalf("%+v %v", profiles, err)
	}
	if len(published) != 1 || published[0].Model != "deepseek-v4-flash" || len(published[0].Models) != 2 {
		t.Fatalf("published %+v", published)
	}
}

func TestBootKeepsTheModelWhenTheListCannotBeRead(t *testing.T) {
	dir := t.TempDir()
	keys := &memoryKeychain{items: map[string]string{}, serviceSecret: map[string]string{}, attr: map[string]string{}}
	keys.items[keychain.Service+"\x00brain/deepseek"] = "sk-offline"
	profile, err := ProfileFor("deepseek", "deepseek-chat", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteProfiles(dir, []llm.Profile{profile}); err != nil {
		t.Fatal(err)
	}
	svc := testService(dir, keys)
	svc.ProbeBase = func(string) string { return "http://127.0.0.1:1" }
	if err := svc.Boot(context.Background(), application.Settings{BrainProfile: "deepseek"}); err != nil {
		t.Fatal(err)
	}
	profiles, err := ReadProfiles(dir)
	if err != nil || len(profiles) != 1 || profiles[0].Model != "deepseek-chat" {
		t.Fatalf("%+v %v", profiles, err)
	}
}

func TestConnectChatGPTOAuthFlow(t *testing.T) {
	idToken := fakeJWT(map[string]any{
		"email": "user@example.com",
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_account_id": "acct-123",
		},
	})
	var gotOriginator, gotAccount string
	codexSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotOriginator = r.Header.Get("originator")
		gotAccount = r.Header.Get("ChatGPT-Account-Id")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"models":[{"slug":"gpt-6.2-luna","display_name":"GPT 6.2 Luna","visibility":"list"},{"slug":"gpt-6.2-sol","display_name":"GPT 6.2 Sol","visibility":"list"},{"slug":"internal-hidden","visibility":"hide"}]}`)
	}))
	defer codexSrv.Close()

	oauthSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/oauth/token" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"at-1","refresh_token":"rt-1","id_token":"`+idToken+`"}`)
	}))
	defer oauthSrv.Close()

	dir := t.TempDir()
	keys := &memoryKeychain{items: map[string]string{}, serviceSecret: map[string]string{}, attr: map[string]string{}}
	svc := testService(dir, keys)
	svc.OAuthIssuer = oauthSrv.URL
	svc.OAuthListen = "127.0.0.1:0"
	svc.ProbeBase = func(p string) string {
		if p == "chatgpt" {
			return codexSrv.URL
		}
		return ""
	}
	svc.OpenBrowser = func(raw string) error {
		u, err := url.Parse(raw)
		if err != nil {
			return err
		}
		redir := u.Query().Get("redirect_uri")
		state := u.Query().Get("state")
		go func() {
			resp, err := http.Get(redir + "?code=auth-code-1&state=" + url.QueryEscape(state))
			if err == nil {
				_ = resp.Body.Close()
			}
		}()
		return nil
	}

	if err := svc.Connect(context.Background(), application.BrainConnect{Provider: "chatgpt"}); err != nil {
		t.Fatalf("Connect chatgpt: %v", err)
	}
	if gotOriginator != "orb" || gotAccount != "acct-123" {
		t.Fatalf("codex headers: originator=%q account=%q", gotOriginator, gotAccount)
	}
	stored := keys.items["si.astrafoundry.orb\x00brain/chatgpt"]
	if !strings.Contains(stored, `"refresh_token":"rt-1"`) || strings.Contains(stored, "at-1") {
		t.Fatalf("unexpected keychain item (must store refresh_token, never access_token): %q", stored)
	}
	profiles, err := ReadProfiles(dir)
	if err != nil || len(profiles) != 1 || profiles[0].ID != "chatgpt" || profiles[0].Model != "gpt-6.2-luna" {
		t.Fatalf("profiles = %+v err=%v", profiles, err)
	}
}

func fakeJWT(claims map[string]any) string {
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	body, _ := json.Marshal(claims)
	return hdr + "." + base64.RawURLEncoding.EncodeToString(body) + ".sig"
}

func TestArionListingDoesNotReadPasswords(t *testing.T) {
	dir := t.TempDir()
	support := t.TempDir()
	if err := os.WriteFile(filepath.Join(support, "preferences.json"), []byte(`{"cloudModel":"deepseek-flash"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	keys := &memoryKeychain{items: map[string]string{}, serviceSecret: map[string]string{}, attr: map[string]string{}}
	keys.items["Arion\x00cloud-polish/deepseek"] = `{"provider":"deepseek","apiKey":"sk-listing-secret","model":"deepseek-flash"}`
	svc := testService(dir, keys)
	svc.ArionSupport = support
	published, err := svc.listArion(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(published) != 1 || published[0].ID != "arion:deepseek" || published[0].Model != "deepseek-flash" || published[0].From != "arion" || published[0].InUse {
		t.Fatalf("published %+v", published)
	}
	for _, call := range keys.calls() {
		joined := strings.Join(call, " ")
		if strings.Contains(joined, " -w") || strings.Contains(joined, " -g") || strings.Contains(joined, "chatgpt") {
			t.Fatalf("listing call %q", joined)
		}
	}
	if keys.revealedSecret("sk-listing-secret") {
		t.Fatal("listing revealed the Arion key")
	}
}

func TestArionListingUsesThePointerWhenSeveralExist(t *testing.T) {
	support := t.TempDir()
	if err := os.WriteFile(filepath.Join(support, "preferences.json"), []byte(`{"cloudModel":"gpt-6.2-astra"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	keys := &memoryKeychain{items: map[string]string{}, serviceSecret: map[string]string{}, attr: map[string]string{}}
	keys.items["Arion\x00cloud-polish/deepseek"] = `{"apiKey":"sk-a"}`
	keys.items["Arion\x00cloud-polish/openai"] = `{"apiKey":"sk-b"}`
	keys.items["Arion\x00cloud-polish"] = `{"provider":"openai"}`
	keys.attr["Arion\x00cloud-polish"] = `"provider": "openai"`
	svc := testService(t.TempDir(), keys)
	svc.ArionSupport = support
	published, err := svc.listArion(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	models := map[string]string{}
	for _, src := range published {
		models[src.ID] = src.Model
		if src.From != "arion" {
			t.Fatalf("%+v", src)
		}
	}
	if models["arion:deepseek"] != "" || models["arion:openai"] != "gpt-6.2-astra" {
		t.Fatalf("%+v", published)
	}
	for _, call := range keys.calls() {
		if strings.Contains(strings.Join(call, " "), " -w") || strings.Contains(strings.Join(call, " "), "chatgpt") {
			t.Fatalf("call %q", call)
		}
	}
}

func TestUseArionCopiesTheKeyOnce(t *testing.T) {
	const secret = "sk-arion-copy"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret {
			t.Errorf("auth %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"id":"deepseek-flash"},{"id":"deepseek-chat"}]}`)
	}))
	defer srv.Close()
	keys := &memoryKeychain{items: map[string]string{}, serviceSecret: map[string]string{}, attr: map[string]string{}}
	keys.items["Arion\x00cloud-polish/deepseek"] = `{"provider":"deepseek","apiKey":"` + secret + `","model":"deepseek-flash"}`
	var published []domain.BrainSource
	svc := testService(t.TempDir(), keys)
	svc.ProbeBase = func(string) string { return srv.URL }
	svc.Publish = func(s []domain.BrainSource) { published = s }
	if err := svc.Use(context.Background(), "arion:deepseek"); err != nil {
		t.Fatal(err)
	}
	if keys.items[keychain.Service+"\x00brain/deepseek"] != secret {
		t.Fatalf("copied %#v", keys.items)
	}
	reads := keys.passwordReads()
	if len(reads) != 1 || !strings.Contains(strings.Join(reads[0], " "), "cloud-polish/deepseek") {
		t.Fatalf("password reads %#v", reads)
	}
	if len(published) != 1 || published[0].ID != "orb:deepseek" || !published[0].InUse || published[0].From != "orb" {
		t.Fatalf("published %+v", published)
	}
	before := len(keys.calls())
	if err := svc.Use(context.Background(), "arion:chatgpt"); !errors.Is(err, errChatGPT) {
		t.Fatalf("%v", err)
	}
	if len(keys.calls()) != before {
		t.Fatal("chatgpt use touched the keychain")
	}
}

func TestUseArionRefusesARefreshToken(t *testing.T) {
	const token = "rt-do-not-copy"
	keys := &memoryKeychain{items: map[string]string{}, serviceSecret: map[string]string{}, attr: map[string]string{}}
	keys.items["Arion\x00cloud-polish/deepseek"] = `{"provider":"deepseek","refreshToken":"` + token + `"}`
	svc := testService(t.TempDir(), keys)
	err := svc.Use(context.Background(), "arion:deepseek")
	if !errors.Is(err, errChatGPT) || strings.Contains(err.Error(), token) {
		t.Fatalf("%v", err)
	}
	for id := range keys.items {
		if strings.HasPrefix(id, keychain.Service) {
			t.Fatalf("wrote %s", id)
		}
	}
}

func TestMigrateSharedDeepSeekOnce(t *testing.T) {
	const secret = "sk-shared-migrated"
	dir := t.TempDir()
	var log bytes.Buffer
	keys := &memoryKeychain{items: map[string]string{}, serviceSecret: map[string]string{}, attr: map[string]string{}}
	keys.serviceSecret[keychain.DeepSeekService] = secret
	svc := testService(dir, keys)
	svc.Log = slog.New(slog.NewTextHandler(&log, nil))
	profiles, err := svc.Migrate(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 1 || profiles[0].Model != modelDeepSeek || profiles[0].KeyRef != "brain/deepseek" {
		t.Fatalf("%+v", profiles)
	}
	if keys.items[keychain.Service+"\x00brain/deepseek"] != secret {
		t.Fatalf("item %#v", keys.items)
	}
	if !strings.Contains(log.String(), "migrated shared deepseek key") || strings.Contains(log.String(), secret) {
		t.Fatalf("log %q", log.String())
	}
	var read []string
	for _, call := range keys.calls() {
		joined := strings.Join(call, " ")
		if strings.Contains(joined, keychain.DeepSeekService) {
			read = append(read, joined)
		}
	}
	if len(read) != 1 || !strings.Contains(read[0], "-w") || strings.Contains(read[0], " -a ") {
		t.Fatalf("reads %#v", read)
	}
	keys.clearCalls()
	log.Reset()
	again, err := svc.Migrate(context.Background())
	if err != nil || len(again) != 1 || again[0].KeyRef != "brain/deepseek" {
		t.Fatalf("%+v %v", again, err)
	}
	for _, call := range keys.calls() {
		if strings.Contains(strings.Join(call, " "), keychain.DeepSeekService) {
			t.Fatalf("second migrate read %q", call)
		}
	}
	if log.Len() != 0 {
		t.Fatalf("second log %q", log.String())
	}
}

func TestMigrateLeavesAnExistingProfile(t *testing.T) {
	dir := t.TempDir()
	existing := []llm.Profile{{ID: "openai", Kind: llm.OpenAICompatible, BaseURL: "https://api.openai.com/v1", Model: "gpt-6.2-astra", KeyRef: "brain/openai"}}
	if err := WriteProfiles(dir, existing); err != nil {
		t.Fatal(err)
	}
	keys := &memoryKeychain{items: map[string]string{}, serviceSecret: map[string]string{keychain.DeepSeekService: "sk-should-stay"}, attr: map[string]string{}}
	svc := testService(dir, keys)
	profiles, err := svc.Migrate(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 1 || profiles[0].ID != "openai" {
		t.Fatalf("%+v", profiles)
	}
	if _, ok := keys.items[keychain.Service+"\x00brain/deepseek"]; ok {
		t.Fatal("imported over an existing profile")
	}
	for _, call := range keys.calls() {
		if strings.Contains(strings.Join(call, " "), keychain.DeepSeekService) {
			t.Fatalf("read shared key %q", call)
		}
	}
}

func TestMigrateRewritesTheLegacyReference(t *testing.T) {
	const secret = "sk-legacy-shared"
	dir := t.TempDir()
	if err := WriteProfiles(dir, []llm.Profile{{
		ID: "deepseek", Kind: llm.OpenAICompatible, BaseURL: "https://api.deepseek.com",
		Model: modelDeepSeek, KeyRef: keychain.DeepSeekKeyRef,
	}}); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	keys := &memoryKeychain{items: map[string]string{}, serviceSecret: map[string]string{keychain.DeepSeekService: secret}, attr: map[string]string{}}
	svc := testService(dir, keys)
	svc.Log = slog.New(slog.NewTextHandler(&log, nil))
	profiles, err := svc.Migrate(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 1 || profiles[0].KeyRef != "brain/deepseek" {
		t.Fatalf("%+v", profiles)
	}
	if keys.items[keychain.Service+"\x00brain/deepseek"] != secret {
		t.Fatalf("item %#v", keys.items)
	}
	if !strings.Contains(log.String(), "migrated shared deepseek key") || strings.Contains(log.String(), secret) {
		t.Fatalf("log %q", log.String())
	}
}

func TestMigrateSkipsSharedKeyWhenOrbAlreadyHasOne(t *testing.T) {
	keys := &memoryKeychain{items: map[string]string{}, serviceSecret: map[string]string{keychain.DeepSeekService: "sk-shared"}, attr: map[string]string{}}
	keys.items[keychain.Service+"\x00brain/openai-compatible"] = "sk-orb"
	svc := testService(t.TempDir(), keys)
	profiles, err := svc.Migrate(context.Background())
	if err != nil || len(profiles) != 0 {
		t.Fatalf("%+v %v", profiles, err)
	}
	for _, call := range keys.calls() {
		if strings.Contains(strings.Join(call, " "), keychain.DeepSeekService) {
			t.Fatalf("read shared key %q", call)
		}
	}
}

func testService(dir string, keys *memoryKeychain) *Service {
	return &Service{Dir: dir, Keys: &keychain.Store{Run: keys.run}, ArionService: "Arion"}
}

type memoryKeychain struct {
	mu            sync.Mutex
	items         map[string]string
	serviceSecret map[string]string
	attr          map[string]string
	failWrite     string
	callsLog      [][]string
	revealed      []string
}

func (m *memoryKeychain) run(_ context.Context, name string, args ...string) (string, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	call := append([]string{name}, args...)
	m.callsLog = append(m.callsLog, call)
	cmd, service, account, secret, password := parseSecurity(args)
	switch cmd {
	case "find-generic-password":
		if account == "" {
			sec, ok := m.serviceSecret[service]
			if !ok {
				return "", "The specified item could not be found in the keychain.", errors.New("not found")
			}
			if password {
				m.revealed = append(m.revealed, sec)
				return sec + "\n", "", nil
			}
			return "svce: " + service + "\n", "", nil
		}
		sec, ok := m.items[service+"\x00"+account]
		if !ok {
			return "", "The specified item could not be found in the keychain.", errors.New("not found")
		}
		if password {
			m.revealed = append(m.revealed, sec)
			return sec + "\n", "", nil
		}
		return "acct: " + account + "\nsvce: " + service + "\n" + m.attr[service+"\x00"+account], "", nil
	case "add-generic-password":
		if m.failWrite != "" {
			return "", "failed " + m.failWrite, errors.New("failed " + m.failWrite)
		}
		m.items[service+"\x00"+account] = secret
		return "", "", nil
	default:
		return "", "unknown", errors.New("unknown " + cmd)
	}
}

func (m *memoryKeychain) calls() [][]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([][]string, len(m.callsLog))
	copy(out, m.callsLog)
	return out
}

func (m *memoryKeychain) clearCalls() {
	m.mu.Lock()
	m.callsLog = nil
	m.mu.Unlock()
}

func (m *memoryKeychain) revealedSecret(secret string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, got := range m.revealed {
		if strings.Contains(got, secret) {
			return true
		}
	}
	return false
}

func (m *memoryKeychain) passwordReads() [][]string {
	var out [][]string
	for _, call := range m.calls() {
		if len(call) >= 2 && call[1] == "find-generic-password" && containsArg(call, "-w") {
			out = append(out, call)
		}
	}
	return out
}

func containsArg(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}

func parseSecurity(args []string) (cmd, service, account, secret string, password bool) {
	if len(args) == 0 {
		return
	}
	cmd = args[0]
	for i := 1; i < len(args); i++ {
		switch args[i] {
		case "-s":
			i++
			service = args[i]
		case "-a":
			i++
			account = args[i]
		case "-w":
			password = true
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				secret = args[i]
			}
		}
	}
	return
}
