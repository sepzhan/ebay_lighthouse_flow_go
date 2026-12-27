# lighthouse-flow-go

A Go rewrite of the Python `lighthouse_flow` workflow engine. This is a **local dev sandbox** — the `rpci/` package is the production deliverable and gets copied to `network-services` once validated.

> **Why this exists:** `network-services` uses Bazel and takes minutes to build. This repo builds in seconds with `make run`, letting us validate SQL queries, business logic, and the engine loop against a real DB before shipping.

---

## What This System Does

`lighthouse-flow-go` is a **DAG-based workflow orchestration engine** backed entirely by MySQL. It automates multi-step NSE operations — ZTO provisioning, maintenance windows, LB cert renewal — by chaining discrete action nodes and routing between them based on output conditions.

The high-level flow:

```
External trigger (RabbitMQ / HTTP)
        │
        ▼
   [Event created]
        │
        ▼
   [Workflow created] ──── status: READY
        │
        ▼
   Engine polls DB (every 2s)
        │
        ├─ Acquires MySQL advisory lock per workflow
        ├─ Resolves inputs via {{$Event.data[...]}} / {{$Node["x"].output.y}}
        ├─ Calls registered action (TRIGGER or COLLECT)
        ├─ Saves outputs → evaluates condition branches → appends next ChainNode
        └─ Advances status: RUNNING → GOOD_END / BAD_END / ERROR_PAUSED
```

---

## Architecture

```
lighthouse-flow-go/
├── main.go                         # HTTP server (port 8081), engine goroutine, signal handling
├── models.go                       # DB scan helper types (sql.NullString etc.)
├── swagger.go                      # Inline OpenAPI 3.0 spec
├── Makefile                        # make run / make build / make clean
│
├── rpci/                           # ★ ONLY THIS GOES TO NETWORK-SERVICES ★ (fully self-contained)
│   ├── server.go                   # Server struct — thin facade delegating to store/* packages
│   ├── intake.go                   # CreateOrAggregateEvent — ties event + workflow together
│   │
│   ├── store/                      # DB access sub-packages (one package per domain)
│   │   ├── event/
│   │   │   ├── event.go            # List(), Create()
│   │   │   └── template.go         # ListTemplates(), CreateTemplate()
│   │   ├── workflow/
│   │   │   ├── workflow.go         # List(), Create(), GetByStatus(), UpdateStatus(),
│   │   │   │                       #   UpdateChains(), GetDetail(), RetryFromNode(), SetResumeAt()
│   │   │   └── template.go         # ListTemplates(), CreateTemplate()
│   │   ├── node/
│   │   │   ├── node.go             # List(), Create()
│   │   │   └── operation.go        # ListOperations(), CreateOperation()
│   │   └── zto/
│   │       └── maintenance.go      # List(), Create(), Update(), SetWorkflowAndEvent(),
│   │                               #   GetDueRecords()
│   │
│   ├── config/
│   │   └── const.go                # Shared constants (MaxRetryCount, etc.)
│   │
│   ├── consumer/
│   │   └── consumer.go             # RabbitMQ consumer with auto-reconnect
│   │
│   ├── engine/
│   │   ├── engine.go               # Polling loop — ticker, runOnce, lock+dispatch
│   │   ├── worker.go               # Bounded goroutine pool (backpressure via channel drop)
│   │   ├── executor.go             # ExecuteWorkflowTick — the core state machine
│   │   ├── formula.go              # {{$Event.data[...]}} / {{$Node["x"].output.y}} resolver
│   │   ├── lock.go                 # MySQL GET_LOCK advisory lock (no Redis needed)
│   │   ├── actions/
│   │   │   ├── registry.go         # RegisterAction / GetAction / ActionType
│   │   │   └── builtin.go          # noop + wait_for_approve_or_reject stubs
│   │   ├── cron/
│   │   │   └── cron.go             # ZTO maintenance cron — leader lock + per-plan lock
│   │   ├── metrics/
│   │   │   └── metrics.go          # Prometheus: workflow_processed_total, node_exec_duration_seconds
│   │   └── notify/
│   │       └── slack.go            # Slack webhook alerts (ERROR_TERMINATED, ERROR_PAUSED)
│   │
│   └── drivers/                    # Action implementations (registered at startup via init())
│       ├── ansible_action.go
│       ├── cert_portal_action.go
│       ├── cert_renew_action.go
│       ├── external_validation.go
│       ├── local_task_action.go
│       ├── snow_action.go
│       └── zto_maintenance_action.go
│
├── protos/
│   ├── lighthouse_flow.proto       # gRPC service + message definitions (reference)
│   └── lighthouse_flow.go          # Hand-written Go types (JSON tags, matches proto)
│
└── handlers/
    └── http_handler.go             # HTTP layer — parses request, calls rpci, writes JSON
```

