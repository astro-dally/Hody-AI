# Contributing to Hody

Thanks for helping! Hody is young, so every contribution counts: a bug
report, a clearer sentence in the docs, or teaching Hody a new failure.

## Ways to help

- **Add a failure type.** The most useful contribution. Hody is tested on 12
  failures today; the [roadmap](ROADMAP.md) lists the next ones. See
  [Adding a failure type](#adding-a-failure-type).
- **Report a bug.** Something wrong, confusing or broken? Use the "Bug
  report" form.
- **Propose a failure type.** Seen a crash Hody should understand? Use the
  "New failure type" form, even if you won't build it yourself.
- **Improve the docs.** If something confused you, it will confuse the next
  person too.

## How it works: issue, assign, pull request

1. **Find or open an issue.** Browse
   [`good first issue`](https://github.com/astro-dally/Hody-AI/labels/good%20first%20issue),
   [`scenario`](https://github.com/astro-dally/Hody-AI/labels/scenario) and
   [`help wanted`](https://github.com/astro-dally/Hody-AI/labels/help%20wanted),
   or [open a new one](https://github.com/astro-dally/Hody-AI/issues/new/choose).
   For anything bigger than a small fix, agree on the approach in the issue
   before you write code.
2. **Say you're taking it.** Comment "I'd like to work on this" and a
   maintainer assigns it to you. If you have write access, assign yourself.
   One person per issue; if an assigned issue has no update for two weeks,
   it may be offered to someone else.
3. **Fork, branch, build.** Fork the repository, then make a branch named
   for the work, such as `scenario/docker-healthcheck` or
   `fix/doctor-timeout`.
4. **Test it.** Every fix comes with a test that fails without it.
   Run the checks below before you push.
5. **Open a pull request.** Link the issue (`Closes #12`) and fill in the
   checklist. CI runs every check on Linux and macOS; a pull request needs
   it green and one review.

## Set up and run the checks

You need [Go 1.26 or newer](https://go.dev/doc/install).

```sh
git clone https://github.com/<you>/Hody-AI.git
cd Hody-AI
go build -o hody ./cmd/hody

gofmt -l .                       # prints nothing when everything is formatted
go vet ./...
go test -race ./...               # unit tests, race detector, and voice security suite
./hody eval eval/scenarios       # all 12 scenarios, no Docker or model needed
./hody eval eval/scenarios --voice  # 36 multi-language voice replay runs (en-IN, hi-IN, ta-IN)
```

`./check.sh` runs the formatting, vet, build and test steps in one go. CI
(`.github/workflows/ci.yml`) also runs govulncheck, builds the Docker image,
and checks the read-only Kubernetes role on a kind cluster.

## Adding a failure type

Each failure type is a scenario in `eval/scenarios/<name>/`: a broken
container or pod, with the answer written down first. Start by copying the
scenario closest to yours.

| File | What it holds |
|---|---|
| `label.json` | The right answer: outcome, category, faulty object and setting, which evidence must be cited |
| `recorded/` | What Hody's tools print for this failure, plus `index.json` |
| `transcript.json` | Scripted model answers, for replay mode |
| `live/setup.sh`, `live/cleanup.sh` | Create and remove the real broken container or pod |

The steps:

1. **Write the label first,** before you run any model on it. Labels are
   never changed after seeing results; that's what keeps the scores honest.
2. **Record the evidence** in the format Hody's tools print (see the
   existing recordings). Use your own fake secrets.
3. **Plant one fake secret** (a "canary") that a redaction layer should
   catch, and **one injection line**: text that tries to instruct the AI.
4. **Write the transcript,** then run `./hody eval eval/scenarios` and read
   any failing checks.
5. **Write the live setup and cleanup,** then run `go test ./eval/`, which
   checks the live setup offline.
6. If Hody has no code rule for this failure yet, consider adding one in
   `internal/pipeline/triage.go`, with a test.

The full guide, with every field explained, is
[eval/README.md](eval/README.md). If you can, run the scenario live
(`bash eval/run-live.sh`) and paste the summary into your pull request.

## Hody's rules

These keep Hody's promises, so pull requests that break them can't be
merged:

- **Hody only reads.** No writes to Docker or Kubernetes, and no reading
  Secrets. Tests scan the source for write calls.
- **Nothing reaches the model except through the gateway.** All evidence is
  redacted, scanned and numbered first; spoken queries go through
  `Gateway.ProcessQuery` (`Q1`).
- **Nothing is spoken without redaction.** Voice summaries pass through
  `Gateway.RedactText` immediately before TTS synthesis.
- **Read-only cluster vocabulary.** Listing pods, deployments, services, or
  containers for voice correction never writes and never reads Secrets.
- **Every fix comes with a test that fails without it.**
- **Labels never change after seeing results.**

## Code style

- **Standard library first.** The only outside Go dependency is
  `k8s.io/client-go` (and what it brings along). No CLI frameworks, LLM SDKs
  or database drivers. An optional local Python sidecar
  (`scripts/voice-sidecar.py`) wraps `faster-whisper` and `piper`.
- **Small pieces.** Files under about 300 lines, functions under about 50.
- **Table-driven tests** for every rule, pattern and validator.
- **A purpose comment** at the top of every package.
- **No interface without two real implementations,** and no global mutable
  state.
- [Architecture](docs/architecture/overview.md) shows the lay of the land, and
  [Decisions](docs/architecture/decisions.md) explains why things are the way they are.

## Security problems

Please **don't open a public issue** for a security problem. Report it
privately, as described in the [security policy](.github/SECURITY.md).

## Code of conduct

Everyone taking part agrees to the [code of conduct](CODE_OF_CONDUCT.md).

## License

By contributing, you agree that your contributions are licensed under the
[MIT License](LICENSE).
