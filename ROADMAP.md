# Roadmap

Where Hody is, and where it's going. Every item can become an issue; if you
want to work on one, [open it](https://github.com/astro-dally/Hody-AI/issues/new/choose)
or comment on the existing one. See [CONTRIBUTING.md](CONTRIBUTING.md).

## Today

- Diagnoses failed Docker containers and Kubernetes pods with any
  OpenAI-compatible model, local or hosted.
- Tested end to end on **12 failures** (5 Docker, 7 Kubernetes). The text
  live run passed 11 of 12 ([results](docs/eval/live-eval.md)).
- **Voice mode** (`hody voice` and `/voice` in `hody serve`): Sarvam AI
  (`saaras:v4` + `bulbul:v4-flash`, `en-IN`/`hi-IN`/`ta-IN`) or local
  `faster-whisper` + `piper`, with cluster-aware transcript correction and the
  same gateway and safety rules ([guide](docs/voice/voice-mode.md)).
- Command line, a local web page, and packages for Homebrew, every platform
  and a container image.

## Next failure types

Each of these is a new scenario: a broken container or pod, a written-down
answer, a fake secret and an injection line. They're listed with the signal
that tells the failure apart.

### Docker

| Failure | What the evidence shows |
|---|---|
| Health check failing | Container `unhealthy`, the health check's output |
| Wrong CPU architecture | `exec format error` (an arm64 image on amd64, or the reverse) |
| Writing to a read-only filesystem | `Read-only file system` with `readonlyRootfs=true` |
| Name doesn't resolve | `could not resolve host` / `Name or service not known` |
| Disk full | `no space left on device` |

### Kubernetes

| Failure | What the evidence shows |
|---|---|
| Init container failing | `Init:CrashLoopBackOff`, the init container's logs |
| Volume claim stuck | Pod `Pending`, PVC `Pending`, no matching storage class |
| Liveness probe too strict | Restarts during a slow start, probe failures before ready |
| Missing Secret reference | `CreateContainerConfigError`, `secret "x" not found` (Hody never reads the Secret) |
| No node matches | `FailedScheduling`: node selector, affinity or taints |
| Private image, no pull secret | `ErrImagePull`, `unauthorized` or `access denied` |
| Over the namespace quota | `exceeded quota` in the ReplicaSet's events |
| Job gives up | `BackoffLimitExceeded` |

## Improvements

- **Saying "not enough evidence" reliably.** In the "no findable cause"
  scenario the model still names a cause, under a category of its own that
  Hody's evidence check can't judge. Ideas: treat hedged language
  ("likely", "may") as abstention, or flag a fix unrelated to the stated
  cause. ([details](docs/reports/build-report.md))
- **`hody check`:** an instant safety check of any container's configuration
  using Hody's 11 rules, with no AI needed.
- **Docker over TCP,** so Hody can sit behind a read-only socket proxy.
- **More models & voice live runs evaluated,** including small laptop models
  and live voice runs using `saaras:v4` codemix mode with `qwen3:32b`.
- **Browser audio modernization:** replace `ScriptProcessorNode` in
  `internal/web/static/voice.js` with an `AudioWorklet` processor.
- **Faster diagnoses** with slow local models.

## Not planned

- **Applying fixes.** Hody only reads; you decide what changes.
- **Scanning images for known vulnerabilities.** Tools like Trivy and Docker
  Scout do that well.