---

## Data Model

### Entities and DB Tables

| Entity            | DB Table                      | Read | Write |
|-------------------|-------------------------------|------|-------|
| Event             | `work_flow_event`             | ✅   | ✅    |
| EventTemplate     | `work_flow_eventtemplate`     | ✅   | ✅    |
| Workflow          | `work_flow_workflow`          | ✅   | engine only |
| WorkflowTemplate  | `work_flow_workflowtemplate`  | ✅   | ✅    |
| Node              | `work_flow_node`              | ✅   | ✅    |
| NodeOperation     | `work_flow_nodeoperation`     | ✅   | ✅    |

### Workflow State Machine

```
         READY
           │
           ▼ (engine picks up)
        RUNNING ◄─────────────────────────┐
           │                              │ (OUTER_ERROR, retry < 3)
           ├── node OUTER_ERROR ──────────┘
           │
           ├── node OUTER_ERROR (retry ≥ 3) ──► ERROR_PAUSED  (human retry)
           │
           ├── node INNER_ERROR ──────────────► ERROR_TERMINATED
           │
           ├── branch → GOOD_END ─────────────► GOOD_END
           ├── branch → BAD_END  ─────────────► BAD_END
           └── branch → CANCELED_END ──────────► CANCELED_END
```

### ChainNode (stored as JSON array in `workflow.chains`)

Each executed node appends an entry to the chain. The chain is the full execution history and the engine's only source of truth for "where am I":

```json
[
  {
    "node_index": 0,
    "node_name": "generate_inputs",
    "inputs": { "site_id": "NYC-001" },
    "outputs": { "n8n_payload": { ... } },
    "status": "DONE",
    "next": "trigger_n8n",
    "start_at": "2026-06-21T10:00:00Z",
    "end_at":   "2026-06-21T10:00:01Z",
    "current_retry_count": 0,
    "error_contexts": []
  },
  {
    "node_index": 1,
    "node_name": "trigger_n8n",
    "status": "RUNNING",
    ...
  }
]
```

### WorkflowTemplate (defines the DAG)

A template has two JSON blobs that define the graph:

**Nodes** — maps node name → action name + schema:
```json
{
  "generate_inputs": { "action": "zto_generate_inputs", "input_schema": {}, "output_schema": {} },
  "trigger_n8n":     { "action": "trigger_n8n_flow_general", ... },
  "wait_approval":   { "action": "wait_for_approve_or_reject", ... }
}
```

**Connections** — maps node name → input expressions + condition branches:
```json
{
  "trigger_n8n": {
    "input_expressions": {
      "payload": "{{$Node[\"generate_inputs\"].output.n8n_payload}}"
    },
    "condition_branches": [
      { "condition": "{{$Node[\"trigger_n8n\"].output.status}} == \"ok\"", "next": "wait_approval" },
      { "condition": "", "next": "BAD_END" }
    ]
  }
}
```

---

## Engine: How It Works

### 1. Poll Loop (`engine.go`)
Every 2 seconds, `runOnce` fetches all `READY` and `RUNNING` workflows from MySQL in **two parallel queries** (READY and RUNNING are independent) and submits each workflow ID to the worker pool. No locks are held in the engine goroutine — locking happens inside each worker.

### 2. Worker Pool (`worker.go`)
A bounded pool of 10 goroutines reading from a buffered channel (size 50). Each worker:
1. Attempts `GET_LOCK("wf_engine_{id}", 0)` — non-blocking. If another pod holds the lock, the worker returns immediately and the workflow is retried on the next tick.
2. Fetches `WorkflowDetail` from DB.
3. Calls `ExecuteWorkflowTick`.
4. Releases the lock via `defer`.

The lock is held **only during execution** — not during channel queuing. Peak held DB connections per pod = 10 (one per active worker), not 60 (workers + buffer). If the channel is full, the job is dropped with no lock to release — the engine retries on the next tick. Panics inside actions are recovered so they never kill a worker.

### 3. Executor (`executor.go`)
`ExecuteWorkflowTick` is the core state machine — one call per workflow per tick:

```
READY  → init first ChainNode → RUNNING
RUNNING:
  last ChainNode DONE           → advance to next node
  last ChainNode OUTER_ERROR    → retry same node (up to MaxRetryCount=3)
  last ChainNode RUNNING        → call action again (COLLECT pattern)
  last ChainNode INNER_ERROR    → no-op (already terminated)
```

