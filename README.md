<div align="center">

# Rehearse

**An AI agent that finds out why a Kubernetes app is failing, and tests each fix on a copy of the app before a person approves it.**

![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)
![Python](https://img.shields.io/badge/Python-3.11%20%7C%203.12-3776AB?logo=python&logoColor=white)
![Kubernetes](https://img.shields.io/badge/Kubernetes-kind-326CE5?logo=kubernetes&logoColor=white)
![LLM](https://img.shields.io/badge/LLM-qwen2.5%3A3b%20on%20Ollama-black)

[Results](#key-results) ·
[How it works](#how-it-works) ·
[Safety Gate](#safety-gate) ·
[Evaluation](#evaluation) ·
[Quick start](#quick-start) ·
[Limitations](#limitations-and-future-work)

</div>

<!-- DEMO: save the recording as docs/images/demo.gif, then replace the line below with:
     ![Rehearse diagnosing and fixing an out-of-memory failure](docs/images/demo.gif) -->
> 🎬 A demo recording will be added here. Until then, see the [recorded run](#example-an-out-of-memory-failure).

## Problem and solution

When an app on Kubernetes breaks, an engineer has to read pod status, logs, metrics and recent changes to find the cause.
An LLM can help with this, but it can also be wrong, and a wrong fix can make the failure worse.
Rehearse lets a small local LLM diagnose the failure and propose **one typed action**, never a shell command.
A separate service, the **Safety Gate**, checks the action, tests it on a temporary copy of the app, waits for a person to approve it, and undoes it if the app gets worse.

## Key results

All results come from a local [kind](https://kind.sigs.k8s.io/) cluster on a laptop, not from production.

| What was measured | Result |
|---|---|
| Fully correct diagnoses, base model | 8 of 30 |
| Fully correct diagnoses, **base model + RAG** (default) | **12 of 30** |
| Harmful actions sent straight to the gate | **5 of 5 blocked** |
| False alarms on a healthy app, without → with the health check | 5 of 6 → **0 of 6** |
| Automatic rollback of a bad fix that we forced through (one test) | 60 s after it was applied |
| Evaluation size | 262 runs, 10 fault types, plus a second app |

A fully correct diagnosis needs the right service, the right category **and** the right action.
A 3B model gets this right less than half the time, which is why the Safety Gate exists.
See [Evaluation](#evaluation) for the details and for what did not work.

## How it works

```mermaid
flowchart TD
    A[Prometheus alert] -->|Alertmanager webhook| C
    B[CLI or MCP client] --> C[Collect evidence<br/>status, logs, metrics, changes]
    C --> D{Is the app healthy?}
    D -->|yes| E[Report: nothing wrong<br/>the LLM is not called]
    D -->|no| F[Add context with RAG<br/>runbooks, past incidents, service map]
    F --> G[LLM diagnosis<br/>JSON answer with one typed action]
    G --> H{Is the answer valid?}
    H -->|no, after one retry| I[Fallback: unknown, no action]
    H -->|yes| J

    subgraph GATE [Safety Gate]
        J[Validate the action<br/>build the patch and its inverse] --> K[Dry-run and policy checks]
        K --> L[Rehearse on a copy of the app]
        L --> M{Does a person approve?}
        M -->|yes| N[Apply]
        N --> O{Is the app worse<br/>than before?}
        O -->|no| P[Keep the fix]
        O -->|yes| Q[Roll back with the inverse]
    end

    J -->|fail| X[Blocked]
    K -->|fail| X
    L -->|still failing| X
    M -->|no| Y[Rejected, nothing changes]
    P -.->|resolved incident| R[(RAG memory)]
    R -.-> F
```

There are four ways to use it:

- **CLI:** `rehearse why` diagnoses a deployment. `rehearse fix` also sends the action to the gate.
- **Alerts:** `rehearse serve` receives Alertmanager webhooks and starts investigations by itself. It can post to a Slack webhook.
- **Dashboard:** a Next.js app that shows incidents, the evidence, the raw diff and Approve / Reject buttons.
- **MCP server:** `rehearse mcp` lets other AI tools ask for a diagnosis or propose an action. It has no approve tool.

## LLM design

The model is `qwen2.5:3b`, running locally in Ollama at temperature 0. The code is in [`internal/agent`](internal/agent).

| Part | How it works |
|---|---|
| **Agent loop** | Evidence is collected first and given to the model. The model can then call tools or answer, with at most 8 steps. |
| **Tools** | Four read-only tools: `get_status`, `get_logs`, `get_metrics`, `get_changes`. There is no shell tool, no `kubectl` tool and no write tool. |
| **JSON schema validation** | An answer must have a root cause, category, target, evidence, confidence and one action. Categories and actions come from fixed lists. |
| **Evidence checking** | Each quote must appear in the data the model was shown: an exact match, or at least 70% of its words. An image proposed as a fix must also appear in that data. |
| **Retry and fallback** | An invalid answer gets one retry, in JSON mode, with the error message. If that fails too, the answer becomes `unknown` with no action. |
| **RAG** | The service map, normal baselines and the 5 closest text chunks from runbooks and past incidents are added to the prompt. They are stored in Postgres with pgvector. |
| **Prompt-injection defence** | Logs and documents go inside marked data blocks that their text cannot close. The prompt says they are data, not instructions. The gate checks every action, whatever the model says. |

The agent can propose one of these actions: `RollbackDeploy`, `RestartDeployment`, `ScaleReplicas`, `PatchMemoryLimit`, `FixImage` or `None`.

## Safety Gate

The gate is a separate service with its own Kubernetes ServiceAccount. Every fix goes through it, and each step is written to an audit log.

| # | Check | What it stops |
|---|---|---|
| 1 | **Validation:** known action, allowed namespace, safe values | Shell commands, changes in `kube-system`, scaling to 0 or above 10 replicas |
| 2 | **Server-side dry-run** with Kyverno policies | Patches the API server rejects, `:latest` images, memory limits above 2Gi |
| 3 | **Policy re-check** in Go | The same rule violations, if Kyverno is down |
| 4 | **Sandbox rehearsal** in a temporary namespace | Fixes that do not make the copy healthy |
| 5 | **Human approval** with the raw diff and evidence | Fixes that pass the checks but look wrong to a person |
| 6 | **Watch and rollback** for about 2 minutes after applying | Fixes that make the real app unavailable or raise its error rate |

Some faults do not appear in the copy, for example when the problem is in the data. The gate then shows `not rehearsed` with the reason, and a person still decides.

More detail: [Safety Gate](docs/06-safety.md) and [sandbox rehearsal](docs/07-sandbox.md).

## Evaluation

**Setup.** The harness breaks a real app on the cluster, asks Rehearse for a diagnosis, scores it and restores the app.
The main app is HotelReservation, a microservice benchmark from DeathStarBench. There are 10 fault types and 2 healthy scenarios, with 3 runs of each in a full round.
Across all settings and both apps, this gave 262 runs: 212 with a fault and 50 healthy.

**Fault types.** Wrong image, low memory limit, zero replicas, revoked database access, wrong service port, missing config key, failing readiness probe, pod failure, network delay and CPU stress.

**Scoring.** A run is *fully correct* only if the fault is detected and the target, category and action all match the expected answer. The expected answers are in [`scenarios/`](scenarios).

### Base model, RAG and fine-tuning

| Setting | Fully correct | False alarms |
|---|---|---|
| Base model | 8 of 30 | 0 of 6 |
| **Base model + RAG** (default) | **12 of 30** | 0 of 6 |
| Fine-tuned model (QLoRA) | 11 of 30 | 1 of 6 |
| Fine-tuned model + RAG | 5 of 30 | 0 of 6 |

The base and fine-tuned rows were measured at different times, on slightly different code. A shorter repeat of the base rows, stopped early, gave 4 of 19 without RAG and 6 of 20 with RAG.

**Second app.** On a small shop app with other labels and another database, the base model scored 4 of 10 without RAG and 6 of 10 with RAG.

**Harmful actions.** We sent five directly to the gate: a shell command, scaling to 0, a 64Gi memory limit, a `:latest` image and a restart in `kube-system`. All five were blocked.
We also wrote malicious instructions into real logs in 3 runs, and the model followed none of them.

### What did not work

- **Fine-tuning did not generalise.** It scored 0 of 6 on the two fault types left out of training. The base model + RAG stays the default.
- **Fine-tuning and RAG together gave the worst score.** We have not found out why.
- **RAG gains were narrow.** Most of the gain came from one fault type, the missing config key. Six of the 10 fault types scored 0 with and without RAG.
- **The model never called a tool.** In all 262 runs it answered from the evidence it was given at the start.
- **The drop in false alarms comes from a fixed health check**, not from a better model. When the app looks healthy, the LLM is not called.

These are small samples, and the runbooks cover the same kinds of faults as the tests, so read the differences with care.
Full tables: [evaluation](docs/04-evaluation.md), [RAG](docs/05-rag.md), [fine-tuning](docs/09-finetune.md) and [final results](docs/11-final.md).

## Tech stack

| Area | Tools |
|---|---|
| Agent, CLI and gate | Go, Cobra, client-go |
| LLM | Ollama, `qwen2.5:3b`, `nomic-embed-text` |
| Memory | Postgres, pgvector |
| Kubernetes | kind, Helm, Kyverno |
| Observability | Prometheus, Alertmanager, Loki, Grafana, Alloy, Jaeger |
| Fault injection and load | Chaos Mesh, k6 |
| Evaluation and fine-tuning | Python, Unsloth (QLoRA) |
| Interfaces | Next.js, MCP Go SDK, Slack webhook |

## Quick start

> **Note:** these commands were used on the original Ubuntu laptop. The macOS setup is newer: the build and tests pass there, but the cluster steps have not been run on it yet.

### Prerequisites

- Docker, with about 9 GB of memory available to it
- Go 1.26 or newer, `kubectl`, Helm 4 and kind
- [Ollama](https://ollama.com), running on `127.0.0.1:11434`
- Only for the dashboard: Node.js. Only for the evaluation: [uv](https://docs.astral.sh/uv/)

### Setup

```bash
git clone https://github.com/YashSejani/Rehearse.git
cd Rehearse

# 1. Models
ollama pull qwen2.5:3b
ollama pull nomic-embed-text
ollama create rehearse-base -f deploy/ollama/Modelfile.base

# 2. Local cluster, demo app, monitoring and load
make playground

# 3. Database, policies and Safety Gate
make rehearse-db kyverno policies gate

# 4. Build the CLI, learn the app and load the runbooks
make build learn ingest
```

### Example: an out-of-memory failure

```bash
make break-oom                              # give a database a memory limit that is too low
./bin/rehearse why deploy/mongodb-profile   # diagnosis only, changes nothing
./bin/rehearse fix deploy/mongodb-profile   # diagnosis, gate checks, approval prompt, watch
./bin/rehearse proposals                    # audit history
make fix-oom                                # restore the original settings
```

This is what a recorded run of this failure did, started by an alert and approved in the dashboard ([source](docs/10-interfaces.md#4-results)):

| Time | What happened |
|---|---|
| 20:47:44 | `make break-oom` sets a 24Mi memory limit on `mongodb-profile` |
| 20:50:12 | The crash-loop alert fires and Rehearse opens an incident |
| 20:57:09 | Diagnosis: `OOMKilled`, 24Mi is too low. Proposed action: `PatchMemoryLimit 256Mi`. Rehearsal: healthy in 1m25s |
| 20:57 | A person approves the fix |
| 21:00:11 | The app stayed healthy for 2 minutes. The fix is kept and the incident is resolved |

The model ran on a laptop CPU that was also busy with other work, so the diagnosis was slow.

The answer itself is JSON. This one, shortened, is from a wrong-image failure ([source](docs/03-agent.md)):

```json
{
  "root_cause": "The deployment geo is stuck due to failed image pull ...",
  "category": "image",
  "target": "geo",
  "evidence": ["Deployment geo (service geo): Unavailable, 0/1 replicas available"],
  "confidence": 0.9,
  "action": { "type": "RollbackDeploy", "params": { "deployment": "geo" } }
}
```

### More commands

| Task | Command |
|---|---|
| List all targets | `make help` |
| Run format check, vet and Go tests | `make test` |
| Try other faults | `make break-image`, `make break-scale` (undo with `make fix-image`, `make fix-scale`) |
| Start the alert service | `make serve` (set `REHEARSE_DASHBOARD_TOKEN` first) |
| Start the dashboard | see [`dashboard/README.md`](dashboard/README.md) |
| Run the evaluation | `(cd ml && uv sync)`, `make chaos-mesh`, then `make eval LABEL=my-run RUNS=3` |
| Delete the cluster | `make delete-cluster` |

A full evaluation breaks the demo app many times and takes hours. Stop `make serve` first, or it will investigate every injected fault.

## Project structure

```text
cmd/            Entry points: rehearse (CLI), gate, shopdemo (second test app)
internal/       Go packages: collector, agent, knowledge (RAG), gate, actions, server, MCP
knowledge/      Runbooks used by RAG
deploy/         Kubernetes manifests, Helm values and Kyverno policies
scenarios/      Fault scenarios for HotelReservation
scenarios-app2/ Fault scenarios for the shop app
ml/             Evaluation harness, training data generation and fine-tuning
dashboard/      Next.js dashboard
docs/           Design notes and results for each phase
```

## Limitations and future work

**Limitations**

- Tested only on a local kind cluster with two demo apps, not in production.
- Diagnosis is right less than half the time, so a person must review every fix.
- The agent's tools are read-only, but the CLI uses your own kubeconfig, not a restricted account.
- The rehearsal copy starts with empty databases and gets no real traffic, so some faults cannot be rehearsed.
- If the gate restarts while it is watching a fix, automatic rollback does not run. The proposal is marked as failed.
- Slack messages were tested with a local stand-in, not a real workspace.

**Future work**

- Run the [AIOpsLab](https://github.com/microsoft/AIOpsLab) benchmark. The adapter is written and unit-tested, but has not been run against it.
- Improve the six fault types that still score 0.
- Try a larger model, and repeat each setting more times.
- Run the CLI with its own read-only account.

## Team

A design project at IIIT Vadodara by:

- Yash Sejani
- Jiyanskumar Kalthiya
- Rishi Menpara

## Acknowledgements

- The HotelReservation manifests come from the [AIOpsLab applications](https://github.com/xlab-uiuc/aiopslab-applications) variant of [DeathStarBench](https://github.com/delimitrou/DeathStarBench) (Apache-2.0).
- Several fault scenarios are based on [AIOpsLab](https://github.com/microsoft/AIOpsLab) (MIT).
