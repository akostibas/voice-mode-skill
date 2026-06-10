# voice-mode

Hands-free voice input for [Claude Code](https://docs.claude.com/en/docs/claude-code/overview).
A local daemon transcribes microphone speech via [whisper.cpp](https://github.com/ggerganov/whisper.cpp),
gates out background noise, and appends one line per complete user utterance
to a log file. Claude tails the log with its `Monitor` tool, so spoken
utterances arrive in chat without polling.

## What it does

```
microphone → whisper-stream → voice-mode (gate) → /tmp/voice-mode.log
                                                       ↓
                                       Monitor: tail -F that log
                                                       ↓
                                     notifications to Claude
```

- **No polling.** Monitor watches the log; the daemon writes only when
  whisper signals the end of an utterance.
- **Complete utterances only.** Annotations like `[BLANK_AUDIO]`,
  `[typing]`, `<cough>` are collected and run-length-encoded onto the
  next real utterance — they never fire a notification on their own.
- **Rolling-window collapse.** Whisper re-transcribes the same audio
  several times as the window slides; the gate emits the final, fullest
  version only.
- **Pluggable backends.** Whisper today; Speechmatics planned (see
  [`docs/follow-ups.md`](docs/follow-ups.md)).

## Install

```sh
brew install whisper-cpp
mkdir -p ~/.whisper-models
curl -L -o ~/.whisper-models/ggml-small.bin \
  https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-small.bin

make install        # installs voice-mode binary AND the Claude skill
```

`make install` puts the binary in `$(go env GOBIN)` (falling back to
`$(go env GOPATH)/bin`) and copies `skill/` to
`~/.claude/skills/voice-mode/`. Override either with `GOBIN=...` or
`SKILL_DIR=...`.

## Usage

In a Claude Code session: type `/voice-mode` (or say "start voice mode")
and Claude follows the skill's instructions to start the daemon, arm
Monitor, and confirm. Talk whenever you want — utterances arrive in chat
as complete thoughts. Say "stop voice mode" to end.

### Manual CLI

```sh
voice-mode start [flags]   # foreground daemon (use & for background)
voice-mode stop            # graceful stop of the running daemon
voice-mode status          # is it running, where's the log
voice-mode --version
```

`voice-mode start --help` for backend-specific flags. Notable:

- `--owner-pid <PID>` — daemon self-terminates when that PID dies.
  Pass `$$` from the skill so closing Claude Code cleans up.
- `--model <path>` (or `$VOICE_MODE_WHISPER_MODEL`) — whisper model.
- `--step <ms>` — audio step size (default 2000). Lower = faster
  utterance delivery, higher CPU.
- `--raw-log <path>` — keep whisper's raw `-f` output for debugging.

### Output format

```
2026-06-10T19:10:22Z Hello, I'm here. I believe you want me to say something? [BLANK_AUDIO]
2026-06-10T19:10:34Z I'm done saying stuff. [BLANK_AUDIO]
```

ISO 8601 UTC timestamp + utterance + bracketed annotation tail
(run-length-encoded, e.g. `[BLANK_AUDIO×3, typing×5, BLANK_AUDIO×1]`).

## Architecture

See [`docs/adr/001-pluggable-backends.md`](docs/adr/001-pluggable-backends.md)
for the backend-plugin design rationale and the definition of "complete
utterance".

## Self-update

```sh
~/.claude/skills/voice-mode/update.sh         # preview current → latest
~/.claude/skills/voice-mode/update.sh --yes    # apply
```

Re-runs `make install` against the latest GitHub release tag. Needs
`git`, `curl`, and the Go toolchain.

## License

MIT — see [LICENSE](LICENSE).
