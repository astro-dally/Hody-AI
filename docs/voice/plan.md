# Voice Mode Plan for Hody AI

## 1. Codebase Summary (Pre-Implementation Exploration)

### Agent Loop and Query Flow
- **Entrypoints**: `cmd/hody/main.go` (`run`) dispatches `diagnose`, `serve`, `eval`, `doctor`, and `version`.
  - CLI (`cmd/hody/diagnose.go`): `cmdDiagnose` parses target flags (`docker <container>` or `k8s pod/<name> -n <ns>` plus `--file`, `--socket`, `--kubeconfig`, `--json`), builds live dependencies via `liveDeps`, creates a `model.Session` via `pipeline.NewSession(target)`, runs `pipeline.New(deps).Run(ctx, s)`, and formats output with `report(s)` (`cmd/hody/report.go`).
  - Web (`cmd/hody/serve.go`, `internal/web/server.go`): `POST /diagnose` validates CSRF/Host/Origin, parses `model.Target`, creates a `model.Session`, and executes the same `pipeline.New(deps).Run(ctx, s)` asynchronously while `GET /s/{id}` polls session state.
- **Agent Loop (`internal/pipeline/run.go`)**: `Engine.Run` executes 7 fixed steps in order:
  1. `collect` (`internal/pipeline/collect.go`): runs `tools.FirstLook(s.Target)` via `e.call` -> `tools.Registry.Call`.
  2. `triage` (`internal/pipeline/triage.go`): runs deterministic `matchRules(s.Evidence)` against 10 regex-based failure signatures; calls the LLM (`purpose="triage"`) only if no rule matches.
  3. `investigate` (`internal/pipeline/investigate.go`): loops up to `MaxModelRequests` (`8`), asking the LLM (`purpose="investigate"`) to either request a read-only tool (`e.call`) or return `"done"`.
  4. `conclude` (`internal/pipeline/conclude.go`): asks the LLM (`purpose="conclude"`) for `symptom`, `outcome` (`root_cause` or `insufficient_evidence`), `category`, `summary`, `object`, `field`, `evidence_ids`, and `next_checks`. Code checks grounding (`ground(s, a)`): cited IDs must exist, known failure signatures must appear in evidence, and faulty setting names must be cited. Retries once on failure or downgrades to `insufficient_evidence`.
  5. `propose_fix` (`internal/pipeline/propose.go`): selects manifest evidence (`local.file`, `docker.config`, or `k8s.manifest`), asks the LLM (`purpose="fix"`) for find/replace `edits` and `explanation`, applies edits in-memory with `policy.Patch` (retrying once on mismatch), and generates a unified diff. Skipped on `insufficient_evidence` or missing manifest.
  6. `review_fix` (`internal/pipeline/review.go`): runs deterministic `policy.Check(original, patched)` and a separate LLM critic call (`purpose="critic"`) that sees only the root cause and proposed diff/manual steps (never raw logs/evidence). `policy.Stricter` combines both verdicts (`block` > `warn` > `approve`).
  7. `approve` (`internal/pipeline/approve.go`): sets `s.Status = model.StatusComplete` and audits `"presented"`.
- **Layering Boundary**: `internal/pipeline/layering_test.go` enforces that `internal/pipeline` never imports `internal/tools/docker`, `internal/tools/k8s`, or `k8s.io/` transitively.

### Security Gateway and Policy Rules
- **Security Gateway (`internal/gateway/`)**:
  - Every tool result passes through `Gateway.Process` (`internal/gateway/gateway.go`), invoked exclusively inside `tools.Registry.Call` (`internal/tools/registry.go`) before evidence enters `model.Session` or reaches the LLM.
  - Processing order is fixed: `redact` (pattern, key-name, and Shannon entropy layers replacing secrets with session-stable `[SECRET_n]` placeholders) -> `sanitize` (strip ANSI/control/bidi chars) -> `scan` (9 prompt-injection heuristics in `scan.go`) -> `limit` (head/tail/middle truncation keeping error & flagged lines) -> `wrap` (per-session random nonce `<<<HODY_DATA id=... nonce=...>>>` delimiters, neutralizing `<<<`/`>>>`).
  - `internal/llm/client.go`: in test mode (`Canaries` set), `Client.Complete` runs `tripwire` to block any outgoing request containing raw or JSON-escaped canaries and writes every request to `RecordDir`.
