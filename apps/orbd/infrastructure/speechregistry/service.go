// Package speechregistry manages Orb's local and cloud ASR, TTS, and Realtime
// sources, mirroring infrastructure/brain for the Models section (ADR 016).
// Secrets live exclusively in macOS Keychain (<kind>/<provider>); only names,
// endpoints, and model selections are persisted in <data>/speech.json.
package speechregistry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/orbd/infrastructure/asr"
	"orb.local/orbd/infrastructure/hearing"
	"orb.local/orbd/infrastructure/keychain"
	"orb.local/orbd/infrastructure/models"
	"orb.local/orbd/infrastructure/speech"
	"orb.local/orbd/infrastructure/speechmodel"
)

const (
	// Default local source IDs.
	SourceLocalASR17B   = "local:qwen3-asr-1.7b"
	SourceLocalASR06B   = "local:qwen3-asr-0.6b"
	SourceLocalTTS06B   = "local:qwen3-tts-0.6b"
	SourceLocalTTS17B   = "local:qwen3-tts-1.7b"
	SourceLocalKokoro   = "local:kokoro"
	SourceLocalMacOSSay = "local:macos-say"
	SourceCascade       = "local:cascade"
)

// SavedProfile is one non-secret cloud provider record in speech.json.
type SavedProfile struct {
	Kind     domain.ModelKind `json:"kind"`
	Provider string           `json:"provider"`
	Model    string           `json:"model"`
	BaseURL  string           `json:"base_url,omitempty"`
	Region   string           `json:"region,omitempty"`
	KeyRef   string           `json:"key_ref"`
}

type catalogFile struct {
	Profiles []SavedProfile `json:"profiles"`
}

// SecretStore is the minimal Keychain contract used by Service.
type SecretStore interface {
	Lookup(ctx context.Context, ref string) (string, error)
	Write(ctx context.Context, ref, secret string) error
}

var _ SecretStore = (*keychain.Store)(nil)

// Service implements application.SpeechSources.
type Service struct {
	// DeepSeekOnly pins both speech directions for this daemon process.
	// It never changes stored preferences or copies a credential.
	DeepSeekOnly bool
	Dir          string
	Keys         SecretStore
	Log          *slog.Logger
	Client       *http.Client
	ASRPrimary   *speechmodel.Store // shared qwen3-asr-1.7b store with onboarding/hearing
	Probe        func(ctx context.Context, kind domain.ModelKind, provider, baseURL, key string) error

	Settings func() application.Settings
	Apply    func(func(*application.Settings)) error
	Publish  func(kind domain.ModelKind, sources []domain.SpeechSource)
	Voices   func([]domain.VoiceOption)

	mu       sync.Mutex
	profiles []SavedProfile
	stores   map[string]*speechmodel.Store
	kokoroOK func() bool
	sayOK    func() bool
}

var _ application.SpeechSources = (*Service)(nil)

// Boot loads speech.json, initializes local model stores, and publishes all
// three speech capabilities (ASR, TTS, Realtime).
func (s *Service) Boot(ctx context.Context) error {
	s.mu.Lock()
	s.initStoresLocked()
	profiles, err := s.readCatalog()
	if err != nil {
		s.mu.Unlock()
		return err
	}
	s.profiles = profiles
	s.mu.Unlock()

	s.publishAll(ctx)
	return nil
}

func (s *Service) initStoresLocked() {
	if s.stores != nil {
		return
	}
	s.stores = map[string]*speechmodel.Store{}
	for _, art := range speechmodel.AllCatalogs() {
		var st *speechmodel.Store
		if art.ID == speechmodel.IDQwenASR17B && s.ASRPrimary != nil {
			st = s.ASRPrimary
		} else {
			st = speechmodel.OpenArtifact(s.Dir, art)
		}
		id := sourceIDForArtifact(art.ID)
		kind := kindForArtifact(art.ID)
		prevPublish := st.Publish
		st.Publish = func(m domain.SpeechModel) {
			if prevPublish != nil {
				prevPublish(m)
			}
			s.publishKind(context.Background(), kind)
		}
		s.stores[id] = st
	}
}

func sourceIDForArtifact(artID string) string {
	switch artID {
	case speechmodel.IDQwenASR17B:
		return SourceLocalASR17B
	case speechmodel.IDQwenASR06B:
		return SourceLocalASR06B
	case speechmodel.IDQwenTTS06B:
		return SourceLocalTTS06B
	case speechmodel.IDQwenTTS17B:
		return SourceLocalTTS17B
	default:
		return "local:" + artID
	}
}

