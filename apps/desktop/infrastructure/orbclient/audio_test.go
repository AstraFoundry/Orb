package orbclient

import (
	"context"
	"testing"

	"orb.local/core/application"
)

type promptMic struct {
	life context.Context
	ask  context.Context
}

func (m *promptMic) Start(ctx context.Context, _ func([]float32)) error {
	m.life = ctx
	return nil
}

func (m *promptMic) RequestMicrophone(ctx context.Context) error {
	m.ask = ctx
	return nil
}

func (m *promptMic) Play([]float32)             {}
func (m *promptMic) Flush()                     {}
func (m *promptMic) Playing() bool              { return false }
func (m *promptMic) Stop() error                { return nil }
func (m *promptMic) Levels() application.Levels { return application.Levels{} }

type gainMic struct {
	promptMic
	gain float32
}

func (m *gainMic) SetPlaybackGain(gain float32) { m.gain = gain }

func TestPlaybackGainReachesTheDevice(t *testing.T) {
	mic := &gainMic{}
	audio := &hostAudio{device: mic}
	audio.setGain(0.25)
	if mic.gain != 0.25 {
		t.Fatalf("gain = %v", mic.gain)
	}
	audio.setGain(1)
	if mic.gain != 1 {
		t.Fatalf("restored gain = %v", mic.gain)
	}
}

func TestMicrophoneOutlivesTheStartAction(t *testing.T) {
	peer, stopPeer := context.WithCancel(context.Background())
	defer stopPeer()
	action, cancelAction := context.WithCancel(context.Background())
	mic := &promptMic{}
	audio := &hostAudio{
		peer:     &connection{ctx: peer},
		newAudio: func() application.AudioDuplex { return mic },
	}
	if err := audio.start(action); err != nil {
		t.Fatal(err)
	}
	cancelAction()
	if mic.ask.Err() == nil {
		t.Fatal("permission prompt must follow the start action")
	}
	if mic.life.Err() != nil {
		t.Fatal("closing the start action closed the microphone")
	}
	stopPeer()
	if mic.life.Err() == nil {
		t.Fatal("microphone should close with the connection")
	}
}
