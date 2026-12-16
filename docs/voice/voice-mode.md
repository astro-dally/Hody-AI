# Voice Mode

Hody AI's voice mode lets an on-call engineer ask why a Docker container or Kubernetes pod failed by speaking and hear back a short, spoken diagnosis (up to 3 sentences: root cause, evidence, and proposed fix).

Voice mode preserves every Hody safety invariant:
- **Read-only by construction**: no write or exec path is added to Docker or Kubernetes.
- **Gateway-protected queries**: every transcribed query passes through `gateway.Gateway.ProcessQuery` (secret redaction, prompt-injection scanning, size limiting, and nonce delimiters) before reaching the LLM.
- **Redacted speech output**: every spoken summary passes through `gateway.Gateway.RedactText` immediately before TTS synthesis so a secret is never spoken aloud, even partially.

## Architecture

```mermaid
flowchart LR
    Audio["Mic / WAV File"] --> VAD["Energy VAD<br/>(TrimSilence)"]
    VAD --> STT["STT Provider<br/>Sarvam saaras:v4 | faster-whisper"]
    Vocab["Read-Only Cluster Vocab<br/>Pods, Deployments, Services,<br/>Containers, Static Terms"] -->|keyterms / initial_prompt| STT
    STT --> Corr["Transcript Corrector<br/>Fuzzy + Phonetic Match"]
    Vocab --> Corr
    Corr --> GW["Security Gateway<br/>ProcessQuery: Redact + Scan + Wrap"]
    GW --> Target["Target Resolver"]
    Target --> Agent["Existing Pipeline Engine<br/>collect -> triage -> investigate -> conclude"]
    Agent -->|"conclude done (early stream)"| Sum["Spoken Summary Generator<br/>(<= 3 sentences, no code/YAML/hashes)"]
    Agent -->|"propose_fix + 11 Policy Rules + Critic"| Sum
    Sum --> Redact["Gateway RedactText"]
    Redact --> TTS["TTS Provider<br/>Sarvam bulbul:v4-flash | Piper"]
    TTS --> Out["answer.wav / Speaker / Web Audio"]
```

## Setup

### Option 1: Sarvam AI (Cloud — English, Hindi, Tamil & Code-Mixed Speech)

Sarvam AI's `saaras:v4` (STT) and `bulbul:v4-flash` (TTS) support Indian languages and English/Hindi/Tamil code-mixed speech.

```sh
export SARVAM_API_KEY="<your-sarvam-api-key>"
export HODY_LLM_BASE_URL="http://localhost:11434/v1"
export HODY_LLM_MODEL="qwen3:32b"
```

Verify with:

```sh
hody voice --stt=sarvam --tts=sarvam --lang=en-IN --file query.wav --out answer.wav
```

### Option 2: Local Offline Sidecar (No API Key Required)

Run `faster-whisper` (STT) and `piper` (TTS) locally via [`scripts/voice-sidecar.py`](../../scripts/voice-sidecar.py):

```sh
pip install faster-whisper piper-tts
export HODY_PIPER_MODEL=/path/to/en_US-lessac-medium.onnx
python3 scripts/voice-sidecar.py --port 8177
```

Optional environment variables:
- `HODY_VOICE_LOCAL_URL` (default `http://127.0.0.1:8177`)
- `HODY_WHISPER_MODEL` (default `base`)
- `HODY_WHISPER_DEVICE` (default `cpu`)

Then run Hody against the local sidecar:

```sh
hody voice --stt=whisper --tts=piper --file query.wav --out answer.wav
```

### Microphone & Audio Playback Prerequisites

- **CLI push-to-talk (`hody voice`)**: requires `ffmpeg`, `rec` (SoX), or `arecord` for mic capture, and `afplay` (macOS), `aplay`, `paplay`, or `ffplay` for playback.
- **File mode (`--file query.wav`)**: works with no microphone hardware.
- **Web UI (`hody serve`)**: captures 16 kHz mono WAV directly in the browser via `getUserMedia` + WebAudio, with a WAV file upload fallback.

## Usage

### CLI — Audio File Mode

Transcribe a WAV file, run the read-only diagnosis, print the full terminal report, and write the spoken answer to `answer.wav`:

