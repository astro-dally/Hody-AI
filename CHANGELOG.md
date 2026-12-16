# Changelog

All notable changes to Hody are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions
follow [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Documentation

- A shorter README with an architecture diagram, a clear list of the 12
  failures Hody is tested on, and how to contribute.
- New: a getting-started guide (install to first diagnosis, Kubernetes,
  running in a container, troubleshooting), a roadmap of the next failure
  types, a code of conduct, and a "New failure type" issue form.
- CONTRIBUTING describes the issue, assign, pull request flow and how to
  add a failure type.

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

[0.2.0]: https://github.com/astro-dally/Hody-AI/releases/tag/v0.2.0
[0.1.1]: https://github.com/astro-dally/Hody-AI/releases/tag/v0.1.1
[0.1.0]: https://github.com/astro-dally/Hody-AI/releases/tag/v0.1.0