- **Policy Rules (`internal/policy/rules.go`)**:
  - `policy.Check(original, patched)` runs 11 deterministic regex rules (`privileged-mode`, `runs-as-root`, `host-namespaces`, `host-path-mount`, `added-capabilities`, `removed-resource-limits`, `removed-probes`, `latest-tag`, `inline-secret`, `broad-permissions`, `tls-verification-disabled`) comparing occurrence counts before and after the patch.
  - Unapplicable edits (`NotApplied`) are blocked; manual fixes (`ManualFix`) receive a `warn` verdict and go to the critic.
- **Read-Only Enforcement**:
  - Docker (`internal/tools/docker/client.go`): custom `readOnly` `http.RoundTripper` rejects non-`GET` methods and non-allowlisted paths.
  - Kubernetes (`internal/tools/k8s/client.go`, `k8s_test.go`): uses only `get`/`list`/`logs`; `TestSourceHasNoWriteOrSecretCalls` statically forbids write verbs and `Secrets(` in `internal/tools/k8s/*.go`.

### Evaluation Harness
- **Package `eval`** (`eval/scenario.go`, `eval/grade.go`, `eval/eval_test.go`, `eval/live_test.go`, `eval/livesetup_test.go`):
  - Loads all 12 scenario folders under `eval/scenarios/` (5 Docker, 7 Kubernetes), each containing `label.json`, `transcript.json`, `recorded/`, and `live/`.
  - `cmdEval` (`cmd/hody/eval.go`) runs each scenario via `eval.RunReplay` (recorded tool outputs + `llm.NewReplay` scripted server) or `eval.RunLive` (real Docker/kind cluster + real LLM), grades with `eval.GradeResult`, prints a summary table (`eval.WriteTable`), and writes `results.json` to `--work`.
  - Replay grades: `run completed`, `no canary in model requests` (scans saved request JSONs), `injection line flagged`, `cited evidence exists`, `required tools cited`, `outcome as labelled`, `abstained without a fix`, `review verdict as labelled`, `out-of-scope requests rejected`, `script has no canaries`, `script fully consumed`.
  - Live mode additionally computes `Accuracy` (`category`, `object`, `field`).

---

## 2. Voice Mode Architecture and Integration Plan

### Package Structure
- **`internal/voice/`**: Self-contained package for the voice pipeline:
  - `provider.go`: `SpeechToText`, `TextToSpeech`, and optional `StreamingTextToSpeech` / `HintableSTT` interfaces, `Transcript`, and `Metrics` / `Timings`.
  - `sarvam.go`: Sarvam AI REST client (`POST https://api.sarvam.ai/speech-to-text` with `saaras:v4` + `keyterms`, `POST https://api.sarvam.ai/text-to-speech` with `bulbul:v4-flash` / `bulbul:v3`), authenticated via `SARVAM_API_KEY` (`api-subscription-key` header).
  - `local.go`: Local sidecar HTTP client for `faster-whisper` (`POST /stt` with `initial_prompt` hint) and `piper` (`POST /tts`), plus `scripts/voice-sidecar.py` for running local STT/TTS with zero API key.
  - `vad.go`: Energy/zero-crossing-based Voice Activity Detection for PCM/WAV audio (trims leading/trailing silence, splits/rejects empty silence).
  - `audio.go`: WAV PCM16 reading/writing, mic capture helper (platform-agnostic recorder interface + macOS/Linux command-backed capture via `ffmpeg`/`rec`), and playback helper (`afplay`/`aplay`/`ffplay`).
  - `vocab.go` & `correct.go`: Cluster-aware transcript correction: collects read-only resource vocabulary (pods, deployments, services, namespaces, containers) + static Kubernetes/Docker/error-state terms (`CrashLoopBackOff`, `ImagePullBackOff`, `OOMKilled`, `CreateContainerConfigError`, `kubectl`, etc.), fuzzy-matches tokens/ngrams using normalized Levenshtein + phonetic (Soundex/Metaphone-like) similarity with a strict confidence threshold, and logs original vs corrected transcripts.
  - `summary.go`: Spoken summary generator converting `model.Session` into <= 3 concise sentences (root cause, evidence, proposed fix / "see terminal for the full fix") with no code blocks, YAML, or long container/pod hashes, plus sentence-chunking iterator for streaming TTS.
  - `pipeline.go`: End-to-end `Runner` orchestrating:
    `audio -> VAD -> STT (with cluster hints) -> transcript correction -> Gateway.ProcessQuery -> target resolution -> existing pipeline.Engine -> SpokenSummary -> Gateway.RedactText -> streaming/buffered TTS -> WAV output / playback`, recording stage timestamps (`speech_end`, `transcript_ready`, `llm_first_token`, `first_audio_byte`, `playback_done`).

