package brain

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/llm"
	"orb.local/orbd/infrastructure/keychain"
	models "orb.local/orbd/infrastructure/llm"
)

// Service is application.Brains. Rebuild swaps the live model registry.
// Apply stores the chosen profile on Settings. Publish lists sources.
type Service struct {
	Dir  string
	Keys *keychain.Store
	Log  *slog.Logger
	// Client is the HTTP client for the model list. Nil uses the default client.
	// The list itself is limited to CatalogTimeout.
	Client *http.Client
	// ProbeBase, when set, replaces the list endpoint. The saved profile
	// keeps the provider's real base URL.
	ProbeBase func(provider string) string
	// ArionService and ArionSupport override Arion's keychain service and
	// Application Support directory. Tests set them.
	ArionService string
	ArionSupport string
	// OAuthIssuer, OAuthListen, and OpenBrowser override the ChatGPT PKCE
	// sign-in flow in tests. Empty uses auth.openai.com, 127.0.0.1:1455, and
	// the system browser.
	OAuthIssuer string
	OAuthListen string
	OpenBrowser func(string) error

	Rebuild func(ctx context.Context, profiles []llm.Profile, active string) error
	Apply   func(llm.Profile) error
	Publish func([]domain.BrainSource)
	// Legacy builds a profile from settings when nothing is saved yet.
	// The default DeepSeek settings are not a configured brain.
	Legacy func(ctx context.Context, settings application.Settings) ([]llm.Profile, error)

	mu       sync.Mutex
	profiles []llm.Profile
	lists    map[string][]string
	active   string
}

var _ application.Brains = (*Service)(nil)

// Boot migrates keys, loads profiles, and publishes sources.
func (s *Service) Boot(ctx context.Context, settings application.Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.Migrate(ctx); err != nil {
		return err
	}
	profiles, lists, err := readCatalog(s.Dir)
	if err != nil {
		return err
	}
	if len(profiles) == 0 && s.Legacy != nil {
		profiles, err = s.Legacy(ctx, settings)
		if err != nil {
			return err
		}
		if len(profiles) > 0 {
			if err := writeCatalog(s.Dir, profiles, nil); err != nil {
				return err
			}
		}
	}
	profiles, lists, err = s.refresh(ctx, profiles, lists)
	if err != nil {
		return err
	}
	active := choose(profiles, settings.BrainProfile)
	if s.Rebuild != nil {
		if err := s.Rebuild(ctx, profiles, active); err != nil {
			return err
		}
	}
	if err := s.activate(profiles, lists, active); err != nil {
		return err
	}
	return nil
}

// Connect checks the key, stores it, and thinks with the new profile.
func (s *Service) Connect(ctx context.Context, req application.BrainConnect) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.connect(ctx, req)
}

func (s *Service) connect(ctx context.Context, req application.BrainConnect) error {
	if req.Provider == "chatgpt" {
		return s.connectChatGPT(ctx, req)
	}
	profile, err := ProfileFor(req.Provider, req.Model, req.BaseURL)
	if err != nil {
		return err
	}
	spec, _ := specByID(req.Provider)
	key := strings.TrimSpace(req.Key)
	if strings.ContainsAny(key, "\r\n") {
		return errRejected
	}
	if !spec.Local && key == "" {
		return errKeyRequired
	}
	check := profile
	if s.ProbeBase != nil {
		if over := s.ProbeBase(spec.ID); over != "" {
			check.BaseURL = over
		}
	}
	listed, err := s.listed(ctx, check, key, true)
	if err != nil {
		return err
	}
	chosen, err := pick(spec.ID, req.Model, listed)
	if err != nil {
		return err
	}
	profile.Model = chosen
	if !spec.Local {
		if err := s.Keys.Write(ctx, profile.KeyRef, key); err != nil {
			return errKeySave
		}
	}
	profiles, lists, err := readCatalog(s.Dir)
	if err != nil {
		return errSave
	}
	profiles = Merge(profiles, profile)
	if lists == nil {
		lists = map[string][]string{}
	}
	lists[profile.ID] = listed
	if err := writeCatalog(s.Dir, profiles, lists); err != nil {
		return errSave
	}
	if s.Rebuild != nil {
		if err := s.Rebuild(ctx, profiles, profile.ID); err != nil {
			return errSave
		}
	}
	return s.activate(profiles, lists, profile.ID)
}

