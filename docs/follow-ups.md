# Follow-ups

Things we know we want to revisit. File one issue per item once the repo
has a GitHub remote.

## Annotation history can grow unbounded on long-running sessions

The gate accumulates inter-utterance annotations (e.g. `[wind blowing]`,
`[BLANK_AUDIO]`, `[typing]`) into a run-length-encoded list that is
attached to the next real utterance. Distinct annotation labels (different
spelled variants of background noise from whisper) each occupy a slot;
runs collapse but variety doesn't.

If voice mode is left on for hours of idle time, the next utterance's
attached list could grow very long — surprising for the user and noisy in
chat.

**Possible fixes:**
- Cap the list to N entries (default 10?), tail-trim with `…+K more`
  indicator.
- Time-decay: only include annotations from the last M minutes.
- Drop entries with counts > some threshold to a "..." marker.

**Trigger to revisit:** first time we see a delivered line with more than
~5 annotation entries in real use.

## Speechmatics backend (pluggable second backend)

ADR-001 commits to pluggable backends but only the whisper backend ships.
Next backend (Speechmatics) needs:
- Pure-Go WebSocket client to the realtime API.
- Mic capture via `sox -d` (or similar) piping PCM to stdin → WS.
- Diarization: emit `Speaker: "S1"` etc.; the gate's existing speaker
  filter then narrows to the user automatically.
- API key via `VOICE_MODE_SPEECHMATICS_KEY` / `_KEY_COMMAND`.

## TTS / spoken responses

Currently text-only. If we re-add TTS, route through a backend-agnostic
interface so we can swap engines (Speechmatics, ElevenLabs, macOS `say`,
piper, etc.).

## Mid-sentence continuation heuristic

SKILL.md instructs Claude to do a short `tail -n 0 -F` wait after a
seemingly-incomplete utterance. We could put that gating in the daemon
instead — e.g. emit a `partial:` prefix when the utterance ends without
terminal punctuation. Would need empirical study of whisper's pause-vs-
sentence-end behavior first.