func kindForArtifact(artID string) domain.ModelKind {
	if strings.Contains(artID, "tts") {
		return domain.ModelKindTTS
	}
	return domain.ModelKindASR
}

// Connect checks a cloud API key, stores it in Keychain, saves the profile in
// speech.json, and activates it for req.Kind.
func (s *Service) Connect(ctx context.Context, req application.SpeechConnect) error {
	if err := validateKind(req.Kind); err != nil {
		return err
	}
	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	if !supportedProvider(req.Kind, provider) {
		return errors.New("That provider is not supported here.")
	}
	key := strings.TrimSpace(req.Key)
	if key == "" || strings.ContainsAny(key, "\r\n") {
		return errors.New("Enter a valid API key.")
	}
	region := strings.ToLower(strings.TrimSpace(req.Region))
	baseURL := normalizeProviderBase(req.Kind, provider, region, req.BaseURL)
	if provider == "openai-compatible" && baseURL == "" {
		return errors.New("Enter the endpoint URL.")
	}
	if err := s.probeKey(ctx, req.Kind, provider, baseURL, key); err != nil {
		return err
	}
	ref := keyRef(req.Kind, provider)
	if s.Keys == nil {
		return errors.New("Orb could not access the Keychain.")
	}
	if err := s.Keys.Write(ctx, ref, key); err != nil {
		return errors.New("Orb could not save the API key to the Keychain.")
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = defaultModelFor(req.Kind, provider)
	}
	profile := SavedProfile{
		Kind:     req.Kind,
		Provider: provider,
		Model:    model,
		BaseURL:  baseURL,
		Region:   region,
		KeyRef:   ref,
	}

	s.mu.Lock()
	s.profiles = mergeProfile(s.profiles, profile)
	err := s.writeCatalog(s.profiles)
	s.mu.Unlock()
	if err != nil {
		return errors.New("Orb could not save speech settings.")
	}

	if err := s.activate(ctx, req.Kind, "orb:"+provider, provider, model); err != nil {
		return err
	}
	// Refresh all kinds because the saved key can now be reused as a shared source.
	s.publishAll(ctx)
	return nil
}

// Use switches the active source for kind to id (local, orb:<provider>, or
// shared:<provider>). Choosing a shared source copies the key into this
// capability's Keychain entry first.
func (s *Service) Use(ctx context.Context, kind domain.ModelKind, id string) error {
	if err := validateKind(kind); err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	if strings.HasPrefix(id, "local:") {
		if !isLocalSource(kind, id) {
			return errors.New("That local model is not available.")
		}
		if err := s.activate(ctx, kind, id, "local", defaultLocalModel(id)); err != nil {
			return err
		}
		s.publishKind(ctx, kind)
		return nil
	}
	from, provider, ok := strings.Cut(id, ":")
	if !ok || !supportedProvider(kind, provider) {
		return errors.New("That source is not set up.")
	}
	if from == "shared" {
		if err := s.adoptSharedKey(ctx, kind, provider); err != nil {
			return err
		}
		id = "orb:" + provider
	}
	s.mu.Lock()
	p, found := findProfile(s.profiles, kind, provider)
	s.mu.Unlock()
	if !found {
		return errors.New("Connect this provider before using it.")
	}
	if err := s.activate(ctx, kind, id, provider, p.Model); err != nil {
		return err
	}
	s.publishAll(ctx)
	return nil
}

// SetModel changes the model on a connected cloud source.
func (s *Service) SetModel(ctx context.Context, kind domain.ModelKind, sourceID, model string) error {
	if err := validateKind(kind); err != nil {
		return err
	}
	model = strings.TrimSpace(model)
	_, provider, ok := strings.Cut(strings.TrimSpace(sourceID), ":")
	if !ok || model == "" {
		return errors.New("Choose a model.")
	}
	s.mu.Lock()
	p, found := findProfile(s.profiles, kind, provider)
	if !found {
		s.mu.Unlock()
		return errors.New("Connect this provider first.")
	}
	p.Model = model
	s.profiles = mergeProfile(s.profiles, p)
	err := s.writeCatalog(s.profiles)
	s.mu.Unlock()
	if err != nil {
		return errors.New("Orb could not save speech settings.")
	}
	st := s.settings()
	active := activeSourceID(kind, st)
	if active == sourceID {
		if err := s.activate(ctx, kind, sourceID, provider, model); err != nil {
			return err
		}
		if provider == "deepseek" && kind != domain.ModelKindRealtime {
			s.publishKind(ctx, domain.ModelKindRealtime)
		}
	}
	s.publishKind(ctx, kind)
	return nil
}

