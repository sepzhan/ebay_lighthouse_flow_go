# Lighthouse Flow — Knowledge Transfer (KT)

**Team:** NSE (Network Services Engineering)
**Date:** August 2026
**Author:** Karti Sharma

---

## 1. Background

Lighthouse is the internal automation platform for network operations. It manages:
- LB certificate renewal
- ZTO Maintenance (scheduled maintenance windows for network devices)
- ZTO Provisioning (provisioning new sites)

The original system was built in Python using **Django + Celery + RabbitMQ** (`lighthouse_flow` repo). We have now migrated all three flows to Go inside the `network-services` monorepo.

---

## 2. What We Migrated

| Feature | Python (Old) | Go (New) |
|---|---|---|
| LB Cert Renewal | `lighthouse_flow/cert_renew/` | `services/lighthouse/rpci/cert_renewal.go` |
| ZTO Maintenance | `lighthouse_flow/zto_maintenance/` | `services/lighthouse/rpci/zto_maintenance_*.go` |
| ZTO Provisioning | `lighthouse_flow/zto/` | `services/lighthouse/rpci/` |

All three now live under: `network-services/services/lighthouse/`

---

## 3. What is NSE-Proxy (`proxyd`)?

`proxyd` is an HTTP reverse proxy service we created (`network-services/services/proxyd/`). It is the single entry point for all incoming HTTP traffic to NSE services.

### Why we built it

- Go services run inside Kubernetes on the corp network
- They cannot directly reach internal eBay services (authd, nosd, etc.) or external services (Slack, ServiceNow) without a proxy layer
- `proxyd` solves this by routing all requests to the right internal service

### How it works

- Runs as an HTTP server on port `8080`
- Acts as a reverse proxy — receives a request, forwards it to the correct upstream service, returns the response
- For **external vendors** (Slack, ServiceNow), it uses the eBay corp HTTP proxy: `http://httpproxy-tcop.vip.ebay.com`

### Internal services it routes to

| Key | Upstream |
|---|---|
| authd | `http://authd` |
| nosd | `http://nosd` |
| nessie | `http://nessie` |
| cls, cds, cdn | `http://cls`, `http://cds`, `http://cdn` |
| deviceops | `http://deviceops` |
| configbackup | `http://configbackup` |
| rma, ndis, sitespower | their respective k8s services |

### NSE-Proxy APIs

```
GET  /healthz                                    — health check
GET  /metrics                                    — Prometheus metrics

# Auth
GET  /v1/auth/...                                — SSO / token verification (via authd)

# NOS
GET/POST  /v1/nos/...                            — NOS operations (production, decommission, maintenance, config-backup)

# DeviceOps
POST  /v1/deviceops/costin                       — cost-in operation
POST  /v1/deviceops/costout                      — cost-out operation

# External (via corp proxy → internet)
POST  /external/slack/services/:x/:y/:z          — forwards Slack webhook calls
GET   /external/snow/api/now/table/incident      — forwards ServiceNow API calls

# Other internal services
/v1/cdn/...    /v1/cds/...    /v1/cls/...
/v1/ilt/...    /v1/ndis/...   /v1/nessie/...
/v1/odds/...   /v1/rma/...    /v1/sitespower/...
/v1/configbackup/...
```

### Auth flow in proxyd

1. Check for `X-API-KEY` header (ServiceNow integration)
2. Check for `Authorization: Bearer <token>` header → verify via `authd`
3. If neither, redirect to eBay SSO (`/as/authorization.oauth2`) to get auth code → exchange for token → verify

---

## 4. External Vendor Connectivity (Meraki & Mist)

Meraki and Mist are external vendor APIs. From within the corp network, you cannot reach them directly.

**Solution:** Both `Meraki` and `Mist` HTTP clients in Go are configured to route through the corp HTTP proxy:

```
http://httpproxy-tcop.vip.ebay.com
```

