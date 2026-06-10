// Package whisper implements the voice-mode Backend by shelling out to
// whisper.cpp's `whisper-stream` binary. The engine's stdout is ANSI-escape
// garbage (it does in-place line redraws); the clean, line-per-chunk stream
// only comes out of the `--file` output. We point that at a temp file and
// tail it.
package whisper

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"

	"github.com/akostibas/voice-mode-skill/internal/backend"
)

// Options configures the whisper-stream subprocess. Zero values fall back
// to defaults that match the engine's own defaults where reasonable.
type Options struct {
	// ModelPath is the path to a ggml-*.bin whisper model. Required.
	ModelPath string
	// StepMs is the audio step size in ms (default 2000).
	StepMs int
	// LengthMs is the rolling-window buffer length in ms (default 8000).
	LengthMs int
	// VADThreshold is the voice-activity threshold (default 0.6).
	VADThreshold float64
	// Language is the spoken-language hint (default "en").
	Language string
	// KeepContext passes -kc to whisper-stream. Carries text context
	// across the rolling window so utterances longer than LengthMs
	// retain their beginning instead of having it roll off the buffer.
	KeepContext bool
	// RawLogPath, if set, is used instead of a temp file for whisper's
	// `-f` output. The file is created/truncated on Start and kept
	// around after exit for debugging. When empty, a temp file is used
	// and removed on exit.
	RawLogPath string
}

func (o *Options) withDefaults() Options {
	out := *o
	if out.StepMs == 0 {
		out.StepMs = 2000
	}
	if out.LengthMs == 0 {
		out.LengthMs = 8000
	}
	if out.VADThreshold == 0 {
		out.VADThreshold = 0.6
	}
	if out.Language == "" {
		out.Language = "en"
	}
	return out
}

type whisperBackend struct {
	opts Options
}

// New constructs a Whisper backend. ModelPath must be set; the rest take
// reasonable defaults if zero.
func New(opts Options) (backend.Backend, error) {
	if opts.ModelPath == "" {
		return nil, errors.New("whisper: ModelPath is required")
	}
	if _, err := os.Stat(opts.ModelPath); err != nil {
		return nil, fmt.Errorf("whisper: model not readable: %w", err)
	}
	if _, err := exec.LookPath("whisper-stream"); err != nil {
		return nil, fmt.Errorf("whisper: whisper-stream binary not on PATH (brew install whisper-cpp)")
	}
	if _, err := exec.LookPath("tail"); err != nil {
		return nil, fmt.Errorf("whisper: tail binary not on PATH")
	}
	return &whisperBackend{opts: opts.withDefaults()}, nil
}

func (w *whisperBackend) Name() string           { return "whisper" }
func (w *whisperBackend) SupportsSpeakers() bool { return false }

func (w *whisperBackend) Start(ctx context.Context) (<-chan backend.Utterance, error) {
	// Raw-output temp file: whisper-stream appends one line per --step
	// to it, we tail it for clean line-oriented reads.
	rawPath := w.opts.RawLogPath
	if rawPath == "" {
		rawFile, err := os.CreateTemp("", "voice-mode-whisper-*.log")
		if err != nil {
			return nil, fmt.Errorf("whisper: create raw tmpfile: %w", err)
		}
		rawPath = rawFile.Name()
		_ = rawFile.Close()
	} else {
		// Caller-specified path: create/truncate so we start clean.
		f, err := os.Create(rawPath)
		if err != nil {
			return nil, fmt.Errorf("whisper: create raw log %s: %w", rawPath, err)
		}
		_ = f.Close()
	}

	// Internal context: cancels when ctx cancels OR when the whisper
	// subprocess exits on its own (so the tail subprocess and reader
	// goroutine wind down together).
	runCtx, cancel := context.WithCancel(ctx)

	args := []string{
		"-m", w.opts.ModelPath,
		"-f", rawPath,
		"--step", strconv.Itoa(w.opts.StepMs),
		"--length", strconv.Itoa(w.opts.LengthMs),
		"--vad-thold", strconv.FormatFloat(w.opts.VADThreshold, 'f', 2, 64),
		"-l", w.opts.Language,
	}
	if w.opts.KeepContext {
		args = append(args, "-kc")
	}
	whisperCmd := exec.CommandContext(runCtx, "whisper-stream", args...)
	whisperCmd.Stdout = io.Discard
	whisperCmd.Stderr = io.Discard

	// `-n +1` means "from line 1"; `-F` follows the file and reopens on
	// rotation (safer than `-f` even though we don't rotate here).
	tailCmd := exec.CommandContext(runCtx, "tail", "-n", "+1", "-F", rawPath)
	tailStdout, err := tailCmd.StdoutPipe()
	if err != nil {
		cancel()
		os.Remove(rawPath)
		return nil, fmt.Errorf("whisper: tail StdoutPipe: %w", err)
	}
	tailCmd.Stderr = io.Discard

	if err := whisperCmd.Start(); err != nil {
		cancel()
		os.Remove(rawPath)
		return nil, fmt.Errorf("whisper: start whisper-stream: %w", err)
	}
	if err := tailCmd.Start(); err != nil {
		_ = whisperCmd.Process.Kill()
		cancel()
		os.Remove(rawPath)
		return nil, fmt.Errorf("whisper: start tail: %w", err)
	}

	// Whisper-exit watcher: if the engine dies (crash, OOM, user-driven
	// stop), cancel runCtx so the tail subprocess and reader goroutine
	// both wind down — otherwise tail would keep reading from a dead
	// file forever and the channel would never close.
	go func() {
		_ = whisperCmd.Wait()
		cancel()
	}()

	out := make(chan backend.Utterance)
	go func() {
		defer close(out)
		defer func() {
			// Make sure both children are reaped and the temp file
			// is gone, even on the cancel-cascade path.
			cancel()
			_ = tailCmd.Wait()
			// Only auto-clean temp files (when the caller didn't
			// supply a path). Caller-owned paths stick around for
			// debugging.
			if w.opts.RawLogPath == "" {
				_ = os.Remove(rawPath)
			}
		}()

		scanner := bufio.NewScanner(tailStdout)
		// whisper lines are short; the default 64KB buffer is plenty.
		for scanner.Scan() {
			select {
			case <-runCtx.Done():
				return
			case out <- backend.Utterance{Text: scanner.Text()}:
			}
		}
	}()

	return out, nil
}