// Install starts downloading an on-device ASR or TTS model in the background.
// Installing an ASR model also ensures silero_vad.onnx is present.
func (s *Service) Install(kind domain.ModelKind, id string) error {
	s.mu.Lock()
	s.initStoresLocked()
	st := s.stores[id]
	s.mu.Unlock()
	if st == nil {
		return errors.New("That model cannot be downloaded here.")
	}
	st.Install()
	if kind == domain.ModelKindASR {
		go func() {
			_ = speechmodel.EnsureSileroVAD(context.Background(), s.Dir, s.Client)
			s.publishKind(context.Background(), domain.ModelKindASR)
		}()
	}
	return nil
}

func (s *Service) adoptSharedKey(ctx context.Context, kind domain.ModelKind, provider string) error {
	if s.Keys == nil {
		return errors.New("Orb could not access the Keychain.")
	}
	key, region, baseURL := s.findSharedCredential(ctx, kind, provider)
	if key == "" {
		return errors.New("The saved API key could not be read.")
	}
	ref := keyRef(kind, provider)
	if err := s.Keys.Write(ctx, ref, key); err != nil {
		return errors.New("Orb could not save the API key to the Keychain.")
	}
	profile := SavedProfile{
		Kind:     kind,
		Provider: provider,
		Model:    defaultModelFor(kind, provider),
		BaseURL:  normalizeProviderBase(kind, provider, region, baseURL),
		Region:   region,
		KeyRef:   ref,
	}
	s.mu.Lock()
	s.profiles = mergeProfile(s.profiles, profile)
	err := s.writeCatalog(s.profiles)
	s.mu.Unlock()
	if err != nil {
		return errors.New("Orb could not save speech settings.")
	}
	return nil
}

func (s *Service) activate(ctx context.Context, kind domain.ModelKind, sourceID, provider, model string) error {
	if s.Apply == nil {
		return nil
	}
	err := s.Apply(func(st *application.Settings) {
		switch kind {
		case domain.ModelKindASR:
			st.ASRSource = sourceID
			st.ASRModel = model
		case domain.ModelKindTTS:
			st.TTSSource = sourceID
			st.TTSModel = model
			voices := speech.VoicesForProvider(provider, sourceID)
			if len(voices) > 0 && !hasVoice(voices, st.Voice) {
				st.Voice = defaultVoiceForLang(voices, st.Language)
			}
		case domain.ModelKindRealtime:
			if sourceID == SourceCascade {
				st.Realtime = "cascade"
				st.RealtimeModel = ""
			} else {
				st.Realtime = provider
				st.RealtimeModel = model
			}
		}
		// Selecting the second DeepSeek adapter also selects the pipeline
		// that uses it. A subsequent explicit realtime choice still wins.
		if (kind == domain.ModelKindASR || kind == domain.ModelKindTTS) && st.ASRSource == "orb:deepseek" && st.TTSSource == "orb:deepseek" {
			st.Realtime, st.RealtimeModel = "cascade", ""
		}
	})
	if err != nil {
		return err
	}
	if kind == domain.ModelKindTTS && s.Voices != nil {
		s.Voices(speech.VoicesForProvider(provider, sourceID))
	}
	return nil
}

// ResolveTTS returns the active TTS engine target for speech.Router.
func (s *Service) ResolveTTS(ctx context.Context) speech.Target {
	st := s.settings()
	sourceID := activeSourceID(domain.ModelKindTTS, st)
	if strings.HasPrefix(sourceID, "local:") {
		model := defaultLocalModel(sourceID)
		file := ""
		s.mu.Lock()
		s.initStoresLocked()
		ms := s.stores[sourceID]
		s.mu.Unlock()
		if ms != nil {
			m := ms.Detect(ctx)
			if m.State == domain.SpeechModelReady {
				file = ms.File()
			}
		}
		return speech.Target{SourceID: sourceID, Provider: "local", Model: model, ModelFile: file}
	}
	_, provider, _ := strings.Cut(sourceID, ":")
	s.mu.Lock()
	p, ok := findProfile(s.profiles, domain.ModelKindTTS, provider)
	s.mu.Unlock()
	if !ok && provider == "deepseek" {
		key := ""
		if s.DeepSeekOnly {
			key, _, _ = s.findSharedCredential(ctx, domain.ModelKindTTS, provider)
		}
		return speech.Target{DeepSeekOnly: true, SourceID: sourceID, Provider: provider, BaseURL: speech.DeepSeekBaseURL, Model: speech.DefaultDeepSeekTTSModel, APIKey: key}
	}
	if !ok {
		return speech.Target{SourceID: SourceLocalTTS06B, Provider: "local", Model: "qwen3-tts-0.6b"}
	}
	key := ""
	if s.Keys != nil {
		key, _ = s.Keys.Lookup(ctx, p.KeyRef)
	}
	return speech.Target{
		DeepSeekOnly: provider == "deepseek" && st.ASRSource == "orb:deepseek",
		SourceID:     sourceID,
		Provider:     p.Provider,
		Model:        p.Model,
		BaseURL:      p.BaseURL,
		APIKey:       strings.TrimSpace(key),
	}
}