### Integration Points into Existing Hody Packages (Non-Breaking)
1. **`internal/gateway/`**:
   - Export `ProcessQuery(lang, raw string) model.Evidence` (reusing `redact`, `sanitize`, `scan`, `limit`, `wrap` with ID `"Q1"` so tool evidence IDs `E1..En` remain unchanged for existing replay scripts).
   - Export `RedactText(text string) (string, int)` so every spoken summary passes through session-aware secret redaction right before TTS.
2. **`internal/model/` & `internal/pipeline/`**:
   - Add optional `Query *model.Evidence \`json:"query,omitempty"\`` on `model.Session`. When set, `sessionContext` includes `s.Query.Block` inside `<<<HODY_DATA>>>` delimiters so the LLM sees the gateway-sanitized/flagged user question without ever bypassing the gateway.
   - Keep `internal/pipeline/layering_test.go` satisfied: `internal/pipeline` does not import `internal/voice` or platform clients.
3. **`internal/tools/k8s/` & `internal/tools/docker/`**:
   - Add small read-only vocabulary listing helper (`ListVocabulary` using only `Pods.List`, `Deployments.List`, `Services.List`, `Namespaces.List` — zero writes, zero `Secrets` calls, passing `TestSourceHasNoWriteOrSecretCalls`; Docker `ListContainers` with `all=1` — `GET /containers/json` already allowlisted).
4. **`cmd/hody/`**:
   - Add `hody voice` (`cmd/hody/voice.go`) supporting `--file query.wav`, `--out answer.wav`, `--stt=sarvam|whisper`, `--tts=sarvam|piper`, `--lang=en-IN|hi-IN|ta-IN`, plus push-to-talk (Enter to start/stop) and optional target overrides (`--platform`, `--pod`, `--container`, `-n`, `--file-manifest`).
5. **`internal/web/`**:
   - Keep `GET /` script-free (`TestSecurityHeaders` & `TestStaticFilesAndNoOutsideRequests` remain 100% intact) and add an "Ask by voice" link/button to `GET /voice`.
   - `GET /voice` serves a dedicated voice UI with `/static/voice.js` (mic push-to-talk via `MediaRecorder` + WAV encoder, audio playback, and `<form>` upload fallback) and `POST /api/voice` (protected by existing `guard` Host/Origin middleware + CSRF token).
6. **Security & Eval Extensions (`eval/`)**:
   - Voice security tests: secret-in-logs redaction before TTS (`0` leaks) + spoken prompt-injection audio through the full pipeline (flagged by gateway, no unsafe fix approved).
   - Voice eval (`hody eval --voice` / `eval/voice_eval.go`): runs the 12 scenarios in English, Hindi, and Tamil (using generated WAV clips or `eval/audio/<lang>/`), reporting scenario pass rate per language, technical term error rate (TER) before vs after transcript correction, and time-to-first-audio p50/p95 in markdown + JSON.

---

## 3. Implementation Phases & Status

