<p align="center">
  <img src="docs/images/logo.svg" alt="Hody" width="340">
</p>

<p align="center">
  <strong>Find out why your container crashed, without showing your secrets to the AI.</strong>
</p>

<p align="center">
  <a href="https://github.com/astro-dally/Hody-AI/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/astro-dally/Hody-AI/actions/workflows/ci.yml/badge.svg"></a>
  <a href="https://github.com/astro-dally/Hody-AI/releases"><img alt="Release" src="https://img.shields.io/github/v/release/astro-dally/Hody-AI?sort=semver"></a>
  <a href="go.mod"><img alt="Go version" src="https://img.shields.io/github/go-mod/go-version/astro-dally/Hody-AI"></a>
  <a href="LICENSE"><img alt="License: MIT" src="https://img.shields.io/github/license/astro-dally/Hody-AI"></a>
</p>

<p align="center">
  <a href="docs/guides/getting-started.md">Getting started</a> ·
  <a href="#how-it-works">How it works</a> ·
  <a href="#voice-mode">Voice mode</a> ·
  <a href="#what-hody-can-diagnose">What it diagnoses</a> ·
  <a href="docs/README.md">Docs</a> ·
  <a href="CONTRIBUTING.md">Contributing</a>
</p>

---

Hody is a command-line tool and local web page that tells you **why a Docker
container or Kubernetes pod failed** — via terminal, web UI, or **voice**
(English, Hindi, Tamil, and code-mixed speech). It gathers the clues, hides
passwords and keys before an AI model or speech synthesizer sees anything,
checks the AI's answer against the evidence, and safety-reviews any fix it
suggests.

**Hody only reads.** It never changes your containers, cluster or files, and
it never applies a fix. You decide.