// ResolveLocalASR returns the local speechmodel.Store matching Settings.ASRSource.
func (s *Service) ResolveLocalASR() *speechmodel.Store {
	st := s.settings()
	sourceID := activeSourceID(domain.ModelKindASR, st)
	s.mu.Lock()
	s.initStoresLocked()
	ms := s.stores[sourceID]
	if ms == nil {
		ms = s.stores[SourceLocalASR17B]
	}
	s.mu.Unlock()
	return ms
}

// ResolveCloudASR returns the active cloud ASR target when Settings.ASRSource
// points to a configured cloud provider.
func (s *Service) ResolveCloudASR(ctx context.Context) (hearing.CloudTarget, bool) {
	st := s.settings()
	sourceID := activeSourceID(domain.ModelKindASR, st)
	if strings.HasPrefix(sourceID, "local:") {
		return hearing.CloudTarget{}, false
	}
	_, provider, ok := strings.Cut(sourceID, ":")
	if !ok {
		return hearing.CloudTarget{}, false
	}
	s.mu.Lock()
	p, found := findProfile(s.profiles, domain.ModelKindASR, provider)
	s.mu.Unlock()
	if provider == "deepseek" {
		target := hearing.CloudTarget{Provider: provider, Model: hearing.DefaultDeepSeekASRModel, BaseURL: speech.DeepSeekBaseURL}
		if found && s.Keys != nil {
			key, err := s.Keys.Lookup(ctx, p.KeyRef)
			if err == nil {
				target.APIKey = strings.TrimSpace(key)
			}
		} else if !found && s.DeepSeekOnly {
			target.APIKey, _, _ = s.findSharedCredential(ctx, domain.ModelKindASR, provider)
		}
		// Selected but unavailable must stay distinguishable from local.
		return target, true
	}
	if !found || s.Keys == nil {
		return hearing.CloudTarget{}, false
	}
	key, err := s.Keys.Lookup(ctx, p.KeyRef)
	if err != nil || strings.TrimSpace(key) == "" {
		return hearing.CloudTarget{}, false
	}
	return hearing.CloudTarget{
		Provider: p.Provider,
		Model:    p.Model,
		BaseURL:  p.BaseURL,
		APIKey:   strings.TrimSpace(key),
	}, true
}

// RealtimeEndpoint returns the saved regional/custom WebSocket endpoint for a
// connected realtime provider, or empty to use the provider's default.
func (s *Service) RealtimeEndpoint(provider string) string {
	s.mu.Lock()
	p, ok := findProfile(s.profiles, domain.ModelKindRealtime, provider)
	s.mu.Unlock()
	if !ok {
		return ""
	}
	return p.BaseURL
}

// CheckTTS reports health for the active TTS source.
func (s *Service) CheckTTS(ctx context.Context, st application.Settings) application.Dependency {
	target := s.ResolveTTS(ctx)
	switch {
	case target.Provider == "deepseek" && target.APIKey == "":
		return application.Dependency{State: application.NotReady, Progress: -1}
	case target.Provider == "deepseek" && target.APIKey != "":
		return application.Dependency{State: application.Ready, Detail: "DeepSeek · " + target.Model, Progress: -1}
	case target.Provider == "dashscope" && target.APIKey != "":
		return application.Dependency{State: application.Ready, Detail: "DashScope · " + target.Model, Progress: -1}
	case (target.Provider == "openai" || target.Provider == "openai-compatible") && target.APIKey != "":
		return application.Dependency{State: application.Ready, Detail: providerLabel(target.Provider) + " · " + target.Model, Progress: -1}
	case target.Provider == "local" && strings.HasPrefix(target.Model, "qwen3-tts"):
		if target.ModelFile != "" && asr.Find() != "" {
			return application.Dependency{State: application.Ready, Detail: localLabel(target.SourceID) + " · on device", Progress: -1}
		}
		// Fallback to Kokoro / macOS say while Qwen3-TTS is not yet downloaded.
		return speech.InstalledVoice(st.Voice, st.Language)
	case target.SourceID == SourceLocalMacOSSay:
		if s.hasSay() {
			return application.Dependency{State: application.Ready, Detail: "macOS say", Progress: -1}
		}
		return application.Dependency{State: application.NotReady, Progress: -1}
	default:
		return speech.InstalledVoice(st.Voice, st.Language)
	}
}

