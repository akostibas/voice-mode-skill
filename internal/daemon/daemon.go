// Package daemon owns everything outside the backend boundary: PID-file
// locking, owner-PID watching, the output log, and the gate pipeline.
package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/akostibas/voice-mode-skill/internal/backend"
	"github.com/akostibas/voice-mode-skill/internal/gate"
)

// Config is the daemon's runtime config. All paths must be absolute.
type Config struct {
	// LogPath is the append-only output log Monitor tails.
	LogPath string
	// PidPath is the lock file holding the running daemon's PID.
	PidPath string
	// OwnerPID, if non-zero, is polled with kill(0); if the owner dies
	// the daemon exits cleanly. The skill passes the Claude Code PID so
	// closing the session cleans up automatically.
	OwnerPID int
	// OwnerPollInterval is the kill(0) cadence (default 2s).
	OwnerPollInterval time.Duration
	// Backend is the speech engine to run.
	Backend backend.Backend
}

// ErrAlreadyRunning indicates another voice-mode daemon is alive and
// holding the PID lock.
var ErrAlreadyRunning = errors.New("voice-mode: another daemon is already running")

// Run starts the daemon and blocks until ctx is cancelled, the backend
// exits, or the owner PID dies. Always cleans up the PID file.
func Run(ctx context.Context, cfg Config) error {
	if cfg.OwnerPollInterval == 0 {
		cfg.OwnerPollInterval = 2 * time.Second
	}

	if err := acquirePID(cfg.PidPath); err != nil {
		return err
	}
	defer func() {
		_ = os.Remove(cfg.PidPath)
	}()

	logFile, err := os.OpenFile(cfg.LogPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return fmt.Errorf("open log: %w", err)
	}
	defer logFile.Close()

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	if cfg.OwnerPID > 0 {
		go watchOwner(runCtx, cfg.OwnerPID, cfg.OwnerPollInterval, cancel)
	}

	raw, err := cfg.Backend.Start(runCtx)
	if err != nil {
		return fmt.Errorf("start backend %s: %w", cfg.Backend.Name(), err)
	}

	utterances := gate.Run(raw, cfg.Backend.SupportsSpeakers())
	for u := range utterances {
		ts := time.Now().UTC().Format(time.RFC3339)
		// Defensive: collapse embedded newlines so each log line is
		// exactly one utterance — Monitor tails by line.
		clean := strings.ReplaceAll(u, "\n", " ")
		if _, err := fmt.Fprintf(logFile, "%s %s\n", ts, clean); err != nil {
			return fmt.Errorf("write log: %w", err)
		}
	}
	return runCtx.Err()
}

// acquirePID creates the lock file with our PID, refusing if a live
// previous-daemon PID is already in it. Stale entries (PID gone) are
// claimed.
func acquirePID(path string) error {
	if buf, err := os.ReadFile(path); err == nil {
		if pid, err := strconv.Atoi(strings.TrimSpace(string(buf))); err == nil && pid > 0 {
			if processAlive(pid) {
				return fmt.Errorf("%w (pid %d, lock %s)", ErrAlreadyRunning, pid, path)
			}
		}
		// Stale lock — fall through and overwrite.
	}
	return os.WriteFile(path, []byte(strconv.Itoa(os.Getpid())), 0644)
}

// processAlive reports whether kill(pid, 0) succeeds (the process exists
// and we have signal permission). Used both for the PID-lock check and
// the owner watcher.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	if err == nil {
		return true
	}
	// EPERM = process exists but we lack permission to signal — still
	// alive from our POV.
	return errors.Is(err, syscall.EPERM)
}

// watchOwner polls the owner PID and cancels when it disappears. Bounded
// self-polling — does not violate the "no polling on speech" rule.
func watchOwner(ctx context.Context, pid int, interval time.Duration, cancel context.CancelFunc) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if !processAlive(pid) {
				cancel()
				return
			}
		}
	}
}

// Stop reads the PID lock and sends SIGTERM, then SIGKILL after grace.
// Returns nil if no daemon was running. Used by the `voice-mode stop`
// subcommand.
func Stop(pidPath string, graceMs int) error {
	buf, err := os.ReadFile(pidPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read pid file: %w", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(buf)))
	if err != nil || pid <= 0 {
		_ = os.Remove(pidPath)
		return nil
	}
	if !processAlive(pid) {
		_ = os.Remove(pidPath)
		return nil
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		return fmt.Errorf("SIGTERM pid %d: %w", pid, err)
	}
	// Wait for graceful exit.
	deadline := time.Now().Add(time.Duration(graceMs) * time.Millisecond)
	for time.Now().Before(deadline) {
		if !processAlive(pid) {
			_ = os.Remove(pidPath)
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	// Escalate.
	_ = syscall.Kill(pid, syscall.SIGKILL)
	time.Sleep(200 * time.Millisecond)
	_ = os.Remove(pidPath)
	return nil
}