func (s *Service) connectChatGPT(ctx context.Context, req application.BrainConnect) error {
	profile, err := ProfileFor("chatgpt", req.Model, req.BaseURL)
	if err != nil {
		return err
	}
	cred, err := signInChatGPT(ctx, s.OAuthIssuer, s.OAuthListen, s.Client, s.OpenBrowser)
	if err != nil {
		return formatOAuthErr(err)
	}
	rawCred, err := models.MarshalChatGPTCredential(cred)
	if err != nil {
		return errKeySave
	}
	check := profile
	if s.ProbeBase != nil {
		if over := s.ProbeBase("chatgpt"); over != "" {
			check.BaseURL = over
		}
	}
	listed, err := s.listed(ctx, check, rawCred, false)
	if err != nil {
		return err
	}
	chosen, err := pick("chatgpt", req.Model, listed)
	if err != nil {
		return err
	}
	profile.Model = chosen
	if err := s.Keys.Write(ctx, profile.KeyRef, rawCred); err != nil {
		return errKeySave
	}
	profiles, lists, err := readCatalog(s.Dir)
	if err != nil {
		return errSave
	}
	profiles = Merge(profiles, profile)
	if lists == nil {
		lists = map[string][]string{}
	}
	lists[profile.ID] = listed
	if err := writeCatalog(s.Dir, profiles, lists); err != nil {
		return errSave
	}
	if s.Rebuild != nil {
		if err := s.Rebuild(ctx, profiles, profile.ID); err != nil {
			return errSave
		}
	}
	return s.activate(profiles, lists, profile.ID)
}

// Use thinks with a listed source. An Arion source is copied into Orb's
// keychain once, after the user chooses it, and from then on it is Orb's.
func (s *Service) Use(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	from, provider, ok := splitSource(id)
	if !ok {
		return errNotSetup
	}
	if from == "arion" && provider == "chatgpt" {
		return errChatGPT
	}
	if from == "arion" {
		return s.useArion(ctx, provider)
	}
	profiles, lists, err := readCatalog(s.Dir)
	if err != nil {
		return errSave
	}
	var found *llm.Profile
	for i := range profiles {
		if profiles[i].ID == provider || ProviderOf(profiles[i]) == provider || "orb:"+ProviderOf(profiles[i]) == id {
			found = &profiles[i]
			break
		}
	}
	if found == nil {
		return errNotSetup
	}
	if s.Rebuild != nil {
		if err := s.Rebuild(ctx, profiles, found.ID); err != nil {
			return errSave
		}
	}
	return s.activate(profiles, lists, found.ID)
}

// SetModel switches a connected source to one of the models its provider listed.
func (s *Service) SetModel(ctx context.Context, sourceID, model string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, provider, ok := splitSource(sourceID)
	model = strings.TrimSpace(model)
	if !ok || model == "" {
		return errNotSetup
	}
	profiles, lists, err := readCatalog(s.Dir)
	if err != nil {
		return errSave
	}
	for i := range profiles {
		if profiles[i].ID == provider || ProviderOf(profiles[i]) == provider {
			if !slices.Contains(lists[profiles[i].ID], model) {
				return errModel
			}
			profiles[i].Model = model
			if err := writeCatalog(s.Dir, profiles, lists); err != nil {
				return errSave
			}
			if s.Rebuild != nil {
				if err := s.Rebuild(ctx, profiles, profiles[i].ID); err != nil {
					return errSave
				}
			}
			return s.activate(profiles, lists, profiles[i].ID)
		}
	}
	return errNotSetup
}

func (s *Service) useArion(ctx context.Context, provider string) error {
	if !Known(provider) {
		return errNotSetup
	}
	raw, err := s.Keys.Read(ctx, s.arionServiceName(), arionPointer+"/"+provider)
	if err != nil {
		return errNotSetup
	}
	cred, err := parseArionCredential(raw)
	if err != nil {
		return err
	}
	model := strings.TrimSpace(cred.Model)
	if model == "" {
		active := s.activeArion()
		if active == "" || active == provider {
			model = s.readCloudModel()
		}
	}
	return s.connect(ctx, application.BrainConnect{
		Provider: provider,
		Model:    model,
		BaseURL:  cred.BaseURL,
		Key:      cred.APIKey,
	})
}

func (s *Service) activeArion() string {
	dump, err := s.Keys.Attributes(context.Background(), s.arionServiceName(), arionPointer)
	if err != nil {
		return ""
	}
	return providerFromDump(dump)
}

func (s *Service) activate(profiles []llm.Profile, lists map[string][]string, active string) error {
	var chosen *llm.Profile
	for i := range profiles {
		if profiles[i].ID == active {
			chosen = &profiles[i]
			break
		}
	}
	if chosen != nil && s.Apply != nil {
		if err := s.Apply(*chosen); err != nil {
			return errSave
		}
	}
	s.profiles = append([]llm.Profile(nil), profiles...)
	s.lists = copyLists(lists)
	s.active = active
	if s.Publish != nil {
		s.Publish(s.sources(context.Background()))
	}
	return nil
}

