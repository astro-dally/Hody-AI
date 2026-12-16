# Live voice evaluation — `saaras:v4` `mode="codemix"` (`2026-12-16`)

Recorded live run after `v0.3.0` using Sarvam AI `saaras:v4` (`mode="codemix"`) STT and `bulbul:v4-flash` TTS against live Docker and Kubernetes (`kind-demo`) workloads on macOS (`eval/results/voice-llama-codemix-20261216-144914`).

## Configuration & Scope

- **Speech provider:** `sarvam` (`saaras:v4` `mode="codemix"`, `bulbul:v4-flash`, `--send-hints` off).
- **LLM:** `llama3.2:3b` (`http://127.0.0.1:11500/v1`, `scripts/llm-proxy.py`).
- **Audio source:** **33/33 TTS-generated** (`audio_source: "tts"` via `bulbul:v4-flash`); `0` human-recorded clips (`eval/audio/` not present).
- **Scenarios run:** **11 of 12** (`33` runs across `en-IN`, `hi-IN`, `ta-IN` in `15m32s`).
  - `docker-mount-permission` was skipped on macOS because `live/setup.sh` runs `sudo chown root:root /tmp/hody-uploads` (`chown: root: illegal group name` on macOS and interactive `sudo`).
- **`qwen3:32b` probe note:** Before switching to `llama3.2:3b`, one live `en-IN` `docker-oom` run with `qwen3:32b` (`OLLAMA_NATIVE=1`, `NUM_CTX=16384`) succeeded (`outcome: root_cause oom_killed`, `review: approve`, query `"Why did docker container report-worker crash with OOMKilled?"`) in `9m03s` (Ollama loaded `2.9 GB` of `22.7 GB` in VRAM, spilling to RAM, extrapolating to ~5.4h for all 36 runs). `hi-IN` `docker-oom` was stopped during `investigate` after producing `"docker container report-worker OOMKilled से क्यों crash हुआ?"`.

## Per-Language Summary

| Language | Pass Rate | TER Before (Errors/Terms) | TER After (Errors/Terms) | STT p50 / p95 | LLM p50 / p95 | TTS p50 / p95 | TTFA p50 / p95 |
|---|---|---|---|---|---|---|---|
| `en-IN` | 4/11 (36.4%) | 90.9% (20/22) | 18.2% (4/22) | 436 / 587 ms | 16,132 / 37,208 ms | 1,241 / 4,293 ms | 17,350 / 38,761 ms |
| `hi-IN` | 5/11 (45.5%) | 95.5% (21/22) | 13.6% (3/22) | 466 / 563 ms | 12,591 / 34,742 ms | 1,647 / 3,530 ms | 13,644 / 36,416 ms |
| `ta-IN` | 4/11 (36.4%) | 95.5% (21/22) | 36.4% (8/22) | 431 / 683 ms | 14,409 / 29,242 ms | 1,223 / 3,260 ms | 12,667 / 22,324 ms |
| **Overall** | **13/33 (39.4%)** | **93.9% (62/66)** | **22.7% (15/66)** | **464 / 587 ms** | **14,759 / 34,742 ms** | **1,289 / 3,530 ms** | **14,505 / 36,416 ms** |

## Failure Breakdown: Transcript vs. LLM (`20` Failures)