This is defined as a constant in `pkg/util/util.go`:
```go
const ProxyURL = "http://httpproxy-tcop.vip.ebay.com"
```

Both clients set `Proxy: http.ProxyURL(proxyURL)` in their `http.Transport`.

---

## 5. Go Code Structure

```
network-services/
└── services/
    ├── lighthouse/              ← main gRPC service
    │   ├── main.go              ← starts gRPC server, connects MySQL, loads Meraki/Mist clients
    │   └── rpci/
    │       ├── cert_renewal.go                    ← cert renewal gRPC handlers
    │       ├── cert_renewal_records_db.go          ← DB queries for cert records
    │       ├── cert_renewal_job_status_db.go       ← workflow/chain status from DB
    │       ├── zto_maintenance_api.go              ← HTTP CRUD (schedule/create/get/patch/cancel)
    │       ├── zto_maintenance_store.go            ← Store interface + MySQL implementation
    │       ├── zto_maintenance_scheduler.go        ← Poller: scans MySQL for due records
    │       ├── zto_maintenance_orchestrator.go     ← State machine: runs Meraki + Mist flows
    │       ├── zto_maintenance_clients.go          ← N8N, Slack, Meraki, Mist HTTP clients
    │       ├── zto_maintenance_serializer.go       ← Record/view types, lifecycle logic
    │       ├── zto_maintenance_lifecycle.go        ← ClassifyRecord (Scheduling/InFlight/etc.)
    │       ├── zto_maintenance_db.go               ← DB helpers
    │       ├── zto_maintenance_config.go           ← Device type constants
    │       ├── zto_maintenance_form_options.go     ← Form dropdown options (networks, devices)
    │       ├── zto_maintenance_get_records.go      ← List/filter records
    │       ├── zto_maintenance_schedule_rpc.go     ← Schedule RPC methods
    │       ├── zto_maintenance_time.go             ← Time helpers (PacificTime, etc.)
    │       ├── zto_maintenance_actions.go          ← N8N task names, input builders
    │       └── zto_form_cache.go                   ← TTL cache for form options
    │
    └── proxyd/                  ← NSE HTTP proxy service
        ├── main.go
        └── handlers/
            ├── handlers.go      ← App struct, router setup, auth, ProxyHandler
            ├── auth.go
            ├── nos.go
            ├── deviceops.go
            ├── external.go      ← Slack + ServiceNow via corp proxy
            ├── nessie.go
            ├── cdn.go / cds.go / cls.go
            ├── ndis.go / rma.go / odds.go
            ├── iltd.go / sitespower.go
            ├── config-backup.go
            └── metrics.go
```

**Key architectural difference from Python:**
- Python used **RabbitMQ** as the workflow event queue + **Celery** for task execution
- Go replaced both with a **MySQL-based poller** — no message bus at all

---

## 6. What We Have Achieved

- Full migration of 3 automation flows to Go (cert renewal, ZTO maintenance, ZTO provisioning)
- Removed dependency on RabbitMQ and Celery entirely
- Created `proxyd` as a unified proxy layer for all NSE services
- Meraki and Mist live API integration (network names, device names auto-populate in the UI)
- Atomic double-dispatch prevention via MySQL `ClaimVendor` (no duplicate maintenance runs)
- k8s readiness probe — service only marks itself ready after MySQL connection is confirmed

---

## 7. Errors We Faced and Solutions

### 7.1 MySQL — Connection Stability

**Problem:** On startup, the Go service would crash immediately if MySQL was not yet available (pod startup race condition).

**Solution:** Added a retry loop in `main.go`. The service retries the MySQL connection every 5 seconds indefinitely. It only starts accepting gRPC traffic after MySQL is ready. The k8s `/readyz` probe returns `503 Service Unavailable` until the connection succeeds, so k8s holds traffic back automatically.

```go
for !mysqlReady {
    db, err = connectMySQL(ctx)
    if err != nil {
        log.Err(ctx, err, fmt.Sprintf("failed [attempt #%d]", attempt))
        time.Sleep(5 * time.Second)
        attempt++
        continue
    }
    mysqlReady = true
}
```

