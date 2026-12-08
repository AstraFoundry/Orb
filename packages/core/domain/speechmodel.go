package domain

// SpeechModelState is where Orb's speech recognition model stands.
type SpeechModelState string

const (
	// SpeechModelMissing: not on this Mac yet; InstallSpeechModel fetches it.
	SpeechModelMissing SpeechModelState = "missing"
	// SpeechModelDownloading and SpeechModelVerifying: being installed.
	SpeechModelDownloading SpeechModelState = "downloading"
	SpeechModelVerifying   SpeechModelState = "verifying"
	// SpeechModelReady: installed and verified, from Orb's own store or reused.
	SpeechModelReady SpeechModelState = "ready"
	// SpeechModelFailed: installing failed; Problem says why, plainly.
	SpeechModelFailed SpeechModelState = "failed"
)

// SpeechModel is the recognition model Orb hears with: Qwen3-ASR 1.7B,
// run by the speech.cpp worker as Arion runs it (Arion ADR 020).
type SpeechModel struct {
	ID        string
	Name      string
	SizeBytes int64
	State     SpeechModelState
	// Done and Total are the bytes downloaded while downloading.
	Done, Total int64
	// From is where the verified files are: "orb" (Orb's own model store)
	// or "arion" (Arion's, reused in place, nothing downloaded).
	From    string
	Problem string
}
