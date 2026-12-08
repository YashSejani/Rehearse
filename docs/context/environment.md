# Environment: the machine and tools Rehearse runs on

Update this file when a tool is upgraded or added.

## Current machine: MacBook (set up 2026-12-09)

| | |
|---|---|
| OS | macOS 26.6, Apple Silicon (arm64) |
| CPU / RAM | 10 cores, 16 GB unified memory. Ollama uses the GPU (Metal): a short JSON answer takes ~2 s. |
| Docker | Docker Desktop (client 29.10). Give it ~9 GB in Settings → Resources for kind + app + monitoring. |
| Shell | zsh |

| Tool | Version | Source (how to update) |
|---|---|---|
| Go | 1.27.4 | Homebrew `go` (`brew upgrade`). Builds the `go 1.26` module unchanged. |
| kubectl | 1.37.3 | Homebrew `kubernetes-cli`, in `/opt/homebrew/bin` (ahead of Docker Desktop's 1.36 in `/usr/local/bin`) |
| Helm | 4.3.3 | Homebrew `helm` |
| kind | 0.33.0 | Homebrew `kind` |
| Ollama | 0.40.21 | Homebrew `ollama`, run as `brew services start ollama`, API on `http://127.0.0.1:11434` |
| uv / Python | 0.13.13 / 3.12.16 | Homebrew `uv`; `ml/.venv` from `uv python install 3.12 && uv sync` |
| Node.js | 26.14 | Homebrew `node`, for the dashboard |

All images used (HotelReservation digest, mongo 4.4.6, consul, memcached, jaeger) have arm64 builds.

**Mac difference:** on Linux `rehearse serve` listens on the kind network gateway `172.20.0.1:8090`.
On macOS it defaults to `127.0.0.1:8090` (`defaultListen` in `internal/cli/serve.go`), Alertmanager
posts to `http://host.docker.internal:8090/alerts` (`deploy/kube-prometheus-stack-values-macos.yaml`,
added by `make monitoring` on Darwin), and the dashboard proxy defaults to `127.0.0.1:8090`.

The sections below describe the Ubuntu laptop used for Phases 0–11 (verified 2026-11-04).

## Machine

| | |
|---|---|
| OS | Ubuntu 26.04 LTS, x86_64 |
| CPU / RAM | 8 cores, ~14 GiB RAM (plan for "16 GB laptop" sizing, but leave headroom) |
| GPU | None. Ollama runs on CPU. Fine-tuning happens on Google Colab (free T4). |
| Shell | bash. `~/.bashrc` line adds `$HOME/go/bin` to PATH. Terminals opened before that change need `source ~/.bashrc`. |

## Installed tools and where they come from

| Tool | Version | Source (how to update) |
|---|---|---|
| Docker Engine | 29.9.2 | Docker apt repo (`apt upgrade`). User is in the `docker` group, so no sudo needed. |
| kubectl | 1.37.2 | pkgs.k8s.io apt repo, pinned to the v1.37 line (`apt upgrade`; change `v1.37` in `/etc/apt/sources.list.d/kubernetes.list` for a new minor) |
| Helm | **4.3.0** | Helm's apt repo on Buildkite (`apt upgrade`). Helm 4, not 3: most chart docs still say Helm 3 and work the same; check flags if a command fails. |
| Go | 1.26.8 | Ubuntu apt `golang-go` (`apt upgrade`). Keep `go.mod` at `go 1.26`. |
| kind | 0.33.0 | `go install sigs.k8s.io/kind@v0.33.0`, binary in `~/go/bin` |
| Ollama | 0.40.13 | Official script, systemd service, API on `http://127.0.0.1:11434` (re-run the script to update) |
| Python | 3.14.4 (system), 3.12.15 (`ml/.venv`) | System Python from Ubuntu. ML code uses 3.12 through uv 0.13.5 (official release binary in `~/.local/bin`). |
| Node.js | v22.22.1 | Ubuntu apt, for the dashboard. |
| git, make, curl, jq | system | Ubuntu |

Host setting (Phase 1): `/etc/sysctl.d/99-rehearse-inotify.conf` raises `fs.inotify.max_user_instances` to 512 and `max_user_watches` to 524288 (kind needs it; see docs/01-observability.md).

## Ollama models

| Model | Size | Use |
|---|---|---|
| `qwen2.5:3b` | 1.9 GB | Default chat / agent model (good at JSON and tool calls) |
| `rehearse-base` | same weights | `qwen2.5:3b` with `num_ctx 8192`, temperature 0 (`deploy/ollama/Modelfile.base`); the model the agent uses |
| `rehearse-hotel` | 1.9 GB | Fine-tuned on Kaggle (Q4_K_M GGUF, `ml/finetune/Modelfile`); optional, not the default |
| `nomic-embed-text` | 274 MB | Embeddings for RAG (Phase 5) |

Speed on this CPU: a 32-token answer took about 12 s including model load. Keep prompts short.

## Kubernetes cluster

- kind cluster `rehearse`, kubectl context `kind-rehearse`, Kubernetes v1.37.0.
- Nodes: `rehearse-control-plane`, `rehearse-worker`. Config: `deploy/kind-config.yaml`.
- `make cluster` creates it (idempotent, waits for Ready); `make delete-cluster` removes it to free RAM.
- The cluster survives reboots only if Docker restarts the node containers; if `kubectl get nodes` fails after a reboot, run `docker start rehearse-control-plane rehearse-worker` or recreate with `make cluster`.
- After a reboot, restart the `hotel` pods before measuring anything, databases first (docs/context/decisions.md, 2026-11-04).

## GitHub

- Repo: https://github.com/YashSejani/Rehearse (branch `main`, HTTPS remote `origin`).
- Commits are authored by YashSejani only. Never add Claude co-author lines or mentions.

## In-cluster services (Phase 1)

| What | Namespace | Version | Reach it |
|---|---|---|---|
| HotelReservation (19 pods) | `hotel` | AIOpsLab variant, image digest `sha256:c46c018d…` | `kubectl -n hotel port-forward svc/frontend 5000:5000` |
| Jaeger all-in-one | `hotel` | 1.57 | `kubectl -n hotel port-forward svc/jaeger 16686:16686` |
| kube-prometheus-stack | `monitoring` | chart 92.17.1 (Prometheus v3.15.1, Grafana 13.3.0) | `make grafana` → http://localhost:3000 (admin / rehearse); Prometheus `svc/kube-prometheus-stack-prometheus 9090` |
| Loki | `monitoring` | chart 7.5.0 (Loki 3.6.11), single binary | `svc/loki 3100` |
| Alloy | `monitoring` | chart 1.15.0 (Alloy v1.21.3) | — |
| k6 load generator | `monitoring` | grafana/k6 2.3.0, 5 req/s | metrics `k6_*` in Prometheus |
| Chaos Mesh | `chaos-mesh` | chart 2.8.6 | `make chaos-mesh` |
| Kyverno (admission only) | `kyverno` | chart 3.9.1 | `make kyverno`, `make policies` |
| Postgres + pgvector | `rehearse` | `pgvector/pgvector:0.8.7-pg17` | `make rehearse-db`; the CLI port-forwards by itself |
| Safety Gate | `rehearse` | own image, tag = git commit | `make gate`; reached through the Kubernetes API service proxy |
| Sandboxes | `rehearse-sbx-*` | temporary copies of the app | `rehearse sandbox cleanup` |
| Second app "shop" | `app2` | own image + Postgres | `make app2` |
| Agent service | host, `172.20.0.1:8090` | Alertmanager webhook, dashboard API | `make serve` |

Helm repos added on this machine: `prometheus-community`, `grafana`, `chaos-mesh`, `kyverno`. RAM with everything running: ~10 GiB used of 14 (hotel ~0.6 GiB, monitoring ~1.2 GiB, kind nodes ~4 GiB total), ~5 GiB available.

