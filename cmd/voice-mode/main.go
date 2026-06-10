// voice-mode is the daemon and CLI for the voice-mode skill. It runs a
// speech-to-text backend, gates raw chunks into complete utterances, and
// appends them to a log file that Claude Code tails via the Monitor tool.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/akostibas/voice-mode-skill/internal/backend"
	"github.com/akostibas/voice-mode-skill/internal/backend/whisper"
	"github.com/akostibas/voice-mode-skill/internal/daemon"
)

// version is set via -ldflags "-X main.version=..." in the Makefile.
var version = "dev"

const (
	defaultLogPath  = "/tmp/voice-mode.log"
	defaultPidPath  = "/tmp/voice-mode.pid"
	defaultGraceMs  = 3000
	defaultModelEnv = "VOICE_MODE_WHISPER_MODEL"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "start":
		os.Exit(runStart(os.Args[2:]))
	case "stop":
		os.Exit(runStop(os.Args[2:]))
	case "status":
		os.Exit(runStatus(os.Args[2:]))
	case "--version", "-v", "version":
		fmt.Println(version)
	case "--help", "-h", "help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand: %s\n\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `voice-mode — hands-free dictation daemon for Claude Code

Usage:
  voice-mode start [flags]   Start the daemon (foreground; run with & for background)
  voice-mode stop            Stop the running daemon
  voice-mode status          Print the running daemon's PID and log path, if any
  voice-mode --version       Print the binary version

Run 'voice-mode start --help' for backend-specific flags.
`)
}

func runStart(args []string) int {
	fs := flag.NewFlagSet("start", flag.ContinueOnError)
	backendName := fs.String("backend", "whisper", "speech-to-text backend (whisper)")
	logPath := fs.String("log", defaultLogPath, "append-only utterance log (Monitor tails this)")
	pidPath := fs.String("pid", defaultPidPath, "PID lock file")
	ownerPID := fs.Int("owner-pid", 0, "if non-zero, exit cleanly when this PID dies")
	modelPath := fs.String("model", os.Getenv(defaultModelEnv), "whisper model path (or $"+defaultModelEnv+")")
	stepMs := fs.Int("step", 2000, "whisper audio step size (ms)")
	lengthMs := fs.Int("length", 8000, "whisper rolling-window length (ms)")
	vad := fs.Float64("vad", 0.6, "whisper voice-activity threshold")
	language := fs.String("language", "en", "spoken-language hint")
	keepContext := fs.Bool("keep-context", false, "carry whisper text context across buffer slides (helps preserve start of long utterances but risks repetition-loop failure mode)")
	rawLog := fs.String("raw-log", "", "(debug) keep whisper's raw -f output at this path instead of a temp file")

	if err := fs.Parse(args); err != nil {
		return 2
	}

	b, err := buildBackend(*backendName, *modelPath, *stepMs, *lengthMs, *vad, *language, *rawLog, *keepContext)
	if err != nil {
		fmt.Fprintf(os.Stderr, "voice-mode: %v\n", err)
		return 1
	}

	cfg := daemon.Config{
		LogPath:  absPath(*logPath),
		PidPath:  absPath(*pidPath),
		OwnerPID: *ownerPID,
		Backend:  b,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	fmt.Fprintf(os.Stderr, "voice-mode: starting (backend=%s, log=%s, pid=%s)\n",
		b.Name(), cfg.LogPath, cfg.PidPath)

	if err := daemon.Run(ctx, cfg); err != nil {
		if errors.Is(err, daemon.ErrAlreadyRunning) {
			fmt.Fprintf(os.Stderr, "voice-mode: %v\n", err)
			return 3
		}
		// context.Canceled is the normal shutdown path (SIGTERM, owner
		// PID died, ctx done). Don't surface it as an error.
		if !errors.Is(err, context.Canceled) {
			fmt.Fprintf(os.Stderr, "voice-mode: %v\n", err)
			return 1
		}
	}
	fmt.Fprintln(os.Stderr, "voice-mode: stopped")
	return 0
}

func runStop(args []string) int {
	fs := flag.NewFlagSet("stop", flag.ContinueOnError)
	pidPath := fs.String("pid", defaultPidPath, "PID lock file")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if err := daemon.Stop(absPath(*pidPath), defaultGraceMs); err != nil {
		fmt.Fprintf(os.Stderr, "voice-mode: %v\n", err)
		return 1
	}
	return 0
}

func runStatus(args []string) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	pidPath := fs.String("pid", defaultPidPath, "PID lock file")
	logPath := fs.String("log", defaultLogPath, "log path to report")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	buf, err := os.ReadFile(absPath(*pidPath))
	if err != nil {
		fmt.Println("not running")
		return 1
	}
	fmt.Printf("running (pid=%s, log=%s)\n", string(buf), *logPath)
	return 0
}

func buildBackend(name, modelPath string, stepMs, lengthMs int, vad float64, language, rawLog string, keepContext bool) (backend.Backend, error) {
	switch name {
	case "whisper":
		if modelPath == "" {
			home, _ := os.UserHomeDir()
			modelPath = filepath.Join(home, ".whisper-models", "ggml-small.bin")
		}
		return whisper.New(whisper.Options{
			ModelPath:    modelPath,
			StepMs:       stepMs,
			LengthMs:     lengthMs,
			VADThreshold: vad,
			Language:     language,
			KeepContext:  keepContext,
			RawLogPath:   rawLog,
		})
	default:
		return nil, fmt.Errorf("unknown backend %q (supported: whisper)", name)
	}
}

func absPath(p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}
