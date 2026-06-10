// Package gate turns the noisy stream of raw Utterances coming out of a
// backend into a stream of complete user utterances. See ADR-001 for the
// rationale and definition of "complete".
package gate

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/akostibas/voice-mode-skill/internal/backend"
)

// annotation matches whisper-style [BLANK_AUDIO]/[Music]/[typing] and
// pointy-bracket <cough>/<laughter> tokens. Removing these and checking
// for alphanumerics tells us whether the chunk contained any real speech.
var annotation = regexp.MustCompile(`\[[^\]]*\]|<[^>]*>|\([^)]*\)`)

var alnum = regexp.MustCompile(`[\p{L}\p{N}]`)

// isAnnotationOnly reports whether s contains no real speech once
// bracketed annotations are stripped.
func isAnnotationOnly(s string) bool {
	stripped := annotation.ReplaceAllString(s, "")
	return !alnum.MatchString(stripped)
}

// PrimarySpeaker is the diarization label the daemon treats as the user.
// Backends that report SupportsSpeakers() == true must use this label for
// the human at the microphone.
const PrimarySpeaker = "S1"

// annotationToken returns the inner label of a single [...] or <...>
// annotation, e.g. "[BLANK_AUDIO]" -> "BLANK_AUDIO", "<cough>" -> "cough".
// Whitespace inside the brackets is collapsed. Empty/garbled returns "".
func annotationToken(s string) string {
	s = strings.TrimSpace(s)
	if len(s) < 2 {
		return ""
	}
	if (s[0] == '[' && s[len(s)-1] == ']') || (s[0] == '<' && s[len(s)-1] == '>') || (s[0] == '(' && s[len(s)-1] == ')') {
		inner := strings.TrimSpace(s[1 : len(s)-1])
		return strings.Join(strings.Fields(inner), "_")
	}
	return ""
}

// annoRun is one entry in the run-length-encoded annotation history.
type annoRun struct {
	label string
	count int
}

// formatAnnotations renders the collapsed history as " [foo×3, bar×1]".
// Returns "" when the history is empty.
func formatAnnotations(runs []annoRun) string {
	if len(runs) == 0 {
		return ""
	}
	parts := make([]string, 0, len(runs))
	for _, r := range runs {
		if r.count == 1 {
			parts = append(parts, r.label)
		} else {
			parts = append(parts, fmt.Sprintf("%s×%d", r.label, r.count))
		}
	}
	return " [" + strings.Join(parts, ", ") + "]"
}

// pushAnnotation appends or extends the run-length history.
func pushAnnotation(runs []annoRun, label string) []annoRun {
	if label == "" {
		return runs
	}
	if n := len(runs); n > 0 && runs[n-1].label == label {
		runs[n-1].count++
		return runs
	}
	return append(runs, annoRun{label: label, count: 1})
}

// Run consumes raw Utterances and emits one complete utterance string per
// detected user utterance boundary. Closes out when in is closed.
//
// hasSpeakers tells the gate whether to filter on PrimarySpeaker. When
// false, Speaker is ignored (whisper does not diarize).
//
// Algorithm (see ADR-001 for full rationale):
//
//  1. Strip leading/trailing whitespace from each raw Text.
//  2. Annotation-only chunks ([BLANK_AUDIO], [typing], <cough>, ...) are
//     collected into a run-length-encoded history but do NOT trigger
//     delivery on their own. The first annotation that arrives *after*
//     real-text has been buffered closes the utterance: the buffered
//     text plus the formatted history are emitted as one line.
//  3. Real-text chunks replace the buffer (because successive rolling-
//     window transcriptions converge to the fullest version of the same
//     utterance).
//  4. On channel close, any remaining buffered text is flushed (covers
//     backend exit mid-utterance). Trailing annotations with no real-text
//     to attach to are dropped — they have nothing to deliver.
func Run(in <-chan backend.Utterance, hasSpeakers bool) <-chan string {
	out := make(chan string)
	go func() {
		defer close(out)
		var buffer string
		var history []annoRun
		for u := range in {
			if hasSpeakers && u.Speaker != PrimarySpeaker {
				continue
			}
			text := strings.TrimSpace(u.Text)
			if text == "" {
				continue
			}
			if isAnnotationOnly(text) {
				history = pushAnnotation(history, annotationToken(text))
				if buffer != "" {
					out <- buffer + formatAnnotations(history)
					buffer = ""
					history = nil
				}
				continue
			}
			buffer = text
		}
		if buffer != "" {
			out <- buffer + formatAnnotations(history)
		}
	}()
	return out
}
