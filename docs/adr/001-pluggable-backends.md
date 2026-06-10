# ADR 001: Pluggable speech-to-text backends

Date: 2026-06-10
Status: Accepted

## Context

`voice-mode` ingests microphone audio and produces a stream of completed
utterances for Claude Code to consume via a FIFO. Multiple realtime STT engines
are viable:

- **Whisper.cpp** (`whisper-stream`) — local, free, emits useful non-speech
  annotations (`<cough>`, `[Music]`, `[BLANK_AUDIO]`), no speaker diarization.
- **Speechmatics realtime** — cloud, paid, speaker diarization (`S1`/`S2`/…),
  clean text without annotations.
- Others (Deepgram, AssemblyAI, local `whisper.cpp` server, etc.) likely to
  follow.

Each engine has distinct integration surface (local subprocess vs. WebSocket),
output format (raw text vs. structured segments), and capability set
(diarization, annotations). We need to be able to swap engines without
rewriting the daemon's lifecycle, FIFO plumbing, or utterance-gating logic.

## Decision

Define a single Go interface that all backends implement:

```go
type Backend interface {
    Name() string
    SupportsSpeakers() bool
    Start(ctx context.Context) (<-chan Utterance, error)
}

type Utterance struct {
    Text    string // raw text chunk from the engine (may include annotations)
    Speaker string // diarization label, "" when SupportsSpeakers() is false
}
```

The daemon owns everything outside the backend boundary: the append-only
output log (`/tmp/voice-mode.log`), PID file, owner-PID watcher, the
utterance gate, and signal handling. Backends only produce `Utterance`
values on a channel and close it on exit.

The **utterance gate** is the load-bearing piece. Backends produce noisy
intermediate text (rolling-window re-transcriptions in whisper's case; finer
segments in Speechmatics's case). The gate's job is to emit exactly one line
per complete user utterance to the output log — never per chunk, annotation,
or partial. Definition of complete:

- An utterance is **active** while consecutive `Utterance` values carry real
  text (alphanumeric content after stripping `[...]`/`<...>` annotations).
- An utterance **completes** on the first subsequent annotation-only value
  (whisper emits `[BLANK_AUDIO]` during silence; the gate treats any
  annotation-only line as a silence marker).
- On completion, the gate emits the **most recent** real-text value as the
  utterance — for whisper this is the most complete rolling-window
  transcription; for Speechmatics it's the natural last segment.

Speaker filtering (Speechmatics: only emit `S1`) is implemented in the daemon
based on `SupportsSpeakers()` — backends don't filter themselves. This keeps
the policy in one place and makes "primary speaker only" a daemon-level
guarantee rather than a per-backend reimplementation.

## Alternatives Considered

### Single backend, hardcoded

Pros: simplest possible code path; no abstraction tax.
Cons: locks in one vendor; cost/quality tradeoffs become structural rather
than a CLI flag. Rejected — pluggability was an explicit project requirement.

### Plugin loader (Go plugins, RPC subprocesses)

Pros: ship backends independently of the main binary; third parties could
add backends without forking.
Cons: massive complexity (build constraints, ABI versioning, IPC overhead)
for a tool with two known backends. Rejected as premature.

### Backend as a free function + tagged union

```go
func StartWhisper(ctx context.Context) (<-chan Utterance, error)
```
Pros: less Go ceremony.
Cons: capability queries (`SupportsSpeakers`) become awkward; harder to
register/discover backends in `cmd/voice-mode/main.go`. Rejected — the
interface is small enough that the cost is negligible.

### Push annotations and speaker filtering into the backend

Pros: backends could short-circuit early.
Cons: same logic gets duplicated across backends; "primary speaker only"
behavior becomes vendor-specific instead of a daemon contract. Rejected.

## Consequences

- Adding a backend = one new package implementing `Backend`, plus a one-line
  registration in `main.go`.
- The daemon enforces utterance shape uniformly: every FIFO line has passed
  the same annotation gate and (where applicable) speaker filter.
- Backends that cannot diarize (e.g. Whisper) return `Speaker: ""`. The
  speaker filter no-ops when `SupportsSpeakers()` is false — this is an
  accepted limitation, not a bug, and the SKILL.md documents it.
- `Utterance.Text` is raw — the daemon must understand each backend's
  annotation conventions enough to gate them out. New backends with novel
  annotation syntax will require gate updates; this is the deliberate
  trade for not duplicating gating logic per backend.