// ActiveVoices returns the voice options for the active TTS source.
func (s *Service) ActiveVoices() []domain.VoiceOption {
	st := s.settings()
	sourceID := activeSourceID(domain.ModelKindTTS, st)
	provider := "local"
	if !strings.HasPrefix(sourceID, "local:") {
		_, provider, _ = strings.Cut(sourceID, ":")
	}
	return speech.VoicesForProvider(provider, sourceID)
}

// Sources builds the current list of SpeechSource entries for kind.
func (s *Service) Sources(ctx context.Context, kind domain.ModelKind) []domain.SpeechSource {
	st := s.settings()
	active := activeSourceID(kind, st)
	s.mu.Lock()
	s.initStoresLocked()
	profiles := append([]SavedProfile(nil), s.profiles...)
	stores := map[string]*speechmodel.Store{}
	for k, v := range s.stores {
		stores[k] = v
	}
	s.mu.Unlock()

	var out []domain.SpeechSource
	switch kind {
	case domain.ModelKindASR:
		out = append(out, s.localSource(ctx, kind, SourceLocalASR17B, "qwen3-asr-1.7b", active == SourceLocalASR17B, true, stores[SourceLocalASR17B]))
		out = append(out, s.localSource(ctx, kind, SourceLocalASR06B, "qwen3-asr-0.6b", active == SourceLocalASR06B, false, stores[SourceLocalASR06B]))
	case domain.ModelKindTTS:
		s06 := s.localSource(ctx, kind, SourceLocalTTS06B, "qwen3-tts-0.6b", active == SourceLocalTTS06B, true, stores[SourceLocalTTS06B])
		s06.Voices = speech.QwenLocalVoices()
		s06.Voice = st.Voice
		out = append(out, s06)

		s17 := s.localSource(ctx, kind, SourceLocalTTS17B, "qwen3-tts-1.7b", active == SourceLocalTTS17B, false, stores[SourceLocalTTS17B])
		s17.Voices = speech.QwenLocalVoices()
		s17.Voice = st.Voice
		out = append(out, s17)

		kokoroState := domain.SpeechModelMissing
		if s.hasKokoro() {
			kokoroState = domain.SpeechModelReady
		}
		out = append(out, domain.SpeechSource{
			ID: SourceLocalKokoro, Kind: kind, Provider: "local", Model: "kokoro-v1.1",
			From: "local", InUse: active == SourceLocalKokoro,
			State: kokoroState, SizeBytes: 147_000_000,
			Voice: st.Voice, Voices: speech.Catalog(),
		})
		sayState := domain.SpeechModelMissing
		if s.hasSay() {
			sayState = domain.SpeechModelReady
		}
		out = append(out, domain.SpeechSource{
			ID: SourceLocalMacOSSay, Kind: kind, Provider: "local", Model: "macos-say",
			From: "local", InUse: active == SourceLocalMacOSSay,
			State: sayState, Voice: st.Voice, Voices: speech.MacOSVoices(),
		})
	case domain.ModelKindRealtime:
		out = append(out, domain.SpeechSource{
			ID: SourceCascade, Kind: kind, Provider: "local", Model: "cascade",
			From: "local", InUse: active == SourceCascade, Recommended: true,
			State: domain.SpeechModelReady,
		})
	}

	seen := map[string]bool{}
	for _, p := range profiles {
		if p.Kind != kind {
			continue
		}
		seen[p.Provider] = true
		id := "orb:" + p.Provider
		src := domain.SpeechSource{
			ID: id, Kind: kind, Provider: p.Provider, Model: p.Model,
			BaseURL: p.BaseURL, Region: p.Region, From: "orb",
			InUse: active == id, Models: modelsFor(kind, p.Provider, p.Model),
			State: domain.SpeechModelReady,
		}
		if kind == domain.ModelKindTTS {
			src.Voices = speech.VoicesForProvider(p.Provider, id)
			src.Voice = st.Voice
		}
		out = append(out, src)
	}

	// Offer reusable credentials already saved for another capability (e.g., DashScope/OpenAI/Gemini).
	for _, provider := range cloudProvidersFor(kind) {
		if seen[provider] || provider == "openai-compatible" {
			continue
		}
		key, region, baseURL := s.findSharedCredential(ctx, kind, provider)
		if key == "" {
			continue
		}
		id := "shared:" + provider
		src := domain.SpeechSource{
			ID: id, Kind: kind, Provider: provider, Model: defaultModelFor(kind, provider),
			InUse:   active == "orb:"+provider && s.DeepSeekOnly,
			BaseURL: baseURL, Region: region, From: "shared",
			Models: modelsFor(kind, provider, ""), State: domain.SpeechModelReady,
		}
		if kind == domain.ModelKindTTS {
			src.Voices = speech.VoicesForProvider(provider, id)
		}
		out = append(out, src)
	}
	return out
}

