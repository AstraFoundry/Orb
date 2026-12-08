package brain

import "errors"

// These sentences are shown to the user. They never include a key, a URL
// query, or a provider response body.
var (
	errProvider    = errors.New("That language model provider is not supported.")
	errKeyRequired = errors.New("An API key is required.")
	errBase        = errors.New("A base URL is required.")
	errBaseInvalid = errors.New("That base URL is not valid.")
	errRejected    = errors.New("That API key was rejected.")
	errModel       = errors.New("That model is not available.")
	errReach       = errors.New("Could not reach the language model.")
	errCheck       = errors.New("The language model could not be checked.")
	errSave        = errors.New("The language model could not be saved.")
	errKeySave     = errors.New("The key could not be saved.")
	errChatGPT     = errors.New("ChatGPT sign-in cannot be reused.")
	errNoKey       = errors.New("That language model has no API key.")
	errNotSetup    = errors.New("That language model is not set up.")
)
