//go:build orbqta

package main

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"slices"
	"strings"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/llm"
	"orb.local/core/memory"
	"orb.local/core/realtime"
	"orb.local/core/task"
	"orb.local/desktop/ui/shared/runtime/preview"
	"orb.local/orbd/infrastructure/hearing"
	"orb.local/orbd/infrastructure/keychain"
	models "orb.local/orbd/infrastructure/llm"
	memoryDisk "orb.local/orbd/infrastructure/memory"
	"orb.local/orbd/infrastructure/realtime/cascade"
	"orb.local/orbd/infrastructure/speech"
)

type secret string

func (s secret) Lookup(context.Context, string) (string, error) { return string(s), nil }

// Each speak action is one pre-segmented utterance. The audio crosses
// SendAudio and the real cloud decoder. No VAD or playback is simulated.
type ear struct {
	key    string
	events chan application.HearingEvent
}

func (e *ear) Open(context.Context, application.Language) (application.HearingStream, error) {
	e.events = make(chan application.HearingEvent, 2)
	return e, nil
}
func (e *ear) Events() <-chan application.HearingEvent { return e.events }
func (e *ear) Close() error                            { return nil }
func (e *ear) Feed(pcm []float32) {
	e.events <- application.HearingEvent{Kind: application.SpeechStarted, At: time.Now()}
	dec := hearing.QTACloudDecoder(hearing.CloudTarget{Provider: "deepseek", APIKey: e.key})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	text, err := dec.Decode(ctx, pcm, "", nil)
	if err != nil || text == "" {
		e.events <- application.HearingEvent{Kind: application.SpeechAbandoned, At: time.Now()}
		return
	}
	e.events <- application.HearingEvent{Kind: application.SpeechFinal, Text: text, At: time.Now()}
}

type trial struct {
	library string
	*preview.Orb
	work          *worker
	delivery      string
	deliveryAudio bool
	model         llm.Model
	ear           ear
	voice         speech.DeepSeekTTS
	rt            *realtime.Runtime
	turns         []domain.Turn
	stats         measures
	err           error
}
type measures struct {
	Submitted                                      bool
	Dispatches, WorkerEnds                         int32
	TaskState                                      string
	Voice                                          bool
	FirstTextMS, FirstAudioMS, ReplyMS, AudioBytes int64
}

func credential(ctx context.Context) (string, error) {
	if os.Getenv("ORB_IT") != "1" {
		return "", errors.New("requires ORB_IT=1")
	}
	key := os.Getenv("DEEPSEEK_API_KEY")
	if key == "" {
		key, _ = (&keychain.Store{}).Lookup(ctx, "brain/deepseek")
	}
	if key == "" {
		return "", errors.New("missing DeepSeek credential")
	}
	return key, nil
}

func newTrial(lang application.Language, fresh bool) (*trial, error) {
	key, err := credential(context.Background())
	if err != nil {
		return nil, err
	}
	// Same registry and credential boundary as dispatchbench.
	registry, err := models.NewRegistry([]llm.Profile{{ID: "deepseek", Kind: llm.OpenAICompatible, BaseURL: speech.DeepSeekBaseURL, Model: "deepseek-flash", KeyRef: "brain/deepseek"}}, secret(key), nil)
	if err != nil {
		return nil, err
	}
	m, err := registry.Model("deepseek")
	if err != nil {
		return nil, err
	}
	o := preview.New(lang, fresh)
	o.Static = true
	if !fresh {
		o.Listen(false)
	}
	return &trial{Orb: o, model: m, ear: ear{key: key}, voice: speech.DeepSeekTTS{APIKey: key}}, nil
}
func (t *trial) Snapshot() application.State {
	s := t.Orb.Snapshot()
	s.Conversation = t.turns
	if t.work != nil && t.work.manager != nil {
		s.Tasks = t.work.manager.List()
		slices.Reverse(s.Tasks)
	}
	return s
}
func (t *trial) close() {
	t.delivery, t.deliveryAudio = "", false
	if t.rt != nil {
		t.rt.Close()
		t.rt = nil
	}
}
func (t *trial) Listen(on bool)  { t.close(); t.Orb.Listen(on) }
func (t *trial) Say(text string) { t.err = t.submit(text, false) }

