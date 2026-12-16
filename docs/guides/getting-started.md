# Getting started

This guide takes you from nothing to your first diagnosis in about ten
minutes. You'll crash a container on purpose and watch Hody explain why.

**You need:** a Mac, Linux or Windows machine with
[Docker](https://docs.docker.com/get-docker/) running, and an AI model
(step 2). Kubernetes is optional.

## 1. Install Hody

On macOS, with [Homebrew](https://brew.sh):

```sh
brew install astro-dally/tap/hody
```

On Linux, macOS or Windows without Homebrew: download the file for your
system from the [Releases page](https://github.com/astro-dally/Hody-AI/releases),
check it against `checksums.txt`, unpack it and put `hody` somewhere on your
PATH. To build from source instead, you need Go 1.26 or newer:

```sh
git clone https://github.com/astro-dally/Hody-AI.git
cd Hody-AI
go build -o hody ./cmd/hody
```

Run `hody` on its own. You should see the hoodie mascot and a list of
commands.

## 2. Choose an AI model

Hody works with any model behind an OpenAI-compatible API. It tells Hody
where the model is through three environment variables.

### Option A: a local model with Ollama (free, nothing leaves your machine)

Install [Ollama](https://ollama.com), then:

```sh
OLLAMA_CONTEXT_LENGTH=16384 ollama serve     # in its own terminal; Hody's prompts need the larger context
ollama pull qwen3:32b
export HODY_LLM_BASE_URL=http://localhost:11434/v1
export HODY_LLM_MODEL=qwen3:32b
export HODY_LLM_TIMEOUT=900                  # seconds per request; local models can be slow
```

Hody's live tests used `qwen3:32b` and `qwen3:30b`, which want a GPU or a lot
of memory (the 32b model is about 20 GB). Smaller models run on more
machines, but they are untested with Hody and diagnose worse.

**Model on another machine?** If a GPU machine you can reach over SSH runs
Ollama, forward its port and keep the same settings:

```sh
ssh -N -L 11434:localhost:11434 you@gpu-machine &
```

### Option B: a hosted API

```sh
export HODY_LLM_BASE_URL=https://api.example.com/v1
export HODY_LLM_MODEL=your-model
export HODY_LLM_API_KEY=sk-...
```

The provider sees the evidence Hody sends, with secrets already replaced by
`[SECRET_1]` and so on. Redaction is careful but heuristic; read
[Security](../security/threat-model.md) before using a hosted model on sensitive systems.

To keep the settings, add the `export` lines to your shell profile
(`~/.zshrc` or `~/.bashrc`).

## 3. Check your setup

```sh
hody doctor
```

```
Hody doctor

  ✓ Docker      reachable at /Users/you/.docker/run/docker.sock (1 containers)
  ✗ Kubernetes  no cluster configured
                → only needed for pods: check that "kubectl get pods" works, or pass --kubeconfig
  ✓ AI model    qwen3:32b at http://localhost:11434/v1

Ready: Hody can diagnose Docker containers.
```

Doctor only reads: it lists containers, asks the cluster for its version and
asks the model server which models it has. It sends nothing to the model.
Fix anything marked ✗ that you need (see [Troubleshooting](#troubleshooting)).

## 4. Your first diagnosis

Start a container that is allowed 32 MB of memory and then tries to use a
gigabyte, so it gets killed:

```sh
docker run -d --name oops -m 32m python:3.12-slim python -c "x=' '*10**9"
```

Ask Hody why it died:

```sh
hody diagnose docker oops
```

With a local model this takes a few minutes. Hody prints the result when it
is done:

```
Hody diagnosis 28a9b85615d67737 for docker oops: complete

What failed: container exited with code 137 and oomKilled=true (E1)

Root cause (oom_killed): Container was killed for exceeding 32MB memory limit
due to memory-intensive Python command
Faulty object: container oops   field: mem_limit

Cited evidence:
--- E1 from docker.inspect_container ---
  state: status=exited exitCode=137 oomKilled=true restartCount=0
  env: GPG_KEY=[SECRET_1]
  ...

Proposed fix (not applied) against E4:
--- a/docker-compose.yml
+++ b/docker-compose.yml
@@ -9,4 +9,4 @@
       - GPG_KEY=[SECRET_1]
       - PYTHON_VERSION=3.12.16
       - PYTHON_SHA256=b5796915dc45...
-    mem_limit: 33554432
+    mem_limit: 1073741824

Review verdict: APPROVE (policy: approve, critic: approve)
```

How to read it:

- **What failed** is the symptom the evidence shows. **Root cause** is why,
  with the object and the setting at fault.
- **Cited evidence** is the proof. `E1`, `E2` and so on are the clues Hody
  collected. `[SECRET_1]` is a value Hody hid from the AI: here, the
  `GPG_KEY` that official Python images carry.
- **Proposed fix** is a diff against the container's configuration, written
  as a compose file. Hody never applies it.
- **Review verdict** combines 11 safety rules and a separate AI critic. The
  stricter one wins: `approve`, `warn` or `block`.

Clean up when you're done:

```sh
docker rm -f oops
```

## 5. The web page

```sh
hody serve
```

Open <http://127.0.0.1:8080>. You can start a diagnosis there, watch it
work, and read earlier ones. Diagnoses started from the command line show up
too. The page only listens on your own machine; `/` and session pages run no
JavaScript, while `/voice` ("Ask by voice") uses only local script for
microphone capture and audio playback.

## 6. A Kubernetes pod

You need `kubectl` and a cluster. A throwaway one with
[kind](https://kind.sigs.k8s.io) works:

```sh
kind create cluster
kubectl create deployment web --image=nginx:1.27.O    # a typo: the letter O instead of zero
kubectl get pods                                      # wait for ErrImagePull, note the pod's name
hody diagnose k8s pod/web-<the-rest-of-the-name> -n default
```

When you're done: `kind delete cluster`.

**Fix against your own file.** By default Hody writes the fix against the
configuration it reads from the live object. To get a diff against your own
manifest or compose file instead, pass it:

```sh
hody diagnose k8s pod/api-7d9f8b6c5d-x2k9p -n shop --file deploy/api.yaml
```

Run `hody diagnose --help` for every option, including `--json`.

## Run Hody in a container or a cluster

The image is meant for Kubernetes and CI:

```sh
docker run --rm ghcr.io/astro-dally/hody version
```

To diagnose Docker containers from inside a container, Hody needs Docker's
socket:

```sh
docker run --rm \
  -v /var/run/docker.sock:/var/run/docker.sock \
  -e HODY_LLM_BASE_URL -e HODY_LLM_API_KEY -e HODY_LLM_MODEL \
  ghcr.io/astro-dally/hody diagnose docker <container>
```

Know what that mount means: whoever holds Docker's socket controls Docker,
and adding `:ro` doesn't change that (it makes the socket file read-only,
not the Docker API). Hody's own client only sends read requests to an
allowlist of paths, which is enforced and tested, but on your own machine
the installed binary is the simpler, safer choice.

**Kubernetes permissions.** Give Hody the minimal read-only role, bound in
each namespace it may read:

```sh
kubectl apply -f deploy/readonly-clusterrole.yaml
bash deploy/check-readonly-rbac.sh    # on a throwaway cluster: checks it allows reads and nothing else
```

The role can read pods, logs, events, configuration and ConfigMaps, and
cannot read Secrets, change anything, or exec into pods. CI runs that check
on every push.

## Troubleshooting

**"Docker: not reachable".** Start Docker Desktop (or Colima, OrbStack, your
Docker daemon). Hody finds the usual sockets on its own. For another
location, set `DOCKER_HOST=unix:///path/to/docker.sock` or pass `--socket`.

**"Kubernetes: not reachable".** Only matters for pods. Check that
`kubectl get pods` works, or pass `--kubeconfig`.

**"AI model: not configured" or "no model server".** Check the three
`HODY_LLM_*` variables in the terminal you run Hody from, and that the
model server is running (`ollama list` for Ollama).

**"the server does not have qwen3:32b".** Pull it (`ollama pull qwen3:32b`),
or set `HODY_LLM_MODEL` to a model the server has.

**The diagnosis times out.** Local models can take minutes per answer. Raise
`HODY_LLM_TIMEOUT` (in seconds), and start Ollama with
`OLLAMA_CONTEXT_LENGTH=16384` so long prompts aren't cut short.

**macOS says it "cannot verify" hody.** The binaries are not notarised by
Apple. Run `xattr -dr com.apple.quarantine "$(which hody)"` once.

**Hody says "not enough evidence".** That is a real answer: the clues show
the failure but not why it happened. The report lists what to check next.

**Where is my data?** Diagnoses and the audit log are saved under `~/.hody`.
Set `HODY_DATA_DIR` to put them elsewhere.

Still stuck? [Open an issue](https://github.com/astro-dally/Hody-AI/issues/new/choose)
with the output of `hody version` and `hody doctor`, after removing anything
private.

## Next steps

- [Usage](usage.md): every command and option, with longer walkthroughs.
- [Voice mode](../voice/voice-mode.md): ask questions aloud from the CLI or `/voice`.
- [How Hody works](../architecture/overview.md), and [what its safety promises cover](../security/threat-model.md).
- [Contribute](../../CONTRIBUTING.md): help Hody learn a new failure type.