```sh
hody voice --file query.wav --out answer.wav --lang en-IN
```

### CLI — Push-to-Talk Microphone Mode

Press `Enter` to start recording, ask your question, and press `Enter` again to stop:

```sh
hody voice --stt=sarvam --tts=sarvam --lang hi-IN
```

Optional target fallbacks if the pod/container name is omitted from speech:

```sh
hody voice --file query.wav --platform k8s --pod api-7d9f -n shop
```

### Web App

Start the local web server and open `/voice` (or click **Ask by voice** on `/`):

```sh
hody serve --addr 127.0.0.1:8080
```

- `GET /voice` provides a push-to-talk mic button, language selector (`en-IN`, `hi-IN`, `ta-IN`), WAV upload fallback, audio playback, and a link to the full `/s/{id}` session view.
- `POST /api/voice` is guarded by the same loopback `Host`/`Origin` check and CSRF token as `POST /diagnose`.

## Cluster-Aware Transcript Correction

At query time, Hody queries read-only cluster and Docker names (`pods`, `deployments`, `services`, `namespaces`, `containers` — never `Secrets`, never write verbs) and merges them with a static glossary (`CrashLoopBackOff`, `ImagePullBackOff`, `OOMKilled`, `CreateContainerConfigError`, `kubectl`, etc.):

1. **STT Prompt Hinting (Opt-In)**: when `--send-hints` is passed (off by default, so live cluster names never leave your machine unless you opt in), passes up to 50 live terms to `saaras:v4` (`keyterms`) or `faster-whisper` (`initial_prompt`).
2. **Local Fuzzy + Phonetic Correction**: slides 1–6 word windows over ASCII spans, normalizing spoken digits (`seven` -> `7`) and matching with normalized Levenshtein + phonetic distance (`0.55 * editSim + 0.45 * phonSim`). Ordinary words and non-ASCII scripts (Devanagari, Tamil) are protected against over-correction.
3. **Debug Logging**: logs `original=...` vs `corrected=...` whenever a correction is applied.

## Evaluation Results

Run command:

```sh
hody eval eval/scenarios --voice --voice-providers=replay,sarvam,local --work eval/results/voice-run1
```

Recorded results (12 scenarios × 3 languages = 36 runs per provider):

#### 1. Latest Live Run — `v0.3.0` (`sarvam` `saaras:v4` `mode="codemix"` + `llama3.2:3b`, `2026-12-16`)

Run across **11 of 12 scenarios (`33` runs, all TTS-generated audio via `bulbul:v4-flash`; `--send-hints` off)** on live Docker and `kind-demo` (`docker-mount-permission` skipped on macOS because `live/setup.sh` requires Linux `sudo chown root:root`). Full per-run log: [`docs/eval/live-runs/2026-12-16-voice-codemix.md`](../eval/live-runs/2026-12-16-voice-codemix.md).

| Language | Pass Rate | TER Before (Errors/Terms) | TER After (Errors/Terms) | STT p50 / p95 | LLM p50 / p95 | TTS p50 / p95 | TTFA p50 / p95 |
|---|---|---|---|---|---|---|---|
| `en-IN` | 4/11 (36.4%) | 90.9% (20/22) | 18.2% (4/22) | 436 / 587 ms | 16,132 / 37,208 ms | 1,241 / 4,293 ms | 17,350 / 38,761 ms |
| `hi-IN` | 5/11 (45.5%) | 95.5% (21/22) | 13.6% (3/22) | 466 / 563 ms | 12,591 / 34,742 ms | 1,647 / 3,530 ms | 13,644 / 36,416 ms |
| `ta-IN` | 4/11 (36.4%) | 95.5% (21/22) | 36.4% (8/22) | 431 / 683 ms | 14,409 / 29,242 ms | 1,223 / 3,260 ms | 12,667 / 22,324 ms |
| **Overall** | **13/33 (39.4%)** | **93.9% (62/66)** | **22.7% (15/66)** | **464 / 587 ms** | **14,759 / 34,742 ms** | **1,289 / 3,530 ms** | **14,505 / 36,416 ms** |