func (t *trial) submit(text string, spoken bool) error {
	s := t.Snapshot()
	listening := s.Voice.Phase != domain.VoiceOff
	if !s.Onboarded || spoken && !listening {
		return nil
	}
	lang := s.Settings.Language
	voice := "stella"
	if lang == application.English {
		voice = "tide"
	}
	if t.rt == nil {
		p := cascade.NewCustom(t.model, &t.ear, t.voice)
		cfg := realtime.Config{Language: string(lang), Voice: voice, TextOnly: !listening}
		var mgr task.Manager
		opts := realtime.RuntimeOptions{Owner: "trial", Profile: realtime.Profile{Language: string(lang), Model: "deepseek-flash", Screen: "off"}}
		if t.work != nil {
			p.SetPageLine(func() string {
				page := t.Orb.Snapshot().Page
				if page.Path == "" || page.Path == "/" {
					return ""
				}
				return "Open page: " + page.Title + " (" + page.Path + ")."
			})
			mgr = t.work.manager
			opts.Cwd = t.work.dir
			opts.Profile.Hands = []string{"OpenCode"}
		}
		if t.library != "" {
			disk, err := memoryDisk.Open(t.library)
			if err != nil {
				return errors.New("trial library unavailable")
			}
			svc := memory.Service{Store: disk}
			cfg.Instructions, err = svc.Preferences(context.Background(), memory.DefaultLibrary)
			if err != nil {
				return errors.New("could not load preferences")
			}
			opts.OptionalTools = map[string]realtime.ToolHandler{memory.ToolName: svc.Tool(memory.DefaultLibrary)}
		}
		rt, err := realtime.OpenRuntime(context.Background(), p, cfg, mgr, opts)
		if err != nil {
			return errors.New("runtime unavailable")
		}
		t.rt = rt
	}
	ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
	defer cancel()
	var pcm []byte
	if spoken {
		audio, err := t.voice.Speak(ctx, text, lang, voice)
		if err != nil {
			return errors.New("input synthesis failed")
		}
		var samples []float32
		for part := range audio {
			samples = append(samples, part...)
		}
		pcm = pcm16(samples)
		if len(pcm) == 0 {
			return errors.New("empty input audio")
		}
	}
	start := time.Now()
	t.stats = measures{Submitted: true, Voice: spoken}
	if spoken {
		if err := t.rt.SendAudio(pcm); err != nil {
			return errors.New("audio input failed")
		}
	} else if err := t.rt.SendText(text); err != nil {
		return errors.New("text input failed")
	}
	var reply strings.Builder
	var heard string
	for {
		select {
		case <-ctx.Done():
			return errors.New("turn timed out")
		case ev, ok := <-t.rt.Events():
			if !ok {
				return errors.New("session closed")
			}
			if ev.DeliveryID != "" {
				t.acceptDelivery(ev)
				continue
			}
			ms := time.Since(start).Milliseconds()
			switch ev.Kind {
			case realtime.SpeechStopped:
				if ev.Abandoned {
					return errors.New("no speech recognized")
				}
			case realtime.TranscriptFinal:
				heard = ev.Text
			case realtime.ResponseText:
				if reply.Len() == 0 && ev.Text != "" {
					t.stats.FirstTextMS = ms
				}
				reply.WriteString(ev.Text)
			case realtime.ResponseAudio:
				if t.stats.AudioBytes == 0 {
					// The panel drains PCM into a simulated sink. Without a receipt
					// the runtime correctly holds announcements behind playback.
					if err := t.rt.PlaybackStarted(ev.ResponseID); err != nil {
						return err
					}
					t.stats.FirstAudioMS = ms
				}
				t.stats.AudioBytes += int64(len(ev.Audio))
			case realtime.Error:
				return errors.New("turn failed")
			case realtime.ResponseDone:
				if ev.Interrupted || reply.Len() == 0 {
					return errors.New("incomplete reply")
				}
				if t.stats.AudioBytes > 0 {
					if err := t.rt.PlaybackCompleted(ev.ResponseID); err != nil {
						return err
					}
				}
				if spoken {
					if heard == "" || t.stats.AudioBytes == 0 {
						return errors.New("incomplete audio")
					}
					text = heard
				}
				t.stats.ReplyMS = ms
				t.turns = append(t.turns, domain.Turn{ID: domain.TurnID("u" + start.String()), At: start, Text: text, Typed: !spoken, Speaker: domain.SpeakerUser, Done: true}, domain.Turn{ID: domain.TurnID("a" + start.String()), At: time.Now(), Text: reply.String(), Speaker: domain.SpeakerOrb, Done: true})
				return nil
			}
		}
	}
}

// Convert the synthesizer's 24 kHz samples to 16 kHz mono PCM16.
func pcm16(src []float32) []byte {
	out := make([]byte, len(src)/3*4)
	for i := 0; i < len(out)/4; i++ {
		a, b, c := src[3*i], src[3*i+1], src[3*i+2]
		for j, v := range [2]float32{(2*a + b) / 3, (b + 2*c) / 3} {
			binary.LittleEndian.PutUint16(out[i*4+j*2:], uint16(int16(max(-1, min(1, v))*32767)))
		}
	}
	return out
}

// Poll only the realtime delivery stream. A worker's raw text cannot
// substitute for the answer Orb actually delivered to the user.
func (t *trial) poll() {
	if t.work == nil || t.rt == nil {
		return
	}
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-timer.C:
			return
		case ev, ok := <-t.rt.Events():
			if !ok {
				return
			}
			if t.acceptDelivery(ev) {
				return
			}
		}
	}
}

func (t *trial) acceptDelivery(ev realtime.Event) bool {
	if ev.DeliveryID == "" {
		return false
	}
	switch ev.Kind {
	case realtime.ResponseAudio:
		if !t.deliveryAudio && len(ev.Audio) > 0 {
			t.deliveryAudio = true
			if err := t.rt.PlaybackStarted(ev.ResponseID); err != nil {
				t.err = err
			}
		}
	case realtime.ResponseText:
		t.delivery += ev.Text
	case realtime.ResponseDone:
		if !ev.Interrupted && t.deliveryAudio {
			if err := t.rt.PlaybackCompleted(ev.ResponseID); err != nil {
				t.err = err
			}
		}
		spoken := 0
		if t.deliveryAudio {
			spoken = len(t.delivery)
		}
		t.deliveryAudio = false
		if !ev.Interrupted && t.delivery != "" {
			now := time.Now()
			t.turns = append(t.turns, domain.Turn{ID: domain.TurnID("d" + now.String()), ResultTaskID: ev.ResultTaskID(), Spoken: spoken, At: now, Speaker: domain.SpeakerOrb, Text: t.delivery, Done: true})
		}
		t.delivery = ""
		return true
	}
	return false
}