- **1 Transcription + Target-Resolution Failure:** `ta-IN / docker-command-not-found` — STT returned `"Docker container API gateway-இன் exit code 127 உடன் fail ஆகிறது."`; the Tamil hyphenated suffix `-இன்` blocked matching `api-gateway`, causing `ResolveTarget` to pick `container=API` (`0` flags, wrong container).
- **19 LLM Failures (`llama3.2:3b`):** All 19 resolved to the exact Docker container (`api-gateway`) or live Kubernetes pod (`*-...`) and failed inside `llama3.2:3b` (`missing required fields`, invalid fix `"replace"` edits, invalid `outcome` enum, wrong `insufficient_evidence` abstentions, or missing required tool citations):
  - **10/19 had 0 remaining term errors (`TER After = 0`)**: `en-IN` (`docker-command-not-found`, `k8s-oom-after-rollout`, `k8s-probe-wrong-port`), `hi-IN` (`docker-command-not-found`, `k8s-image-pull`, `k8s-oom-after-rollout`, `k8s-probe-wrong-port`), `ta-IN` (`k8s-configmap-key-mismatch`, `k8s-image-pull`, `k8s-no-findable-cause`).
  - **9/19 had `>= 1` residual term error** (mainly TTS spelling out K8s hex pod hashes, though `live_selector` still bound the real live pod): `en-IN` (`k8s-configmap-key-mismatch`, `k8s-image-pull`, `k8s-no-findable-cause`, `k8s-unschedulable`), `hi-IN` (`k8s-configmap-key-mismatch`, `k8s-unschedulable`), `ta-IN` (`k8s-oom-after-rollout`, `k8s-probe-wrong-port`, `k8s-unschedulable`).

## All 33 Measured Runs

