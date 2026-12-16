# Changelog

All notable changes to Hody are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions
follow [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

- Per-stage voice evaluation latencies (`stt_ms`, `correction_ms`, `llm_ms`,
  `tts_ms`, `total_ms`), per-language `p50`/`p95` breakdowns, and raw/corrected
  term error counts in `eval/voice_eval.go`.

### Documentation

- Recorded the `saaras:v4` `mode="codemix"` live voice evaluation (`13/33`
  with `llama3.2:3b`; TER reduced `93.9% -> 22.7%` across `en-IN`/`hi-IN`/`ta-IN`)
  in `docs/voice/voice-mode.md` and `docs/eval/live-runs/2026-12-16-voice-codemix.md`.

## [0.3.0] - 2026-12-16

### Added

- **Voice mode (`hody voice`):** ask why a container or pod failed aloud
  (push-to-talk from the microphone, or `--file query.wav`), read the full
  diagnosis in the terminal, and get a short spoken summary of at most three
  sentences (`--out answer.wav`, `--play`), with code blocks, YAML, and hashes
  left out ("see terminal for the full fix").
- **Speech providers (`internal/voice`):** Sarvam AI cloud REST client
  (`saaras:v4` with `mode="codemix"` + `bulbul:v4-flash` via `SARVAM_API_KEY`)
  supporting English (`en-IN`), Hindi (`hi-IN`), Tamil (`ta-IN`), and
  code-mixed speech, plus a zero-key local sidecar (`scripts/voice-sidecar.py`)
  for `faster-whisper` STT and `piper` TTS (`--stt`, `--tts`, `--local-url`).
- **Web voice page (`/voice` and `POST /api/voice` in `hody serve`):** browser
  push-to-talk mic recording, language selector, WAV upload fallback, and
  audio playback under the same loopback `Host`/`Origin` and CSRF checks while
  keeping `/` and diagnosis pages script-free.
- **Cluster-aware transcript correction:** reads Docker containers and
  Kubernetes pods, deployments, services, and namespaces in read-only mode,
  merges them with Kubernetes/Docker error terms, and repairs mangled speech
  locally with fuzzy + phonetic matching. Cloud/sidecar STT vocabulary hinting
  is opt-in via `--send-hints` (off by default).
- **Streaming & latency instrumentation:** starts synthesizing the first
  sentence of the spoken summary while fix generation/review finish, and tracks
  `speech_end` -> `transcript_ready` -> `llm_first_token` ->
  `first_audio_byte` -> `playback_done` (`p50`/`p95` time to first audio).
- **Voice evaluation & security suite (`hody eval --voice`, `eval/`):**
  evaluates all 12 scenarios in `en-IN`, `hi-IN`, and `ta-IN` (`36` queries per
  provider) for pass rate, Term Error Rate before/after correction, and TTFA
  `p50`/`p95`, plus `TestVoiceSecuritySuite` (`5/5` spoken prompt injections
  caught, `0` unsafe fixes approved, `0` secret leaks in `14` TTS calls).

### Changed

- **Gateway for speech:** added `Gateway.ProcessQuery` (`Q1`) so every
  transcribed query goes through redaction, injection scanning, size limiting,
  and nonce delimiters before reaching the model, and `Gateway.RedactText` so
  spoken summaries are redacted before TTS (`internal/gateway`,
  `internal/model.Session.Query`).
- **Prompt-injection scanner:** added a 10th heuristic (`destructive-command`)
  in `internal/gateway/scan.go`.
- **Docs layout:** organized documentation under `docs/` topic folders
  (`guides/`, `voice/`, `architecture/`, `security/`, `eval/`, `reports/`,
  `images/`) with a `docs/README.md` index.

### Fixed

- Redacting unquoted `KEY=secret?` values in prose no longer lets trailing
  sentence punctuation skip placeholder reuse before TTS.
- Defaulted Sarvam `saaras:v4` STT to `mode="codemix"` so technical terms in
  Hindi and Tamil speech stay in Latin script instead of transliterating.

### Security

- Bumped `golang.org/x/net` to `v0.64.0` (fixing `GO-2026-7051`) and refreshed
  indirect module dependencies.

### Documentation

- Added [Voice mode](docs/voice/voice-mode.md) (setup, Mermaid architecture,
  recorded live & replay results) and [the voice plan](docs/voice/plan.md).
- Updated README, Getting Started, Usage, Architecture, Security, Contributing,
  Roadmap, Third-Party Notices, and Eval guides, plus open-source templates and
  Code of Conduct.

## [0.2.0] - 2026-11-29

### Changed

- The web page (`hody serve`) is redesigned around Hody's mascot, a hoodie
  whose eyes peek out of the hood: they search while a diagnosis runs and
  squint at a blocked fix or a stopped run. Steps read as plain words on a
  drawstring, the review verdict is a care label, diffs are coloured, the
  form shows only what Docker or Kubernetes needs, and times are local.
  Still no scripts: the page now also allows an icon and a font, both
  served by Hody itself.
- Colour follows one job per colour, built in OKLCH and checked in both
  schemes: all text at least 4.5:1, the edges of inputs and toggles at
  least 3:1 (they were 1.5:1), brand pink set apart from "blocked", and
  yellow kept for decoration (`docs/architecture/design.md`).
- `hody` on its own, at a terminal, greets you with the same hoodie as pixel
  art, in the richest colours the terminal reports (true colour, 256 or
  16); with `NO_COLOR` or in a pipe it prints plain text.

## [0.1.1] - 2026-11-28

### Fixed

- Publishing the Homebrew cask: GoReleaser requires the tap token setting
  to be exactly one environment variable, and v0.1.0's release stopped at
  that step (its binaries and image were published). With this release,
  `brew install astro-dally/tap/hody` works.

## [0.1.0] - 2026-11-28

The first release: the version measured in the final live evaluation
(`docs/eval/live-eval.md`), plus the commands and packaging below.

### Diagnosis

- `hody diagnose docker <container>` and `hody diagnose k8s pod/<name>`:
  collect status, logs, events and configuration through read-only tools;
  triage with code rules; let the model request up to 8 more read-only
  tools; conclude with cited evidence or "not enough evidence"; propose a
  fix; review it.
- Secrets are redacted to `[SECRET_n]` before the model sees anything, and
  a canary tripwire stops a run if one ever gets through.
- Lines that look like prompt injection are flagged and passed as quoted
  data.
- Conclusions are checked in code against the evidence: cited IDs must
  exist, a known failure's signature must appear and be cited, and the
  evidence naming the faulty setting should be cited.
- Fixes are find/replace edits; Hody applies them to a copy of the
  manifest, builds the diff, and reviews it with 11 policy rules and a
  separate critic model, the stricter verdict winning. Nothing is applied.
- `hody serve`: a local web page (127.0.0.1 only).

### Using it

- `hody` at a terminal says hello and lists the commands; every command
  has `--help`.
- `hody doctor` checks Docker, Kubernetes and the model server, and says
  what to fix. It only reads and sends nothing to a model.
- `hody version`. The Docker socket of Docker Desktop, Colima, OrbStack
  and Rancher Desktop is found on its own.

### Evaluation

- 12 scenarios (5 Docker, 7 Kubernetes) with planted canaries and
  injection lines; replay mode and a live runner. Final live run with
  `qwen3:32b`: 11 of 12 passed every check, 11 of 11 fixes applied, no
  secret in 57 model requests (194 over four runs).

### Packaging

- Binaries for macOS, Linux and Windows (amd64, arm64) with checksums;
  a Homebrew cask; a multi-arch image on GitHub Container Registry (and
  Docker Hub when configured).
- CI on every push: tests on Linux and macOS with two Go versions, the
  race detector, the replay evaluation, govulncheck, the Docker image,
  and the read-only ClusterRole on a kind cluster.

[0.3.0]: https://github.com/astro-dally/Hody-AI/releases/tag/v0.3.0
[0.2.0]: https://github.com/astro-dally/Hody-AI/releases/tag/v0.2.0
[0.1.1]: https://github.com/astro-dally/Hody-AI/releases/tag/v0.1.1
[0.1.0]: https://github.com/astro-dally/Hody-AI/releases/tag/v0.1.0
