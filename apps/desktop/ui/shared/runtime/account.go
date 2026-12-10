package runtime

// AccountStage is where the AstraFoundry account stands (ADR 025).
type AccountStage string

const (
	// AccountSignedOut has no account; every local feature works.
	AccountSignedOut AccountStage = ""
	// AccountChecking restores a stored sign-in at start.
	AccountChecking AccountStage = "checking"
	// AccountWaiting waits for the browser round trip.
	AccountWaiting AccountStage = "waiting"
	// AccountSignedIn has a profile.
	AccountSignedIn AccountStage = "signed-in"
)

// Account is the user's AstraFoundry account as the window shows it. The
// tokens never reach the UI.
type Account struct {
	Stage AccountStage
	Name  string
	Email string
	// Picture is the profile picture's image bytes, empty when there is
	// none or it did not load.
	Picture []byte
	// Problem is the last failure as a short sentence in the user's
	// language, empty when the last step worked.
	Problem string
}

// AccountActions sign in and out. The host binds them; nil in previews and
// tests that do not need an account.
type AccountActions interface {
	SignIn()
	CancelSignIn()
	SignOut()
}

// Busy reports whether a sign-in or a restore is under way.
func (a Account) Busy() bool { return a.Stage == AccountChecking || a.Stage == AccountWaiting }
