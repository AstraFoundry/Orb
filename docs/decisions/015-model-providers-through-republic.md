# ADR 015: Language models through Republic, as Arion does

## Title

Orb's daemon talks to language models through AstraFoundry's Republic library, pinned to the version Arion uses. A provider's model list is fetched from the provider, and the user picks a model from it. Nobody types a model name.

## Status

Accepted

## Context

- **Hand-written duplicates.** Orb had its own Chat Completions, Messages, and Gemini adapters. It also had a key probe that spent a chat request, and a hand-picked default model per provider.
- **A typed model field.** Onboarding and Settings asked the user to type a model name. A typo or a retired name failed only at the first reply.
- **A better reference.** Arion already solves all of this with Republic:
  - `ListModels` checks a key at no chat cost;
  - wire formats per provider (Responses, Chat Completions, Messages, Gemini);
  - a filter and fast-tier default logic in `cloudpolish/models.go`.

  Arion uses Republic in production and keeps it up to date. Following [CLAUDE.md](../../CLAUDE.md) rule 5, Orb reuses it instead of keeping a weaker copy.

## Decision

1. **Republic pin.** `apps/orbd` depends on `github.com/AstraFoundry/republic` at the commit Arion pins. Orb moves the pin when Arion moves it.
2. **Model list.**
   - `Connect` validates a key with `ListModels`. Only a provider with no list gets one tiny chat request.
   - The list is filtered like Arion's: preview, experimental, realtime, audio, TTS, image, transcription, embedding, search, and vision models are dropped.
   - The default comes from Arion's tier order: GPT Luna then mini, Claude Haiku, DeepSeek Flash, Gemini Flash-Lite then Flash, and the OpenRouter equivalents. An alias comes before its dated snapshot.
3. **Model choice.**
   - `BrainSource.Models` carries the list. The desktop shows it as a dropdown on the source in use.
   - `SetBrainModel` accepts only a listed name. Lists refresh quietly on start from stored keys.
   - A static name is used only when a list is empty.
4. **One adapter.** Orb's `llm.Model` is implemented over Republic's `ChatModel`, and every brain profile goes through it. The old hand-written adapters are deleted.
5. **Keys and sign-in.**
   - Keys come from Orb's own keychain items (`brain/<provider>`) as `ProviderConfig.APIKey`, never from environment variables.
   - *(Amended by [ADR 016](016-unified-models-and-qwen3-tts.md)):* Orb now offers an opt-in ChatGPT OAuth subscription mode under OpenAI in the LLM tab, ported from Arion's PKCE loopback flow (`oauthloopback` + `brain/chatgpt` refresh token + Republic `codex` provider with `originator: orb`). Orb still never reads Arion's own ChatGPT refresh token (`arion:chatgpt`).

## Consequences

- **Model names stay current.** New provider models appear without an Orb release, and a retired name can no longer be chosen.
- **Fixes come from Arion's side.** Wire-format fixes and new providers arrive through the Republic pin instead of Orb's own code.
- **A fast default.** The default is Arion's fast tier, which favours reply latency for voice. A user who wants a stronger model picks one from the list.
- **Schema-shaped output.** `llm.Request` has no schema field, so Republic's `output_schema` is not used. Structured output stays a tool-call argument.
- **Coupled to Arion's pin.** Upgrading Republic means following Arion's pin, or recording here why Orb diverges.

## Alternatives considered

- **Keep the hand-written adapters and add listing.** That duplicates Republic, with fewer providers and fewer tests, and two codebases would drift apart.
- **Free-text model name with validation.** This still makes the user know model ids, and fails late.
- **Depend on Arion's `cloudpolish` package directly.** It is desktop app code, not a library. Republic is the shared layer, and Orb ports only the small tier and filter logic.

## References

- Arion: `apps/desktop/infrastructure/cloudpolish/{provider,models,completion,service}.go`
- Orb: `apps/orbd/infrastructure/brain/`, `apps/orbd/infrastructure/llm/`
- [Backend docs](../backend/README.md)