### 4. Formula Resolver (`formula.go`)
Input expressions are resolved at runtime before calling an action:

| Expression | Resolves to |
|------------|-------------|
| `{{$Event.data["site_id"]}}` | `event.validated_data` JSON → key lookup |
| `{{$Node["step1"].output.task_id}}` | Last chain node named "step1" → `outputs["task_id"]` |
| `{{$Node["step1"][0].output.task_id}}` | Chain node named "step1" at index 0 |

### 5. Action Types

| Type | Behavior |
|------|----------|
| `TRIGGER` | Called once; any error auto-retries up to 3x |
| `COLLECT` | Called every tick; return `nil, nil` to signal "still waiting"; error goes straight to `ERROR_PAUSED` |

---

## Multi-Pod / Horizontal Scaling

Running N replicas against the same MySQL is safe. All six multi-pod hazards are addressed:

| Hazard | Fix | Where |
|---|---|---|
| Cron fires N times per tick — N-1 duplicate events | `GET_LOCK('zto_cron_leader', 0)` wraps the entire tick body | `rpci/engine/cron/cron.go` |
| Same plan triggered by two cron pods at startup | `GET_LOCK('zto_plan_{id}', 0)` per plan inside the loop | `rpci/engine/cron/cron.go` |
| `findEventWithActiveWorkflows` phantom read (REPEATABLE READ) | Split into two queries; first uses `LIMIT 1 FOR UPDATE` — acquires index gap lock when no row found | `rpci/intake.go` |
| DB connections exhausted under load | `MaxOpenConns=50`, `MaxIdleConns=10`, lifetime limits | `main.go` |
| Lock held during channel queuing (up to 60 connections per pod) | Lock moved into worker goroutine — held only during execution (10 connections max) | `rpci/engine/engine.go`, `rpci/engine/worker.go` |
| Sequential DB queries in engine tick | READY + RUNNING fetched in parallel goroutines | `rpci/engine/engine.go` |

### Deployment sizing rule

```
MySQL max_connections >= N_pods × 50 + 20
```

The `+20` is admin/monitoring headroom. With 3 pods: `3 × 50 + 20 = 170`.

### Advisory lock behaviour on crash

MySQL advisory locks (`GET_LOCK`) are **session-scoped** — if a pod crashes mid-execution, MySQL automatically releases all its locks when the connection drops. Other pods resume leadership/processing on the next tick with no manual intervention.

### Migration required before multi-pod deploy

```sql
-- scripts/migration_20260706_multipod.sql
ALTER TABLE work_flow_event ADD KEY idx_event_name_info (name, identified_info);
```

This index enables precise gap locking in `findEventWithActiveWorkflows`. Without it, `SELECT ... FOR UPDATE` falls back to a full-table lock, serialising all event creation.

---

## API Endpoints

| Method | Path | Description |
|--------|------|-------------|
| GET | `/v1/workflow/event` | List events (`?id=`, `?event_type=`) |
| GET | `/v1/workflow/event/{id}` | Get event by ID |
| POST | `/v1/workflow/event` | Create event |
| GET | `/v1/workflow/event-template` | List event templates (`?id=`, `?status=`) |
| GET | `/v1/workflow/event-template/{id}` | Get event template by ID |
| POST | `/v1/workflow/event-template` | Create event template |
| GET | `/v1/workflow/workflow` | List workflows (`?id=`, `?status=`) |
| GET | `/v1/workflow/workflow/{id}` | Get workflow by ID |
| GET | `/v1/workflow/workflow-template` | List workflow templates (`?id=`, `?status=`) |
| GET | `/v1/workflow/workflow-template/{id}` | Get workflow template by ID |
| POST | `/v1/workflow/workflow-template` | Create workflow template |
| GET | `/v1/workflow/node` | List nodes (`?id=`, `?action=`) |
| GET | `/v1/workflow/node/{id}` | Get node by ID |
| POST | `/v1/workflow/node` | Create node |
| GET | `/v1/workflow/node-operation` | List node operations (`?id=`, `?workflow_id=`, `?status=`) |
| GET | `/v1/workflow/node-operation/{id}` | Get node operation by ID |
| POST | `/v1/workflow/node-operation` | Create node operation (approve / reject / skip) |
| GET | `/metrics` | Prometheus metrics |
| GET | `/swagger` | Swagger UI |
| GET | `/health` | Health check |

---

## How to Run

```bash
# 1. Copy and fill in credentials
cp .env.example .env

# 2. Run (Makefile loads .env automatically)
make run
```

