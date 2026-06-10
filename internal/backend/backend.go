// Package backend defines the contract every speech-to-text engine must
// implement. Backends produce raw Utterance values; the daemon's gate
// decides which ones become user-facing complete utterances.
package backend

import "context"

// Utterance is one raw chunk from a backend. For backends that do
// rolling-window re-transcription (whisper.cpp), Text may overlap with
// previous Utterances — the gate handles deduplication. For backends that
// emit clean per-segment text (Speechmatics), Text is a single segment.
//
// Speaker is the diarization label ("S1", "S2", ...) when the backend
// supports speakers; otherwise it is the empty string and the daemon's
// speaker filter is a no-op.
type Utterance struct {
	Text    string
	Speaker string
}

// Backend is one speech-to-text engine. Implementations stream Utterances
// on the returned channel until ctx is cancelled or the underlying engine
// exits, then close the channel.
type Backend interface {
	// Name identifies the backend in logs and CLI flags ("whisper",
	// "speechmatics", ...).
	Name() string

	// SupportsSpeakers reports whether emitted Utterances carry a
	// non-empty Speaker label. The daemon uses this to decide whether
	// to apply the primary-speaker filter.
	SupportsSpeakers() bool

	// Start launches the engine and returns a channel of raw utterances.
	// The channel is closed when the engine exits (normally or on error).
	// Cancelling ctx must terminate the engine and any child processes
	// promptly.
	Start(ctx context.Context) (<-chan Utterance, error)
}