func (s *Service) localSource(ctx context.Context, kind domain.ModelKind, id, model string, inUse, recommended bool, st *speechmodel.Store) domain.SpeechSource {
	src := domain.SpeechSource{
		ID: id, Kind: kind, Provider: "local", Model: model,
		From: "local", InUse: inUse, Recommended: recommended,
		State: domain.SpeechModelMissing,
	}
	if st != nil {
		m := st.Detect(ctx)
		src.State = m.State
		src.SizeBytes = m.SizeBytes
		src.Done = m.Done
		src.Total = m.Total
		src.Problem = m.Problem
		if m.From != "" {
			src.From = m.From
		}
	}
	return src
}

func (s *Service) publishAll(ctx context.Context) {
	s.publishKind(ctx, domain.ModelKindASR)
	s.publishKind(ctx, domain.ModelKindTTS)
	s.publishKind(ctx, domain.ModelKindRealtime)
	if s.Voices != nil {
		s.Voices(s.ActiveVoices())
	}
}

func (s *Service) publishKind(ctx context.Context, kind domain.ModelKind) {
	if s.Publish == nil {
		return
	}
	s.Publish(kind, s.Sources(ctx, kind))
}

func (s *Service) findSharedCredential(ctx context.Context, targetKind domain.ModelKind, provider string) (key, region, baseURL string) {
	if s.Keys == nil {
		return "", "", ""
	}
	refs := []string{"brain/" + provider}
	if provider == "google" || provider == "gemini" {
		refs = append(refs, "brain/google", "realtime/gemini")
	}
	for _, k := range []domain.ModelKind{domain.ModelKindASR, domain.ModelKindTTS, domain.ModelKindRealtime} {
		if k == targetKind {
			continue
		}
		refs = append(refs, keyRef(k, provider))
	}
	for _, ref := range refs {
		v, err := s.Keys.Lookup(ctx, ref)
		if err == nil && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v), s.knownRegion(provider), ""
		}
	}
	return "", "", ""
}

func (s *Service) knownRegion(provider string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.profiles {
		if p.Provider == provider && p.Region != "" {
			return p.Region
		}
	}
	return ""
}

func (s *Service) probeKey(ctx context.Context, kind domain.ModelKind, provider, baseURL, key string) error {
	if s.Probe != nil {
		return s.Probe(ctx, kind, provider, baseURL, key)
	}
	switch provider {
	case "deepseek":
		return speech.ProbeDeepSeek(ctx, baseURL, key, s.Client)
	case "dashscope":
		httpBase := speech.DashScopeBaseURL("", baseURL)
		if strings.HasPrefix(httpBase, "wss://") {
			httpBase = "https://" + strings.TrimPrefix(httpBase, "wss://")
			httpBase = strings.TrimSuffix(httpBase, "/api-ws/v1/realtime")
		}
		return speech.ProbeDashScope(ctx, httpBase, key, s.Client)
	case "openai", "openai-compatible":
		return speech.ProbeOpenAICompatible(ctx, baseURL, key, s.Client)
	case "gemini":
		return probeGeminiKey(ctx, key, s.Client)
	default:
		return errors.New("That provider is not supported.")
	}
}