| URL | Purpose |
|-----|---------|
| `http://localhost:8081/swagger` | Interactive API docs |
| `http://localhost:8081/metrics` | Prometheus metrics |
| `http://localhost:8081/health`  | Health check |

### Environment Variables

| Variable | Default | Description |
|----------|---------|-------------|
| `MYSQL_HOST` | `localhost` | MySQL host |
| `MYSQL_PORT` | `3306` | MySQL port |
| `MYSQL_USER` | `root` | MySQL user |
| `MYSQL_PASSWORD` | _(empty)_ | MySQL password |
| `MYSQL_DB` | `lighthouse_flow` | Database name |
| `SLACK_WEBHOOK_URL` | _(empty)_ | Slack webhook for engine alerts |

---

## Deployment (Tess Kubernetes)

### Prerequisites

```bash
# Login to Tess cluster 148
tess login -c 148
```

### First-time setup — create secrets

Secrets are never committed to git. Create them once per namespace.

```bash
# Pre-prod
cp .deploy/secrets-preprod.yaml.example .deploy/secrets-preprod.yaml
# fill in all <fill-in> values in secrets-preprod.yaml
tess kubectl -n nla-pre-prod apply -f .deploy/secrets-preprod.yaml
```

### Deploy to pre-prod

```bash
make push            # docker build + push hub.tess.io/nse/lighthouse-flow:<version>
make deploy-preprod  # tess kubectl -n nla-pre-prod apply -f .deploy/deploy-preprod.yaml

# Verify pods are running
tess kubectl -n nla-pre-prod get pods | grep lighthouse-flow
```

### Deploy to prod

```bash
make bump            # bumps patch version in both deploy files: 0.1.0 → 0.1.1
make push            # push new image
make deploy-prod     # tess kubectl -n nla-prod apply -f .deploy/deploy-prod.yaml

tess kubectl -n nla-prod get pods | grep lighthouse-flow
```

### Architecture in Kubernetes

```
Service: lighthouse-flow (ClusterIP, port 80)
          │
          ├── Pod A  →  HTTP + Engine + Cron (leader via MySQL GET_LOCK)
          └── Pod B  →  HTTP + Engine + Cron (standby — lock not acquired)
```

Two replicas run at all times. Leader election for the ZTO cron uses MySQL advisory locks — only one pod runs cron per tick. Both pods serve HTTP and run the workflow engine.

### See logs

```bash
# Pre-prod — all pods together
tess kubectl -n nla-pre-prod logs -l app=lighthouse-flow --tail=100 -f

# Pre-prod — one specific pod
tess kubectl -n nla-pre-prod get pods                             # copy pod name
tess kubectl -n nla-pre-prod logs <pod-name> --tail=100 -f

# Pod crashed — see why
tess kubectl -n nla-pre-prod logs <pod-name> --previous

# Prod (same commands, different namespace)
tess kubectl -n nla-prod logs -l app=lighthouse-flow --tail=100 -f
```

### Other useful commands

```bash
# Exec into a pod
tess kubectl exec -it <pod-name> -c lighthouse-flow -n nla-pre-prod -- /bin/sh

# Describe pod — see events, resource issues, probe failures
tess kubectl -n nla-pre-prod describe pod <pod-name>

# Check Prometheus metrics live
make portforward                    # forwards localhost:8081 → deployment
curl http://localhost:8081/metrics  # in another terminal

# Restart pods — e.g. to pick up new secrets
tess kubectl -n nla-pre-prod rollout restart deployment/lighthouse-flow

# Bump version (patch / minor / major)
make bump        # 0.1.0 → 0.1.1
make bump-minor  # 0.1.0 → 0.2.0
make bump-major  # 0.1.0 → 1.0.0
```

### Deploy files

| File | Purpose |
|---|---|
| `.deploy/deploy-preprod.yaml` | ConfigMap + Deployment + Service + NetworkPolicy for `nla-pre-prod` |
| `.deploy/deploy-prod.yaml` | Same for `nla-prod` (prod Meraki/n8n URLs, higher resource limits) |
| `.deploy/secrets-preprod.yaml.example` | Template — copy, fill in, apply. Never commit the real file. |

---

## End-to-End Test: noop Workflow

Use this to verify the engine loop works before writing real actions:

**1. Create a WorkflowTemplate:**
```json
POST /v1/workflow/workflow-template
{
  "name": "test_noop",
  "first_node_name": "step1",
  "nodes": "{\"step1\": {\"action\": \"noop\"}}",
  "connections": "{\"step1\": {\"input_expressions\": {}, \"condition_branches\": [{\"condition\": \"\", \"next\": \"GOOD_END\"}]}}"
}
```

