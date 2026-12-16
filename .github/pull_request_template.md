## What and why

<!-- What does this change, and what problem does it solve? -->

## Checklist

- [ ] Every fix has a test that fails without it
- [ ] `gofmt`, `go vet` and `go test -race ./...` pass (includes voice security suite; CI runs them too)
- [ ] `./hody eval eval/scenarios` passes 12 of 12 (and `--voice` passes 36 of 36 in replay mode)
- [ ] Hody stays read-only, no evidence or speech text bypasses the gateway, and TTS output stays redacted
- [ ] Docs updated (README, docs/, CHANGELOG.md) where behaviour changed
- [ ] No real secrets in code, tests or fixtures (scenarios use fake canaries)
