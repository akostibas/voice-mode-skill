# Transcription Service Notes

Dated log of every speech-to-text backend we've evaluated with `voice-mode`.
One section per service. Append new entries chronologically inside each
section as we learn more — don't rewrite history. Use it to decide what to
ship as the default and what's worth swapping in next.

Format for each session:

> ### YYYY-MM-DD — short summary
>
> **Settings:** the daemon/backend flags actually used.
> **What worked:** ...
> **What didn't:** ...
> **Open questions:** ...
> **Verdict (today):** ship / keep tuning / shelf.

---

## whisper.cpp (`whisper-stream`, local)

Model: `ggml-small.bin` (~487 MB), Apple M1 Pro, Metal backend.

### 2026-06-10 — first end-to-end pass

**Settings tried (in order):**
- `--step 2000 --length 8000 --vad 0.6`
- `--step 500 --length 4000 --vad 0.6` (snappier, see below)
- `--step 500 --length 8000 --vad 0.6` (current best)
- `--step 500 --length 8000 --vad 0.6 -kc` (repetition loop)
- `--step 500 --length 8000 --vad 0.3` (hallucinations on noise)

**What worked:**
- Transcription quality on clean, complete sentences (~3-8s) is good.
  Examples that landed clean: "Hello, this now seems to be like it's
  working.", "Okay, now are you getting what I'm saying?", "And it is an
  intermediary between me and you. Are you getting any of this?"
- The gate's annotation filter does its job. `[BLANK_AUDIO]`, `[typing]`,
  `<cough>`, `(clears throat)`, `[Music]`, `[wind blowing]`, `BANG`,
  `door_slams`, `cars_honking`, `camera_shutter_clicks`, `Squeak`,
  `Breathing` are all collected as RLE annotation tails — never fire
  Monitor on their own.
- Local + free + private. No API key, no quota, no network round-trip.

**What didn't:**
- **Start-of-utterance clipping.** With default `--vad 0.6`, soft speech
  onsets aren't recognized until the user is mid-syllable; the first word
  or two get dropped. Observed repeatedly. Lowering to `--vad 0.3` made
  it hallucinate on background noise instead, so VAD tuning is a
  see-saw.
- **`--keep-context` (`-kc`) repetition loop.** Carrying text context
  across the rolling window helps long utterances retain their start,
  but whisper-cpp can latch onto a token and emit it forever — saw
  `you you you you ...` for minutes. Default-off; possibly recoverable
  with periodic context reset (TODO).
- **Rolling-window length is a hard ceiling.** Utterances longer than
  `--length` lose their beginning when the audio rolls off the buffer.
  Bumping length helps quality but raises CPU per step.
- **Latency vs. coverage tension.** `--step 500` delivers utterances to
  Monitor within ~1s of speech-end (good). But shorter step = whisper's
  VAD fires on mid-sentence pauses, splitting one thought into multiple
  Monitor events. SKILL.md's "wait for continuation" heuristic helps
  but is best-effort.
- **TTS echo feedback.** Unrelated to whisper itself, but worth noting:
  if `say` is used without headphones, whisper transcribes our own
  voice and loops. The skill should either pause transcription during
  TTS or require headphones.

**Open questions:**
- Does `ggml-medium` (~1.5 GB) materially improve speech-onset capture,
  or is that purely a VAD issue? Worth a focused test.
- Can the daemon restart whisper-stream every ~N minutes to clear stale
  context, making `-kc` safe?
- Does whisper-cpp have a way to receive prompt/initial-context bias so
  we could prime it for technical vocabulary (function names, etc.)?
- Tinydiarize (`-tdrz`) — does the diarization tdrz model help us
  filter out the user's own voice vs. ambient TTS playback?

**Verdict (today):** keep tuning. It's the right shape for the daemon
(local, line-by-line FIFO-like file output, no API cost) but quality
isn't trust-level yet. Front-of-utterance clipping is the dominant
complaint.

---

## Speechmatics (cloud, planned)

Promised features per the API: speaker diarization (`S1`/`S2`/…), clean
text without `[BLANK_AUDIO]`-style annotation noise, better acoustic
modeling on short utterances. Costs money; needs network.

(Not tried yet — `docs/follow-ups.md` tracks the build-out.)