Why build it? Read the story:
[Stop pasting your logs into a chatbot](https://medium.com/@astro_dally/stop-pasting-your-logs-into-a-chatbot-f24932e8310c).

<p align="center">
  <img src="docs/images/web-diagnosis.png" alt="Hody's web page showing a diagnosis: the hoodie mascot, the steps as knots on a drawstring, a green care label saying the fix looks safe, what failed, why, the cited evidence and a coloured diff" width="720">
</p>

## Quick start

```sh
brew install astro-dally/tap/hody        # macOS; Linux and Windows: see Install
ollama pull qwen3:32b                    # a local AI model, or use any OpenAI-compatible API
export HODY_LLM_BASE_URL=http://localhost:11434/v1 HODY_LLM_MODEL=qwen3:32b

hody doctor                              # checks Docker, Kubernetes and the AI
hody diagnose docker my-container        # or: hody serve, for the web page
hody voice --file query.wav              # or ask by voice (mic / WAV -> answer.wav)
```

New to Hody? **[Getting started](docs/guides/getting-started.md)** takes you from
install to your first diagnosis in about ten minutes, using a container that
crashes on purpose.

## How it works

<p align="center">
  <img src="docs/images/architecture.svg" alt="How Hody works: your container or pod is read with read-only tools; every clue passes the gateway, which hides secrets, flags injected instructions and numbers the evidence, before the AI model sees it; the model may ask for more clues; Hody checks the answer, builds the fix as a real diff and reviews it with 11 safety rules and an AI critic; you get the cause, the proof and a reviewed fix." width="760">
</p>

Hody makes five promises:

| Promise | What it means |
|---|---|
| **Secrets stay hidden** | Passwords, tokens and keys become `[SECRET_1]` before the AI sees anything. |
| **Hard to trick** | Log lines that try to instruct the AI are flagged and passed on as plain data. The AI can only ask for read-only clues about the target you chose. |
| **Claims need proof** | The AI must cite evidence. Code checks that the evidence exists and shows the failure it names. |
| **Fixes are reviewed** | 11 safety rules and a separate AI critic review every fix. The stricter answer wins. |
| **"I don't know" is allowed** | When the evidence doesn't show a cause, Hody should say so instead of guessing. |

These are design goals backed by tests, not guarantees.
[Security](docs/security/threat-model.md) lists what each promise covers, and what it doesn't.

## What Hody can diagnose

You can point Hody at any failed container or pod. These **12 failures** are
the ones it is tested on, end to end, in replay and against real Docker and
Kubernetes:

| Docker | Kubernetes |
|---|---|
| Out of memory (exit code 137) | Out of memory after a rollout |
| Command not found (exit code 127) | Image can't be pulled |
| Port already in use | Script not executable (exit code 126) |
| Mounted folder not writable | Not enough room in the cluster |
| Missing environment variable | Liveness probe on the wrong port |
| | ConfigMap key doesn't match |
| | No findable cause, where the right answer is "not enough evidence" |

**Latest live run** (qwen3:32b, real Docker and Kubernetes): 11 of 12 passed
every check. Across four runs, no planted secret reached the AI in 194
requests, and all 48 planted injection lines were caught. The open problem:
in the "no findable cause" case the AI still names a cause.
[Full results](docs/eval/live-eval.md).

**More failures are coming.** The [roadmap](ROADMAP.md) lists the next ones,
and each is a good way to contribute.

## Voice mode

Ask Hody why a container or pod failed by speaking (mic push-to-talk, `--file query.wav`,
or the `/voice` mic button in `hody serve`) and hear back a short, redacted
spoken diagnosis (<= 3 sentences; full diff in the terminal).

- **Swappable STT/TTS**: **Sarvam AI** (`saaras:v4` + `bulbul:v4-flash`, supporting
  English, Hindi, Tamil, and code-mixed speech via `SARVAM_API_KEY`) or a
  zero-key local **faster-whisper + Piper** sidecar.
- **Cluster-aware transcript correction**: Read-only K8s/Docker vocabulary +
  fuzzy/phonetic matching fixes mangled terms (`CrashLoopBackOff`, `kubectl`,
  `report-worker`), reducing technical Term Error Rate from **92.8% → 37.7%**
  live (**87.0% → 21.7%** `en-IN`; **87.0% → 30.4%** replay). Live cluster
  hints (`--send-hints`) are opt-in and off by default.
- **Voice security & streaming**: Transcribed queries pass through the security
  gateway (**5/5** spoken prompt injections caught), spoken summaries pass
  secret redaction before TTS (**0** leaks across 50+ TTS calls), and Sentence 1
  TTS streams while fix review runs.

```sh
# Sarvam AI (SARVAM_API_KEY) or offline local sidecar (--stt=whisper --tts=piper)
hody voice --file query.wav --out answer.wav --play
hody voice                                          # push-to-talk mic
```

See [Voice mode](docs/voice/voice-mode.md) for provider setup, architecture,
and evaluation results.

## Install

| Where | How |
|---|---|
| **macOS** | `brew install astro-dally/tap/hody` |
| **Linux, macOS, Windows** | Download from [Releases](https://github.com/astro-dally/Hody-AI/releases), check it against `checksums.txt`, put `hody` on your PATH |
| **Container image** | `docker pull ghcr.io/astro-dally/hody` (for Kubernetes and CI; see [Getting started](docs/guides/getting-started.md#run-hody-in-a-container-or-a-cluster)) |
| **From source** | `git clone https://github.com/astro-dally/Hody-AI && cd Hody-AI && go build -o hody ./cmd/hody` (Go 1.26+) |

Hody needs Docker or a Kubernetes cluster to diagnose, and an AI model: a
local one through [Ollama](https://ollama.com), or any OpenAI-compatible API.

## Contributing

Hody is young, and help is welcome. The most useful contribution is a **new
failure type**: a broken container or pod that Hody should learn to diagnose.

1. **Pick an issue** labelled
   [`good first issue`](https://github.com/astro-dally/Hody-AI/labels/good%20first%20issue)
   or [`scenario`](https://github.com/astro-dally/Hody-AI/labels/scenario),
   or open one with the "New failure type" form.
2. **Say you're taking it** in a comment, and it gets assigned to you.
3. **Build it, test it, open a pull request.** CI runs every check.

[CONTRIBUTING.md](CONTRIBUTING.md) walks through each step, including how to
add a failure type. Please read the [code of conduct](CODE_OF_CONDUCT.md).
Found a security problem? Report it [privately](.github/SECURITY.md).

## Documentation

See [`docs/README.md`](docs/README.md) for the full index.

| Guide | What's inside |
|---|---|
| [Getting started](docs/guides/getting-started.md) | Install, set up a model, your first diagnosis, troubleshooting |
| [Usage](docs/guides/usage.md) | Every command and option, with walkthroughs |
| [Voice mode](docs/voice/voice-mode.md) | Voice mode setup (Sarvam & local), architecture, and eval results |
| [Architecture](docs/architecture/overview.md) | How the pipeline and the gateway work inside |
| [Security](docs/security/threat-model.md) | The threat model: what each promise covers, and its limits |
| [Live results](docs/eval/live-eval.md) | The recorded live run; earlier runs in `docs/eval/live-runs/` |
| [Build report](docs/reports/build-report.md) | Every finding and fix, including what failed |
| [Design](docs/architecture/design.md) | The mascot, the colour system and its contrast checks |
| [Roadmap](ROADMAP.md) | What's next |
| [Changelog](CHANGELOG.md) | What changed in each release |
| [Releasing](docs/guides/releasing.md) | How releases are built and published |

Hody is one Go binary. Its only dependency outside the standard library is
the Kubernetes client, and it has no LLM SDK: it speaks the OpenAI-compatible
API directly.

## License

[MIT](LICENSE)
