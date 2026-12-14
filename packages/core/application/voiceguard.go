package application

// VoiceGuard is local to the device that owns the microphone. Neither
// recordings nor speaker embeddings belong to the daemon's State.
type VoiceGuard interface {
	Status() VoiceGuardStatus
	Record()
	Cancel()
	Remove(id int)
	Trust(id int, trusted bool)
	RequireTrusted(bool)
	RequireWake(bool)
	Retry()
}

type Voiceprint struct {
	ID      int
	Trusted bool
}

type VoiceGuardStatus struct {
	Profiles                               []Voiceprint
	Restricted, Wake                       bool
	Preparing, Recording, Active, Awakened bool
	Seconds                                int
	Problem                                VoiceGuardProblem
}

type VoiceGuardProblem string

const (
	GuardModel  VoiceGuardProblem = "model"
	GuardMic    VoiceGuardProblem = "microphone"
	GuardSample VoiceGuardProblem = "sample"
	GuardSave   VoiceGuardProblem = "save"
	GuardLoad   VoiceGuardProblem = "load"
)