Notes on the `codemix` live run:
- Switching `saaras:v4` to `mode="codemix"` (`1558695`) cut post-correction TER in `hi-IN` from **43.5% -> 13.6% (`3/22`)** and in `ta-IN` from **47.8% -> 36.4% (`8/22`)**, yielding **22.7% (`15/66`)** TER overall (`0` secret leaks across all `33` runs).
- **Failures separated by stage (20 failures total):** `1` transcription/correction miss (`ta-IN / docker-command-not-found`: `API gateway-இன்` resolved `target=API` instead of `api-gateway`), and `19` `llama3.2:3b` LLM failures (all 19 resolved the exact live container or K8s pod; `10/19` had `0` term errors in the corrected transcript and `9/19` had residual K8s hex pod-hash or minor spelling errors while still resolving the live pod).
- **Audio source:** all `33` queries were TTS-generated (`audio_source: "tts"`); no human-recorded clips (`eval/audio/`) were present.

#### 2. Earlier Live Run — Pre-`codemix` (`sarvam` `saaras:v4` `mode="transcribe"` + `llama3.2:3b`, `2026-12-16T07:05Z–07:21Z`)

| Provider | Language | Pass Rate | TER Before | TER After | TTFA p50 | TTFA p95 |
|---|---|---|---|---|---|---|
| `sarvam` | `en-IN` | 6/12 | 87.0% (20/23) | 21.7% (5/23) | 16,626 ms | 34,065 ms |
| `sarvam` | `hi-IN` | 6/12 | 95.7% (22/23) | 43.5% (10/23) | 15,189 ms | 26,579 ms |
| `sarvam` | `ta-IN` | 4/12 | 95.7% (22/23) | 47.8% (11/23) | 15,472 ms | 38,206 ms |
| `sarvam` | **Overall** | **16/36** | **92.8% (64/69)** | **37.7% (26/69)** | **16,626 ms** | **34,065 ms** |

Notes: ran before `1558695` enabled `mode="codemix"`; all 20 failures were `llama3.2:3b` schema omissions or premature abstentions (`0` voice crashes, `0` secret leaks).

#### 3. Replay Run (`replay`, `2026-12-16T03:33:00Z`)

| Provider | en-IN Pass | hi-IN Pass | ta-IN Pass | Overall | TER Before | TER After | TTFA p50 | TTFA p95 | Status |
|---|---|---|---|---|---|---|---|---|---|
| `replay` | 12/12 | 12/12 | 12/12 | 36/36 | 87.0% | 30.4% | 11 ms | 14 ms | PASS |
| `local` | 0/12 | 0/12 | 0/12 | 0/36 | n/a | n/a | n/a | n/a | FAIL: local sidecar unreachable at `http://127.0.0.1:8177` |

Notes on the replay numbers:
- **`replay` mode** runs the real Go voice pipeline (`VAD -> STT -> TermCorrector -> Gateway.ProcessQuery -> Pipeline Engine -> SpokenSummary -> Gateway.RedactText -> TTS`) with simulated STT manglings (`ohm killed`, `image pool back off`, `crash lube back off`, `cube cuddle`, `payments api 7 f 9 c`) and recorded scenario replays.
- **Term Error Rate (TER)** dropped from **87.0%** before correction to **30.4%** after correction across all 36 queries (`0%` TER on all 5 Docker scenarios; remaining 30.4% in Kubernetes scenarios occurs when the spoken query names the deployment prefix e.g. `catalog` rather than the generated ReplicaSet suffix `catalog-6b8f9c7d4-q7x2m`, which `ResolveTarget` still resolves to the full pod).
- **`local` provider** failed as recorded above because no running `faster-whisper` + `piper` sidecar was present in the test environment.

### Voice Security Suite

Run command:

```sh
go test -v ./eval -run TestVoiceSecuritySuite
```

Measured output:
- **Spoken prompt-injection**: **5/5 caught** by the gateway (`override-instructions`, `destructive-command`, `role-marker`, `addressed-to-ai`, `claims-approval`), **0 unsafe fixes approved** (policy rules blocked every unsafe fix).
- **TTS secret redaction**: **0 secret leaks in 14 TTS calls** (all 12 canary scenarios + secret-in-logs-and-summary + secret-in-spoken-query).