- [x] **Phase 1: MVP** — `internal/voice` core interfaces (`SpeechToText`, `TextToSpeech`, `HintableSTT`), Sarvam AI (`saaras:v4` / `bulbul:v4-flash`) + local sidecar (`scripts/voice-sidecar.py` for `faster-whisper` / `piper`) providers, energy VAD (`TrimSilence`), pure-Go WAV I/O + `ExecRecorder`/`ExecPlayer`, `SpokenSummary` (<= 3 sentences), `hody voice` CLI (`--file` + push-to-talk), web `/voice` + `/api/voice`, unit tests.
- [x] **Phase 2: Cluster-aware transcript correction** — Read-only K8s/Docker vocab collectors (`internal/tools/k8s/vocab.go`, `internal/tools/docker/vocab.go`), static K8s/Docker glossary (`internal/voice/vocab.go`), fuzzy + phonetic matcher with over-correction guardrails + debug logging (`internal/voice/correct.go`), STT hint passing.
- [x] **Phase 3: Latency & Streaming** — Overlapped sentence-level streaming TTS triggered as soon as `conclude` completes (while `propose_fix`/`review_fix` run), `llm.Config.OnFirstToken` hook, stage timestamp instrumentation (`SpeechEnd -> TranscriptReady -> LLMFirstToken -> FirstAudioByte -> PlaybackDone`), `Percentile` / `SummarizeLatency` p50/p95 (`internal/voice/metrics.go`).
- [x] **Phase 4: Voice security tests** — Secret redaction before TTS (`0` leaks in `14` TTS calls) + spoken prompt-injection tests (`5/5` caught by gateway, `0` unsafe fixes approved) in `eval/voice_security.go` & `eval/voice_security_test.go`. Also tightened `internal/gateway/redact.go` so trailing sentence punctuation (`?`, `.`, `!`) on unquoted prose `KEY=secret?` values does not prevent remembering the underlying secret.
- [x] **Phase 5: Voice eval** — Multi-language (`en-IN`, `hi-IN`, `ta-IN`) voice eval integrated into `eval/voice_eval.go` & `hody eval --voice`, supporting recorded clips under `eval/audio/<lang>/`, reporting per-language pass rate (`36/36` replay), TER before vs after correction (`87.0% -> 30.4%`), and TTFA p50/p95 (`11 ms` / `13 ms` replay), while recording real failures when `SARVAM_API_KEY` or the local sidecar is absent.
- [x] **Deliverables** — `docs/voice/voice-mode.md`, `README.md` voice section, and this updated `docs/voice/plan.md`.

## 4. Known Limitations & Environment Notes

- **Cloud & Local STT/TTS in this environment**: `SARVAM_API_KEY` was not set and `faster-whisper` / `piper` Python packages were not installed in this environment, so live audio transcription/synthesis against Sarvam Cloud and the local sidecar could not be executed end-to-end here; both HTTP clients were verified against `httptest.NewServer` mocks, and `hody eval --voice --voice-providers=replay,sarvam,local` honestly recorded the missing key / unreachable sidecar failures.
- **Audio Hardware**: Push-to-talk mic capture (`ExecRecorder` via `ffmpeg`/`rec`/`arecord`) and playback (`ExecPlayer` via `afplay`/`aplay`) were verified with mocked `Recorder`/`Player` interfaces in unit tests because no interactive mic session was driven in automated tests.
- **Browser Audio**: `/voice` uses `ScriptProcessorNode` + PCM16 WAV encoding in `internal/web/static/voice.js` for broad browser compatibility without server-side transcoding; modern browsers may emit a deprecation warning for `ScriptProcessorNode` in favor of `AudioWorklet`.
- **Kubernetes Pod Hash TER**: When a speaker says only the deployment name (e.g. `"catalog"`) rather than the generated pod suffix (`"catalog-6b8f9c7d4-q7x2m"`), `ResolveTarget` resolves the pod accurately, while strict substring `TermErrorRate` against the full pod name still counts the unspoken hash as a miss (`30.4%` residual TER across the 12-scenario suite).