func probeGeminiKey(ctx context.Context, key string, client *http.Client) error {
	if client == nil {
		client = &http.Client{}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://generativelanguage.googleapis.com/v1beta/models?pageSize=1", nil)
	if err != nil {
		return err
	}
	req.Header.Set("x-goog-api-key", key)
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("Orb could not reach Gemini.")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return errors.New("Gemini rejected this API key.")
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	return fmt.Errorf("Gemini returned HTTP %d.", resp.StatusCode)
}

func (s *Service) settings() application.Settings {
	var st application.Settings
	if s.Settings != nil {
		st = s.Settings()
	}
	return s.VoiceSettings(st)
}

// VoiceSettings applies a process-scoped speech selection to a copy.
// Selecting both adapters explicitly must also bypass native realtime
// providers which perform their own recognition and synthesis.
func (s *Service) VoiceSettings(st application.Settings) application.Settings {
	if s.DeepSeekOnly {
		st.ASRSource, st.ASRModel = "orb:deepseek", hearing.DefaultDeepSeekASRModel
		st.TTSSource, st.TTSModel = "orb:deepseek", speech.DefaultDeepSeekTTSModel
	}
	if st.ASRSource == "orb:deepseek" && st.TTSSource == "orb:deepseek" && (s.DeepSeekOnly || st.Realtime == "") {
		st.Realtime = "cascade"
		st.RealtimeModel = ""
	}
	if st.TTSSource == "orb:deepseek" && !hasVoice(speech.DeepSeekVoices(), st.Voice) {
		st.Voice = defaultVoiceForLang(speech.DeepSeekVoices(), st.Language)
	}
	return st
}

func (s *Service) hasKokoro() bool {
	if s.kokoroOK != nil {
		return s.kokoroOK()
	}
	_, err := models.Kokoro()
	return err == nil
}

func (s *Service) hasSay() bool {
	if s.sayOK != nil {
		return s.sayOK()
	}
	_, err := exec.LookPath("say")
	return err == nil
}

func (s *Service) catalogPath() string { return filepath.Join(s.Dir, "speech.json") }

func (s *Service) readCatalog() ([]SavedProfile, error) {
	if s.Dir == "" {
		return nil, nil
	}
	data, err := os.ReadFile(s.catalogPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var doc catalogFile
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	return doc.Profiles, nil
}

func (s *Service) writeCatalog(profiles []SavedProfile) error {
	if s.Dir == "" {
		return nil
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(catalogFile{Profiles: profiles}, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.catalogPath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.catalogPath())
}

func activeSourceID(kind domain.ModelKind, st application.Settings) string {
	switch kind {
	case domain.ModelKindASR:
		if st.ASRSource != "" {
			return st.ASRSource
		}
		return SourceLocalASR17B
	case domain.ModelKindTTS:
		if st.TTSSource != "" {
			return st.TTSSource
		}
		return SourceLocalTTS06B
	case domain.ModelKindRealtime:
		switch strings.TrimSpace(st.Realtime) {
		case "", "cascade":
			return SourceCascade
		default:
			return "orb:" + strings.TrimSpace(st.Realtime)
		}
	default:
		return ""
	}
}

func validateKind(kind domain.ModelKind) error {
	switch kind {
	case domain.ModelKindASR, domain.ModelKindTTS, domain.ModelKindRealtime:
		return nil
	default:
		return errors.New("Unknown model category.")
	}
}

func cloudProvidersFor(kind domain.ModelKind) []string {
	switch kind {
	case domain.ModelKindASR, domain.ModelKindTTS:
		return []string{"deepseek", "dashscope", "openai", "openai-compatible"}
	case domain.ModelKindRealtime:
		return []string{"dashscope", "openai", "gemini"}
	default:
		return nil
	}
}

func supportedProvider(kind domain.ModelKind, provider string) bool {
	return slices.Contains(cloudProvidersFor(kind), provider)
}

func isLocalSource(kind domain.ModelKind, id string) bool {
	switch kind {
	case domain.ModelKindASR:
		return id == SourceLocalASR17B || id == SourceLocalASR06B
	case domain.ModelKindTTS:
		return id == SourceLocalTTS06B || id == SourceLocalTTS17B || id == SourceLocalKokoro || id == SourceLocalMacOSSay
	case domain.ModelKindRealtime:
		return id == SourceCascade
	default:
		return false
	}
}

func defaultLocalModel(id string) string {
	switch id {
	case SourceLocalASR17B:
		return "qwen3-asr-1.7b"
	case SourceLocalASR06B:
		return "qwen3-asr-0.6b"
	case SourceLocalTTS06B:
		return "qwen3-tts-0.6b"
	case SourceLocalTTS17B:
		return "qwen3-tts-1.7b"
	case SourceLocalKokoro:
		return "kokoro-v1.1"
	case SourceLocalMacOSSay:
		return "macos-say"
	case SourceCascade:
		return "cascade"
	default:
		return ""
	}
}

func defaultModelFor(kind domain.ModelKind, provider string) string {
	list := modelsFor(kind, provider, "")
	if len(list) > 0 {
		return list[0]
	}
	return ""
}

func modelsFor(kind domain.ModelKind, provider, current string) []string {
	var base []string
	switch kind {
	case domain.ModelKindASR:
		switch provider {
		case "deepseek":
			base = hearing.DeepSeekASRModels()
		case "dashscope":
			base = hearing.DashScopeASRModels()
		case "openai", "openai-compatible":
			base = hearing.OpenAIASRModels()
		}
	case domain.ModelKindTTS:
		switch provider {
		case "deepseek":
			base = speech.DeepSeekTTSModels()
		case "dashscope":
			base = speech.DashScopeTTSModels()
		case "openai", "openai-compatible":
			base = speech.OpenAITTSModels()
		}
	case domain.ModelKindRealtime:
		switch provider {
		case "dashscope":
			base = []string{"qwen-omni-turbo-realtime", "qwen3.5-omni-plus-realtime", "qwen3.8-omni-flash-realtime"}
		case "openai":
			base = []string{"gpt-realtime-2.1", "gpt-realtime-2.1-mini", "gpt-realtime"}
		case "gemini":
			base = []string{"gemini-4-live", "gemini-3.8-live", "gemini-2.5-flash-native-audio-preview"}
		}
	}
	out := append([]string(nil), base...)
	if current != "" && !slices.Contains(out, current) {
		out = append([]string{current}, out...)
	}
	return out
}

func normalizeProviderBase(kind domain.ModelKind, provider, region, custom string) string {
	custom = strings.TrimRight(strings.TrimSpace(custom), "/")
	if custom != "" {
		return custom
	}
	switch provider {
	case "deepseek":
		return speech.DeepSeekBaseURL
	case "dashscope":
		if kind == domain.ModelKindRealtime {
			if region == "intl" {
				return "wss://dashscope-intl.aliyuncs.com/api-ws/v1/realtime"
			}
			return "wss://dashscope.aliyuncs.com/api-ws/v1/realtime"
		}
		return speech.DashScopeBaseURL(region, "")
	case "openai":
		return speech.OpenAIBaseURL
	default:
		return ""
	}
}

func keyRef(kind domain.ModelKind, provider string) string {
	return string(kind) + "/" + provider
}

func mergeProfile(list []SavedProfile, p SavedProfile) []SavedProfile {
	out := make([]SavedProfile, 0, len(list)+1)
	replaced := false
	for _, item := range list {
		if item.Kind == p.Kind && item.Provider == p.Provider {
			out = append(out, p)
			replaced = true
			continue
		}
		out = append(out, item)
	}
	if !replaced {
		out = append(out, p)
	}
	return out
}

func findProfile(list []SavedProfile, kind domain.ModelKind, provider string) (SavedProfile, bool) {
	for _, item := range list {
		if item.Kind == kind && item.Provider == provider {
			return item, true
		}
	}
	return SavedProfile{}, false
}

func hasVoice(list []domain.VoiceOption, id string) bool {
	for _, v := range list {
		if strings.EqualFold(v.ID, id) {
			return true
		}
	}
	return false
}

func defaultVoiceForLang(list []domain.VoiceOption, lang application.Language) string {
	want := "en"
	if lang == application.SimplifiedChinese {
		want = "zh-Hans"
	}
	for _, v := range list {
		if v.Language == want {
			return v.ID
		}
	}
	if len(list) > 0 {
		return list[0].ID
	}
	return ""
}

func providerLabel(provider string) string {
	switch provider {
	case "deepseek":
		return "DeepSeek"
	case "dashscope":
		return "DashScope"
	case "openai":
		return "OpenAI"
	case "gemini":
		return "Gemini"
	default:
		return provider
	}
}

func localLabel(sourceID string) string {
	switch sourceID {
	case SourceLocalTTS06B:
		return "Qwen3-TTS 0.6B"
	case SourceLocalTTS17B:
		return "Qwen3-TTS 1.7B"
	case SourceLocalKokoro:
		return "Kokoro"
	default:
		return sourceID
	}
}