func (s *Service) sources(ctx context.Context) []domain.BrainSource {
	arion, err := s.listArion(ctx)
	if err != nil && s.Log != nil {
		s.Log.Warn("arion models", "err", err)
	}
	return mergeSources(s.profiles, s.lists, s.active, arion)
}

func mergeSources(profiles []llm.Profile, lists map[string][]string, active string, arion []domain.BrainSource) []domain.BrainSource {
	seen := map[string]bool{}
	var out []domain.BrainSource
	for _, p := range profiles {
		provider := ProviderOf(p)
		seen[provider] = true
		out = append(out, domain.BrainSource{
			ID: "orb:" + provider, Provider: provider, Model: p.Model, BaseURL: p.BaseURL,
			From: "orb", InUse: p.ID == active, Models: append([]string(nil), lists[p.ID]...),
		})
	}
	for _, src := range arion {
		if src.Provider == "chatgpt" || seen[src.Provider] {
			continue
		}
		out = append(out, src)
	}
	return out
}

func choose(profiles []llm.Profile, want string) string {
	if want != "" {
		for _, p := range profiles {
			if p.ID == want {
				return want
			}
		}
	}
	if len(profiles) == 0 {
		return ""
	}
	return profiles[0].ID
}

func splitSource(id string) (from, provider string, ok bool) {
	from, provider, ok = strings.Cut(id, ":")
	if !ok || (from != "orb" && from != "arion") || provider == "" || strings.Contains(provider, ":") {
		return "", "", false
	}
	return from, provider, true
}

// refresh re-reads each saved key's model list. A provider that cannot be
// reached keeps the list and model already stored. Boot does not fail for that.
func (s *Service) refresh(ctx context.Context, profiles []llm.Profile, lists map[string][]string) ([]llm.Profile, map[string][]string, error) {
	if lists == nil {
		lists = map[string][]string{}
	}
	changed := false
	for i := range profiles {
		key, err := s.secret(ctx, profiles[i])
		if err != nil {
			s.debug("model list", "provider", ProviderOf(profiles[i]), "err", err)
			continue
		}
		check := profiles[i]
		if s.ProbeBase != nil {
			if over := s.ProbeBase(ProviderOf(profiles[i])); over != "" {
				check.BaseURL = over
			}
		}
		listed, err := s.listed(ctx, check, key, false)
		if err != nil {
			s.debug("model list", "provider", ProviderOf(profiles[i]), "err", err)
			continue
		}
		lists[profiles[i].ID] = listed
		changed = true
		if len(listed) == 0 || slices.Contains(listed, profiles[i].Model) {
			continue
		}
		next, err := pick(ProviderOf(profiles[i]), "", listed)
		if err != nil || next == "" || next == profiles[i].Model {
			continue
		}
		profiles[i].Model = next
	}
	if changed {
		if err := writeCatalog(s.Dir, profiles, lists); err != nil {
			return profiles, lists, err
		}
	}
	return profiles, lists, nil
}

// listed asks Republic for the provider's models and keeps the chat names.
// probe is set on Connect, where a provider with no list is checked with one
// tiny chat instead. Startup refresh does not spend that chat.
func (s *Service) listed(ctx context.Context, profile llm.Profile, key string, probe bool) ([]string, error) {
	ids, err := models.Catalog(ctx, profile, key, s.Client)
	if err == nil {
		return filterModels(ids), nil
	}
	if !errors.Is(err, models.ErrNoCatalog) || !probe {
		return nil, mapListErr(err)
	}
	if err := models.Probe(ctx, profile, key, s.Client); err != nil {
		return nil, mapListErr(err)
	}
	return nil, nil
}

func (s *Service) secret(ctx context.Context, profile llm.Profile) (string, error) {
	if profile.KeyRef == "" {
		return "", nil
	}
	key, err := s.Keys.Lookup(ctx, profile.KeyRef)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(key), nil
}

func (s *Service) debug(msg string, args ...any) {
	if s.Log != nil {
		s.Log.Debug(msg, args...)
	}
}

func mapListErr(err error) error {
	switch {
	case errors.Is(err, models.ErrKeyRejected):
		return errRejected
	case errors.Is(err, models.ErrUnreachable), errors.Is(err, context.DeadlineExceeded):
		return errReach
	case errors.Is(err, models.ErrModelMissing):
		return errModel
	default:
		return errCheck
	}
}

func copyLists(lists map[string][]string) map[string][]string {
	if len(lists) == 0 {
		return nil
	}
	out := make(map[string][]string, len(lists))
	for id, models := range lists {
		out[id] = append([]string(nil), models...)
	}
	return out
}