---

### 7.2 Redis — N8N Result Polling

**Problem:** N8N runs async tasks. There was no clean way in Go to know when an N8N task was done.

**How it works:** N8N writes task results to Redis (keyed by `task_id`). The Go service polls Redis until it sees a result or the context times out. If `status != "SUCCESS"`, it reads `traceback` and returns an error.

**Solution:** `N8N.PollUntilSuccess()` in `zto_maintenance_clients.go` — polls Redis in a loop with configurable `pollInterval`.

---

### 7.3 Double-Dispatch — Replacing RabbitMQ

**Problem:** In Python, RabbitMQ ensured each maintenance record was only processed once. In Go with just a MySQL poller, two goroutines could potentially pick up the same record and run the same maintenance twice.

**Solution:** `ClaimVendor()` — an atomic MySQL `UPDATE` that sets `{vendor}_event_id = -1` only `WHERE {vendor}_event_id IS NULL`. MySQL's row-level lock guarantees only one process wins. If `RowsAffected == 0`, the record was already claimed and the process skips it.

```sql
UPDATE zto_maintenance_record
SET meraki_event_id = -1
WHERE id = ? AND meraki_event_id IS NULL AND is_canceled = 0
```

---

### 7.4 Corp Network — Cannot Reach External Services

**Problem:** Services running inside eBay's k8s cluster could not reach:
- Meraki API (`api.meraki.com`)
- Mist API (`api.ac2.mist.com`)
- Slack webhooks (`hooks.slack.com`)
- ServiceNow (`ebayinc.service-now.com`)

**Solution:** We created `proxyd` (nse-proxy). For Slack and ServiceNow, all calls go through `proxyd`'s `/external/...` routes which use the corp HTTP proxy `httpproxy-tcop.vip.ebay.com`. For Meraki and Mist, the Go clients are directly configured with the same corp proxy in their `http.Transport`.

---

### 7.5 Lu's Problem — Solved via Splunk + DB Query

**Problem:** A maintenance record owned by Lu was stuck — it showed the wrong status in the UI even though the maintenance window had passed. The workflow appeared to be in a running state but nothing was actually executing.

**Investigation:**
1. Pulled Splunk logs using the record ID and time range → confirmed the orchestrator goroutine had exited with an error mid-run
2. The `{vendor}_event_id` column was set to `-1` (the sentinel value from `ClaimVendor`) but `LinkVendorRun` had never been called — meaning the real workflow/event IDs were never written back
3. The workflow row in `work_flow_workflow` had status `RUNNING` but the orchestrator was dead

**Fix:**
- Ran a targeted DB query to find all records stuck at `event_id = -1`:
  ```sql
  SELECT id, mist_event_id, meraki_event_id
  FROM zto_maintenance_ztomaintenancerecord
  WHERE mist_event_id = -1 OR meraki_event_id = -1;
  ```
- Manually reset the stuck `event_id` back to `NULL` so the poller could reclaim and re-run
- Root cause: a crash between `ClaimVendor` and `LinkVendorRun` leaves the row permanently stuck at `-1`. Added this as a known edge case to monitor.

---

## 8. Diagrams

*(To be attached separately)*

- [ ] System architecture diagram (lighthouse-flow-go → MySQL, N8N, Meraki, Mist, Redis)
- [ ] NSE-Proxy routing diagram
- [ ] ZTO Maintenance flow (Meraki + Mist parallel runs)
- [ ] Cert Renewal node chain

---

## 9. Key Contacts

- Codebase: `network-services/services/lighthouse/` and `network-services/services/proxyd/`
- MySQL DB: `lvs-gnsdb-101.corp.ebay.com` / DB: `lighthouse_flow`
- Redis (N8N results): `lvs-ntcrd-001.corp.ebay.com` db=3
- Corp proxy: `http://httpproxy-tcop.vip.ebay.com`
