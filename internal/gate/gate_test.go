package gate

import (
	"testing"

	"github.com/akostibas/voice-mode-skill/internal/backend"
)

func collect(in []backend.Utterance, hasSpeakers bool) []string {
	ch := make(chan backend.Utterance, len(in))
	for _, u := range in {
		ch <- u
	}
	close(ch)
	var got []string
	for s := range Run(ch, hasSpeakers) {
		got = append(got, s)
	}
	return got
}

func TestAnnotationOnlySuppressed(t *testing.T) {
	got := collect([]backend.Utterance{
		{Text: "[BLANK_AUDIO]"},
		{Text: " [typing]"},
		{Text: "<cough>"},
		{Text: "(clears throat)"},
	}, false)
	if len(got) != 0 {
		t.Fatalf("expected no output, got %v", got)
	}
}

func TestMixedLineFlushes(t *testing.T) {
	got := collect([]backend.Utterance{
		{Text: " hello <cough> world"},
		{Text: " [BLANK_AUDIO]"},
	}, false)
	want := []string{"hello <cough> world [BLANK_AUDIO]"}
	if len(got) != 1 || got[0] != want[0] {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestRollingWindowConvergesToLatest(t *testing.T) {
	// Mirrors empirical whisper-stream output: each new line is a fresh,
	// fuller transcription of the same utterance. The gate must emit the
	// most recent — not the first, not a concatenation. The trailing
	// [BLANK_AUDIO] that closes the utterance is itself attached as a
	// 1-entry annotation tail.
	got := collect([]backend.Utterance{
		{Text: " Hello?"},
		{Text: " Hello? 1, 2, 3, 4."},
		{Text: " Hello? One, two, three, four."},
		{Text: " [BLANK_AUDIO]"},
	}, false)
	want := "Hello? One, two, three, four. [BLANK_AUDIO]"
	if len(got) != 1 || got[0] != want {
		t.Fatalf("got %v, want [%q]", got, want)
	}
}

func TestTwoUtterancesSplitByBlank(t *testing.T) {
	got := collect([]backend.Utterance{
		{Text: " first utterance"},
		{Text: " [BLANK_AUDIO]"},
		{Text: " second utterance"},
		{Text: " [BLANK_AUDIO]"},
	}, false)
	want := []string{"first utterance [BLANK_AUDIO]", "second utterance [BLANK_AUDIO]"}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestFinalFlushOnClose(t *testing.T) {
	// Backend exits while user is still mid-utterance — no trailing
	// [BLANK_AUDIO] to trigger the boundary. The gate must flush on
	// channel close so the last utterance is not lost.
	got := collect([]backend.Utterance{
		{Text: " trailing utterance"},
	}, false)
	if len(got) != 1 || got[0] != "trailing utterance" {
		t.Fatalf("got %v, want [trailing utterance]", got)
	}
}

func TestAnnotationsAccumulateAndCollapse(t *testing.T) {
	// Between deliveries, a stream of annotations accumulates and is
	// run-length-encoded onto the next real utterance.
	got := collect([]backend.Utterance{
		{Text: " first"},
		{Text: " [BLANK_AUDIO]"}, // closes "first" with [BLANK_AUDIO]
		{Text: " [BLANK_AUDIO]"}, // accumulates 1
		{Text: " [BLANK_AUDIO]"}, // accumulates 2
		{Text: " [typing]"},      // new run
		{Text: " [typing]"},      // run +1
		{Text: " [BLANK_AUDIO]"}, // new run
		{Text: " second"},
		{Text: " [BLANK_AUDIO]"}, // closes "second"
	}, false)
	want := []string{
		"first [BLANK_AUDIO]",
		"second [BLANK_AUDIO]×2, typing×2, BLANK_AUDIO×2]",
	}
	// formatAnnotations renders the closing [BLANK_AUDIO] as part of the
	// list, so the second utterance's tail collapses BLANK×2 + typing×2 +
	// BLANK×1 (accumulated since first delivery) plus the closing BLANK.
	// Expected: BLANK_AUDIO×2, typing×2, BLANK_AUDIO×2
	if len(got) != 2 {
		t.Fatalf("expected 2 lines, got %v", got)
	}
	if got[0] != want[0] {
		t.Errorf("got[0]=%q, want %q", got[0], want[0])
	}
	if got[1] != "second [BLANK_AUDIO×2, typing×2, BLANK_AUDIO×2]" {
		t.Errorf("got[1]=%q, want %q", got[1], "second [BLANK_AUDIO×2, typing×2, BLANK_AUDIO×2]")
	}
}

func TestSpeakerFilterPrimaryOnly(t *testing.T) {
	got := collect([]backend.Utterance{
		{Text: "primary speaks", Speaker: "S1"},
		{Text: "[BLANK_AUDIO]", Speaker: "S1"},
		{Text: "secondary speaks", Speaker: "S2"},
		{Text: "[BLANK_AUDIO]", Speaker: "S2"},
		{Text: "primary again", Speaker: "S1"},
		{Text: "[BLANK_AUDIO]", Speaker: "S1"},
	}, true)
	want := []string{"primary speaks [BLANK_AUDIO]", "primary again [BLANK_AUDIO]"}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestSpeakerFilterOffWhenUnsupported(t *testing.T) {
	got := collect([]backend.Utterance{
		{Text: "whisper output", Speaker: ""},
		{Text: "[BLANK_AUDIO]", Speaker: ""},
	}, false)
	if len(got) != 1 || got[0] != "whisper output [BLANK_AUDIO]" {
		t.Fatalf("got %v, want [whisper output [BLANK_AUDIO]]", got)
	}
}