**2. Create an Event** (triggers a Workflow in READY status):
```json
POST /v1/workflow/event
{
  "name": "test-event",
  "event_type": "test_noop",
  "validated_data": "{}"
}
```

**3. Wait 2 seconds**, then check:
```
GET /v1/workflow/workflow?status=GOOD_END
```
The workflow should have advanced: `READY → RUNNING → GOOD_END`.

---

## What Goes to `network-services`

**Only `rpci/`** gets copied. The `rpci/` directory is fully self-contained — it includes its own `engine/`, `consumer/`, `config/`, `drivers/`, and `store/` sub-packages. Nothing outside `rpci/` is required.

```
lighthouse-flow-go/rpci/  ──(copy)──▶  network-services/services/lighthouse-flow/rpci/
```

`main.go`, `handlers/`, and the Makefile stay here — they are local dev scaffolding only.

---

## Flow Diagrams

Detailed mermaid diagrams with exact DB conditions, action mappings, and known issues:

| File | Flow | DB Template ID |
|---|---|---|
| [`diagrams/lb_cert_renewal.md`](diagrams/lb_cert_renewal.md) | F5 LB cert renewal | 1 |
| [`diagrams/zto_maintenance_meraki.md`](diagrams/zto_maintenance_meraki.md) | ZTO Meraki maintenance | 14 |
| [`diagrams/zto_maintenance_mist.md`](diagrams/zto_maintenance_mist.md) | ZTO Mist maintenance | 15 |

---

## Status

### Done
- [x] All CRUD endpoints (Event, EventTemplate, Workflow, WorkflowTemplate, Node, NodeOperation, ZtoMaintenanceRecord)
- [x] Engine polling loop with bounded worker pool (10 workers, 50-job buffer)
- [x] MySQL advisory lock for distributed locking (no Redis needed)
- [x] Full executor state machine (READY→RUNNING→terminal, OUTER_ERROR retry, INNER_ERROR termination)
- [x] Formula resolver (`{{$Event.data[...]}}`, `{{$Node["x"].output.y}}`)
- [x] Action registry (TRIGGER / COLLECT)
- [x] `noop` and `wait_for_approve_or_reject` builtin actions
- [x] Prometheus metrics wired (counter, histogram, gauge)
- [x] Slack alert notifications (ERROR_TERMINATED, ERROR_PAUSED)
- [x] Swagger UI with full OpenAPI 3.0 spec
- [x] Graceful shutdown (SIGTERM/SIGINT)
- [x] ZTO maintenance flows — all actions done (Meraki + Mist)
- [x] lb-cert-renewal flow — all actions done (Ansible + cert portal + SNow + MMI + Slack)
- [x] `suspend_for_minutes` via `resume_at` column (replaces Celery countdown)
- [x] RabbitMQ consumer with auto-reconnect
- [x] Multi-pod horizontal scaling — all 6 hazards fixed (cron leader lock, per-plan lock, FOR UPDATE gap lock, connection pool sizing, lock-in-worker, parallel engine queries)

### Open Bugs (fix before shipping)
- [ ] `get_new_cert_from_record_table` condition uses `in [None, '']` — Go always triggers the suspend branch. See `diagrams/lb_cert_renewal.md` Bug 2.
- [ ] Mist site-not-found bad_end condition uses dict subscript `result["detail"][0]` — never fires in Go. See `diagrams/zto_maintenance_mist.md`.

### Recently Fixed
- [x] **CRITICAL** `check_if_external` node — added `check_if_external` action (`rpci/drivers/cert_renew_action.go`) + updated DB template conditions to `== True`/`!= True`. All eBay-internal certs now route correctly.
- [x] Race condition in `rpci/intake.go` dedup check — restructured `findEventWithActiveWorkflows` to use `SELECT ... FOR UPDATE` (gap lock on `idx_event_name_info`).
- [x] Cron duplication under multi-pod — cron leader lock + per-plan lock added to `rpci/engine/cron/cron.go`.
- [x] DB connection exhaustion under multi-pod — `MaxOpenConns` raised to 50, lock moved into worker goroutine.
- [x] Refactored `rpci/` to be fully self-contained — moved `engine/`, `consumer/`, `config/` inside `rpci/`; grouped domain DB files into `rpci/store/{event,workflow,node,zto}/` sub-packages with `rpci.Server` as a thin delegating facade.

### Up Next
- [ ] Fix formula resolver bugs (or restructure DB templates — preferred)
- [ ] End-to-end test: publish `cert_renew` event, trace through to `good_end`
- [ ] ZTO Provisioning flow (needs Jira + ATOM email drivers)