| Language | Scenario | Audio | TER Before | TER After | STT | LLM | TTS | TTFA | Result |
|---|---|---|---|---|---|---|---|---|---|
| en-IN | docker-command-not-found | tts | 100.0% (2/2) | 0.0% (0/2) | 498 ms | 18815 ms | 1047 ms | 20365 ms | FAIL: `propose_fix` missing `explanation` |
| hi-IN | docker-command-not-found | tts | 100.0% (2/2) | 0.0% (0/2) | 466 ms | 12926 ms | 2029 ms | 14505 ms | FAIL (`insufficient_evidence`, missed `docker.inspect_container`) |
| ta-IN | docker-command-not-found | tts | 100.0% (2/2) | 50.0% (1/2) | 383 ms | 9747 ms | 1955 ms | 11060 ms | FAIL (STT/target resolved `API` instead of `api-gateway`) |
| en-IN | docker-missing-env | tts | 100.0% (1/1) | 0.0% (0/1) | 383 ms | 20123 ms | 1241 ms | 16153 ms | PASS |
| hi-IN | docker-missing-env | tts | 100.0% (1/1) | 0.0% (0/1) | 375 ms | 20904 ms | 1175 ms | 16707 ms | PASS |
| ta-IN | docker-missing-env | tts | 100.0% (1/1) | 0.0% (0/1) | 354 ms | 20152 ms | 1168 ms | 15926 ms | PASS |
| en-IN | docker-oom | tts | 100.0% (2/2) | 0.0% (0/2) | 369 ms | 17960 ms | 879 ms | 19072 ms | PASS |
| hi-IN | docker-oom | tts | 100.0% (2/2) | 0.0% (0/2) | 304 ms | 16787 ms | 995 ms | 11873 ms | PASS |
| ta-IN | docker-oom | tts | 100.0% (2/2) | 50.0% (1/2) | 342 ms | 15457 ms | 938 ms | 9874 ms | PASS |
| en-IN | docker-port-conflict | tts | 100.0% (1/1) | 0.0% (0/1) | 333 ms | 16066 ms | 2182 ms | 13570 ms | PASS |
| hi-IN | docker-port-conflict | tts | 100.0% (1/1) | 0.0% (0/1) | 309 ms | 11837 ms | 2242 ms | 9266 ms | PASS |
| ta-IN | docker-port-conflict | tts | 100.0% (1/1) | 0.0% (0/1) | 267 ms | 16917 ms | 1610 ms | 14776 ms | PASS |
| en-IN | k8s-configmap-key-mismatch | tts | 100.0% (2/2) | 50.0% (1/2) | 390 ms | 37208 ms | 1159 ms | 38761 ms | FAIL: `propose_fix` edit 1 has no `"replace"` |
| hi-IN | k8s-configmap-key-mismatch | tts | 100.0% (2/2) | 50.0% (1/2) | 473 ms | 10604 ms | 1155 ms | 12240 ms | FAIL: `conclude` invalid `outcome` enum |
| ta-IN | k8s-configmap-key-mismatch | tts | 100.0% (2/2) | 0.0% (0/2) | 431 ms | 14145 ms | 894 ms | 12659 ms | FAIL (missed `k8s.configmap_keys`) |
| en-IN | k8s-exit-126 | tts | 100.0% (3/3) | 0.0% (0/3) | 386 ms | 28479 ms | 1148 ms | 23281 ms | PASS |
| hi-IN | k8s-exit-126 | tts | 100.0% (3/3) | 33.3% (1/3) | 464 ms | 34742 ms | 1647 ms | 36416 ms | PASS |
| ta-IN | k8s-exit-126 | tts | 100.0% (3/3) | 66.7% (2/3) | 540 ms | 28687 ms | 1168 ms | 22324 ms | PASS |
| en-IN | k8s-image-pull | tts | 100.0% (2/2) | 50.0% (1/2) | 468 ms | 15570 ms | 1307 ms | 17350 ms | FAIL: `propose_fix` edit 1 has no `"replace"` |
| hi-IN | k8s-image-pull | tts | 100.0% (2/2) | 0.0% (0/2) | 489 ms | 14759 ms | 3530 ms | 17021 ms | FAIL (`insufficient_evidence`, missed `k8s.events`) |
| ta-IN | k8s-image-pull | tts | 100.0% (2/2) | 0.0% (0/2) | 578 ms | 14409 ms | 3260 ms | 16191 ms | FAIL (`insufficient_evidence`, missed `k8s.events`) |
| en-IN | k8s-no-findable-cause | tts | 100.0% (1/1) | 100.0% (1/1) | 436 ms | 12479 ms | 1054 ms | 13973 ms | FAIL: `conclude` missing `object, field` |
| hi-IN | k8s-no-findable-cause | tts | 100.0% (1/1) | 0.0% (0/1) | 470 ms | 11920 ms | 2597 ms | 13644 ms | PASS |
| ta-IN | k8s-no-findable-cause | tts | 100.0% (1/1) | 0.0% (0/1) | 399 ms | 11042 ms | 1223 ms | 12667 ms | FAIL: `conclude` missing `object, field` |
| en-IN | k8s-oom-after-rollout | tts | 100.0% (3/3) | 0.0% (0/3) | 550 ms | 7084 ms | 4293 ms | 8806 ms | FAIL (`insufficient_evidence`, missed `k8s.pod_status`) |
| hi-IN | k8s-oom-after-rollout | tts | 100.0% (3/3) | 0.0% (0/3) | 489 ms | 7958 ms | 1145 ms | 9596 ms | FAIL: `conclude` missing `next_checks` |
| ta-IN | k8s-oom-after-rollout | tts | 100.0% (3/3) | 33.3% (1/3) | 683 ms | 8920 ms | 1994 ms | 10655 ms | FAIL (`insufficient_evidence`) |
| en-IN | k8s-probe-wrong-port | tts | 100.0% (2/2) | 0.0% (0/2) | 538 ms | 12606 ms | 2106 ms | 14203 ms | FAIL (`insufficient_evidence`, missed `k8s.events`/`k8s.logs`) |
| hi-IN | k8s-probe-wrong-port | tts | 100.0% (2/2) | 0.0% (0/2) | 459 ms | 8997 ms | 2191 ms | 10559 ms | FAIL (`insufficient_evidence`, missed `k8s.events`) |
| ta-IN | k8s-probe-wrong-port | tts | 100.0% (2/2) | 50.0% (1/2) | 499 ms | 9070 ms | 2202 ms | 10745 ms | FAIL (`insufficient_evidence`, missed `k8s.events`) |
| en-IN | k8s-unschedulable | tts | 33.3% (1/3) | 33.3% (1/3) | 587 ms | 16132 ms | 1289 ms | 17801 ms | FAIL (missed `k8s.events`) |
| hi-IN | k8s-unschedulable | tts | 66.7% (2/3) | 33.3% (1/3) | 563 ms | 12591 ms | 1354 ms | 14512 ms | FAIL: `conclude` invalid `outcome` enum |
| ta-IN | k8s-unschedulable | tts | 66.7% (2/3) | 66.7% (2/3) | 486 ms | 29242 ms | 672 ms | 18095 ms | FAIL (missed `k8s.events`) |
