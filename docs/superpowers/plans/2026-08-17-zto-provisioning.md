# ZTO Provisioning Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Port the Python `lighthouse_flow/zto/` provisioning module to Go — two sub-flows (`zto_provisioning` for Create Network, `zto_add_access_switch` for Add Access Switch) with REST API, local DB actions, email (SMTP/ATOM), Jira (OAuth1), and ServiceNow integrations.

**Architecture:** Python used Celery for async Jira/email tasks (fire task → return task_id → COLLECT polls result store). Go eliminates Celery entirely: Jira and email calls run synchronously inside the TRIGGER action and return immediately; the SNow actions reuse the existing synthetic `snr:` task_id encoding pattern already in `snow_action.go`. The `wait_for_approve_or_reject` builtin action already exists in `engine/actions/builtin.go`.

**Tech Stack:** Go 1.21+, `database/sql` (MySQL), `net/smtp` (ATOM email), standard library `crypto/rsa`+`crypto/sha1` for Jira OAuth1 RSA-SHA1, existing `snow_action.go` SNow client.

**Spec:** Python source at `lighthouse_flow/zto/` (local_actions.py, models.py, views.py, serializers.py, utils.py) + `work_flow/scheduler/drivers/jira_driver.py` + `work_flow/scheduler/drivers/local_task_driver.py` + `gns_api/jira_api.py` + `gns_api/atom.py`

## Global Constraints

- Follow the exact action registration pattern used in all existing driver files — dependencies injected via closure, no global state except HTTP clients and token caches.
- All TRIGGER actions return `(map[string]any, error)`. COLLECT returns `nil, nil` to signal "still waiting", or a non-nil map to signal "done".
- SNow actions reuse `getSnowToken()`, `snowExtHTTPClient`, `snowHTTPClient` — do not duplicate these.
- Synthetic `snr:<base64url(json)>` task_id encoding is defined in `snow_action.go`; reuse `encodeSNRTaskID` / `decodeSNRTaskID` helpers — they must be exported if used from other files, or the Jira/email patterns must encode their own way (see Task 4).
- Run `go build ./...` after every task to catch compile errors early.
- Python `COLLECT` actions that loop until done (like `zto_provisioning_sync_snow_req_number`) become Go COLLECTs that return `nil, nil` on each engine tick when not ready — the engine calls them again on the next tick. No busy-loop inside the action.
- Email: ATOM host = `atom.corp.ebay.com:25`, sender = env var `ATOM_EMAIL_SENDER` (default `Lighthouse_NO_REPLY@ebay.com`).
- Jira: host = `https://jirap.corp.ebay.com`, OAuth1 RSA-SHA1 signing via env vars `JIRA_OAUTH_TOKEN`, `JIRA_OAUTH_TOKEN_SECRET`, `JIRA_CONSUMER_KEY`, `JIRA_OAUTH_PRIVATE_KEY` (PEM-encoded RSA private key).
- ZTO Provisioning env vars for email lists: `ZTO_PROVISIONING_APPROVE_EMAIL_TO` (comma-separated), `ZTO_ADD_ACCESS_SWITCH_APPROVE_EMAIL_TO` (comma-separated).
- SNow standard-request env vars read from `ZTO_PROVISIONING_SNOW_*` prefixed vars (see Task 5).
- Lighthouse base URL for page links: `LIGHTHOUSE_BASE_URL` env var (default `https://lighthouse.corp.ebay.com`).

---

## File Map

| File | Action |
|------|--------|
| `protos/lighthouse_flow.go` | **Modify** — add `ZtoProvisioningRecord`, `Wan1CorrectRecord`, `CreateZtoProvisioningRecordRequest`, `CreateZtoAddAccessSwitchRequest`, `ListZtoProvisioningRecordsResponse` structs |
| `rpci/store/zto/provisioning.go` | **Create** — `List`, `Create`, `GetWan1CorrectRecord` DB functions |
| `rpci/server.go` | **Modify** — add `ListZtoProvisioningRecords`, `CreateZtoProvisioningRecord`, `CreateZtoAddAccessSwitchRecord`, `UpdateZtoProvisioningRecord` methods |
| `handlers/http_handler.go` | **Modify** — add `ZtoProvisioningRecordHandler` and `ZtoAddAccessSwitchHandler` |
| `main.go` | **Modify** — register new actions + HTTP routes |
| `rpci/drivers/email_action.go` | **Create** — `send_email` TRIGGER via SMTP/ATOM |
| `rpci/drivers/jira_action.go` | **Create** — `create_jira_ticket_for_zto_provisioning`, `add_watcher_to_jira_ticket_for_zto_provisioning` |
| `rpci/drivers/snow_action.go` | **Modify** — add `create_cr_ticket_in_snow`, `create_standard_request_in_snow` |
| `rpci/drivers/zto_provisioning_action.go` | **Create** — 12 local DB actions for ZTO provisioning |

---

## Task 1: Proto Types + DB Store

**Files:**
- Modify: `protos/lighthouse_flow.go`
- Create: `rpci/store/zto/provisioning.go`

**Interfaces:**
- Produces: `lf.ZtoProvisioningRecord`, `lf.Wan1CorrectRecord`, `lf.CreateZtoProvisioningRecordRequest`, `lf.CreateZtoAddAccessSwitchRequest`, `lf.ListZtoProvisioningRecordsResponse`
- Produces: `store_zto.ListProvisioning(ctx, db, id) (*lf.ListZtoProvisioningRecordsResponse, error)`
- Produces: `store_zto.CreateProvisioning(ctx, db, req *lf.CreateZtoProvisioningRecordRequest) (*lf.ZtoProvisioningRecord, error)`
- Produces: `store_zto.CreateAddAccessSwitch(ctx, db, req *lf.CreateZtoAddAccessSwitchRequest) (*lf.ZtoProvisioningRecord, error)`
- Produces: `store_zto.GetWan1CorrectRecord(ctx, db, workflowID int64) (*lf.Wan1CorrectRecord, error)`

- [ ] **Step 1: Add structs to `protos/lighthouse_flow.go`**

  At the bottom of the file, after the existing `ZtoMaintenanceRecord` block, add:

  ```go
  // ZtoProvisioningRecord mirrors zto_ztoProvisioningRecord.
  // operation_type: "Create Network" or "Add Access Switch" (matches Python choices).
  type ZtoProvisioningRecord struct {
      ID                 int64   `json:"id"`
      NetworkName        string  `json:"network_name"`
      IsNetworkNameValid bool    `json:"is_network_name_valid"`
      OperationType      string  `json:"operation_type"`
      Requester          *string `json:"requester"`
      CrNumber           *string `json:"cr_number"`
      TransactionID      *string `json:"transaction_id"`
      WorkflowID         *int64  `json:"workflow_id"`
      EventID            *int64  `json:"event_id"`
      CreatedAt          string  `json:"created_at"`
      LastUpdated        string  `json:"last_updated"`
      // Computed fields (serializer methods in Python)
      FlowStatus        *string `json:"flow_status"`
      NodeStatus        *string `json:"node_status"`
      ApproveStatus     *string `json:"approve_status"`
      CurrentNodeIndex  *int    `json:"current_node_index"`
  }

  type CreateZtoProvisioningRecordRequest struct {
      NetworkName       string `json:"network_name"`
      NetworkTier       string `json:"network_tier"`
      Region            string `json:"region"`
      NetworkID         string `json:"network_id"`
      Zr01Wan1Config    map[string]any `json:"zr01_wan1_config"`
      Zr02Wan1Config    map[string]any `json:"zr02_wan1_config"`
      ClaimOidOrSnList  []string       `json:"claim_oid_or_sn_list"`
      ClaimDeviceList   []map[string]any `json:"claim_device_list"`
      Requester         string `json:"requester"`
  }

  type CreateZtoAddAccessSwitchRequest struct {
      NetworkName      string           `json:"network_name"`
      ClaimOidOrSnList []string         `json:"claim_oid_or_sn_list"`
      ClaimDeviceList  []map[string]any `json:"claim_device_list"`
      Requester        string           `json:"requester"`
  }

  type ListZtoProvisioningRecordsResponse struct {
      Count   int                    `json:"count"`
      Records []*ZtoProvisioningRecord `json:"records"`
  }

  // Wan1CorrectRecord mirrors zto_wan1correctrecord.
  type Wan1CorrectRecord struct {
      ID             int64          `json:"id"`
      Zr01Wan1Config map[string]any `json:"zr01_wan1_config"`
      Zr02Wan1Config map[string]any `json:"zr02_wan1_config"`
      NodeIndex      int            `json:"node_index"`
      Operator       string         `json:"operator"`
      Status         string         `json:"status"`
      WorkflowID     int64          `json:"workflow_id"`
  }
  ```

- [ ] **Step 2: Create `rpci/store/zto/provisioning.go`**

  ```go
  package zto

  import (
      "context"
      "database/sql"
      "encoding/json"
      "fmt"
      "time"

      lf "lighthouse-flow-go/protos"
  )

  const (
      OperationCreateNetwork   = "Create Network"
      OperationAddAccessSwitch = "Add Access Switch"
  )

  // List returns all ZtoProvisioningRecords, or a single one if id > 0.
  func ListProvisioning(ctx context.Context, db *sql.DB, id int64) (*lf.ListZtoProvisioningRecordsResponse, error) {
      q := `SELECT id, network_name, is_network_name_valid, operation_type,
                   requester, cr_number, transaction_id, workflow_id, event_id,
                   created_at, last_updated
            FROM zto_ztoprovisioningrecord`
      args := []any{}
      if id > 0 {
          q += " WHERE id = ?"
          args = append(args, id)
      }
      q += " ORDER BY id DESC"

      rows, err := db.QueryContext(ctx, q, args...)
      if err != nil {
          return nil, fmt.Errorf("ListProvisioning: %w", err)
      }
      defer rows.Close()

      var records []*lf.ZtoProvisioningRecord
      for rows.Next() {
          r, err := scanProvisioningRecord(rows)
          if err != nil {
              return nil, err
          }
          records = append(records, r)
      }
      return &lf.ListZtoProvisioningRecordsResponse{Count: len(records), Records: records}, nil
  }

  func scanProvisioningRecord(rows *sql.Rows) (*lf.ZtoProvisioningRecord, error) {
      var r lf.ZtoProvisioningRecord
      var requester, crNumber, transactionID sql.NullString
      var workflowID, eventID sql.NullInt64
      var createdAt, lastUpdated time.Time
      err := rows.Scan(
          &r.ID, &r.NetworkName, &r.IsNetworkNameValid, &r.OperationType,
          &requester, &crNumber, &transactionID,
          &workflowID, &eventID,
          &createdAt, &lastUpdated,
      )
      if err != nil {
          return nil, fmt.Errorf("scanProvisioningRecord: %w", err)
      }
      if requester.Valid { r.Requester = &requester.String }
      if crNumber.Valid { r.CrNumber = &crNumber.String }
      if transactionID.Valid { r.TransactionID = &transactionID.String }
      if workflowID.Valid { r.WorkflowID = &workflowID.Int64 }
      if eventID.Valid { r.EventID = &eventID.Int64 }
      r.CreatedAt = createdAt.UTC().Format(time.RFC3339)
      r.LastUpdated = lastUpdated.UTC().Format(time.RFC3339)
      return &r, nil
  }

  // CreateProvisioning inserts a ZtoProvisioningRecord for the zto_provisioning event_type.
  // Matches Python utils._create_record_and_send_event for "zto_provisioning":
  //   1. INSERT record
  //   2. UPDATE all other Create Network records with the same network_name to is_network_name_valid=false
  func CreateProvisioning(ctx context.Context, db *sql.DB, req *lf.CreateZtoProvisioningRecordRequest) (*lf.ZtoProvisioningRecord, error) {
      tx, err := db.BeginTx(ctx, nil)
      if err != nil {
          return nil, fmt.Errorf("CreateProvisioning: begin tx: %w", err)
      }
      defer tx.Rollback()

      res, err := tx.ExecContext(ctx,
          `INSERT INTO zto_ztoprovisioningrecord (network_name, is_network_name_valid, operation_type, requester, created_at, last_updated)
           VALUES (?, false, ?, ?, NOW(), NOW())`,
          req.NetworkName, OperationCreateNetwork, req.Requester,
      )
      if err != nil {
          return nil, fmt.Errorf("CreateProvisioning: insert: %w", err)
      }
      id, _ := res.LastInsertId()

      // Invalidate all other Create Network records with the same name.
      if _, err := tx.ExecContext(ctx,
          `UPDATE zto_ztoprovisioningrecord SET is_network_name_valid=false
           WHERE network_name=? AND operation_type=? AND id != ?`,
          req.NetworkName, OperationCreateNetwork, id,
      ); err != nil {
          return nil, fmt.Errorf("CreateProvisioning: invalidate: %w", err)
      }

      if err := tx.Commit(); err != nil {
          return nil, fmt.Errorf("CreateProvisioning: commit: %w", err)
      }

      rows, err := db.QueryContext(ctx,
          `SELECT id, network_name, is_network_name_valid, operation_type,
                  requester, cr_number, transaction_id, workflow_id, event_id,
                  created_at, last_updated
           FROM zto_ztoprovisioningrecord WHERE id=?`, id)
      if err != nil {
          return nil, fmt.Errorf("CreateProvisioning: fetch: %w", err)
      }
      defer rows.Close()
      if !rows.Next() {
          return nil, fmt.Errorf("CreateProvisioning: record not found after insert")
      }
      return scanProvisioningRecord(rows)
  }

  // CreateAddAccessSwitch inserts a ZtoProvisioningRecord for the zto_add_access_switch event_type.
  func CreateAddAccessSwitch(ctx context.Context, db *sql.DB, req *lf.CreateZtoAddAccessSwitchRequest) (*lf.ZtoProvisioningRecord, error) {
      res, err := db.ExecContext(ctx,
          `INSERT INTO zto_ztoprovisioningrecord (network_name, is_network_name_valid, operation_type, requester, created_at, last_updated)
           VALUES (?, false, ?, ?, NOW(), NOW())`,
          req.NetworkName, OperationAddAccessSwitch, req.Requester,
      )
      if err != nil {
          return nil, fmt.Errorf("CreateAddAccessSwitch: insert: %w", err)
      }
      id, _ := res.LastInsertId()

      rows, err := db.QueryContext(ctx,
          `SELECT id, network_name, is_network_name_valid, operation_type,
                  requester, cr_number, transaction_id, workflow_id, event_id,
                  created_at, last_updated
           FROM zto_ztoprovisioningrecord WHERE id=?`, id)
      if err != nil {
          return nil, fmt.Errorf("CreateAddAccessSwitch: fetch: %w", err)
      }
      defer rows.Close()
      if !rows.Next() {
          return nil, fmt.Errorf("CreateAddAccessSwitch: record not found after insert")
      }
      return scanProvisioningRecord(rows)
  }

  // GetPendingWan1CorrectRecord returns the first pending Wan1CorrectRecord for a workflow.
  // Used by zto_provisioning_verify_base_on_wan_correct_record.
  func GetPendingWan1CorrectRecord(ctx context.Context, db *sql.DB, workflowID int64) (*lf.Wan1CorrectRecord, error) {
      var r lf.Wan1CorrectRecord
      var zr01Raw, zr02Raw []byte
      err := db.QueryRowContext(ctx,
          `SELECT id, zr01_wan1_config, zr02_wan1_config, node_index, operator, status, workflow_id
           FROM zto_wan1correctrecord WHERE workflow_id=? AND status='pending' ORDER BY id ASC LIMIT 1`,
          workflowID,
      ).Scan(&r.ID, &zr01Raw, &zr02Raw, &r.NodeIndex, &r.Operator, &r.Status, &r.WorkflowID)
      if err == sql.ErrNoRows {
          return nil, nil
      }
      if err != nil {
          return nil, fmt.Errorf("GetPendingWan1CorrectRecord: %w", err)
      }
      if err := json.Unmarshal(zr01Raw, &r.Zr01Wan1Config); err != nil {
          return nil, fmt.Errorf("GetPendingWan1CorrectRecord: unmarshal zr01: %w", err)
      }
      if err := json.Unmarshal(zr02Raw, &r.Zr02Wan1Config); err != nil {
          return nil, fmt.Errorf("GetPendingWan1CorrectRecord: unmarshal zr02: %w", err)
      }
      return &r, nil
  }
  ```

- [ ] **Step 3: Build to verify no compile errors**

  ```bash
  cd /Users/kartisharma/Documents/lightouse/lighthouse-flow-go && go build ./...
  ```
  Expected: no errors.

- [ ] **Step 4: Commit**

  ```bash
  git add protos/lighthouse_flow.go rpci/store/zto/provisioning.go
  git commit -m "feat(zto-provisioning): add proto types and DB store layer"
  ```

---

## Task 2: HTTP API Endpoints

**Files:**
- Modify: `rpci/server.go`
- Modify: `handlers/http_handler.go`

**Interfaces:**
- Consumes: `store_zto.ListProvisioning`, `store_zto.CreateProvisioning`, `store_zto.CreateAddAccessSwitch` from Task 1
- Produces: `POST /v1/workflow/zto-provisioning-record` → creates record and fires RabbitMQ event `zto_provisioning`
- Produces: `GET /v1/workflow/zto-provisioning-record[/{id}]` → lists records
- Produces: `POST /v1/workflow/zto-add-access-switch-record` → creates record and fires event `zto_add_access_switch`
- Produces: `PATCH /v1/workflow/zto-provisioning-record/{id}` → update (cr_number, transaction_id)

- [ ] **Step 1: Add server methods to `rpci/server.go`**

  Read `rpci/server.go` first. Add next to the `ZtoMaintenance*` methods block:

  ```go
  func (s *Server) ListZtoProvisioningRecords(ctx context.Context, id int64) (*lf.ListZtoProvisioningRecordsResponse, error) {
      return store_zto.ListProvisioning(ctx, s.db, id)
  }

  func (s *Server) CreateZtoProvisioningRecord(ctx context.Context, req *lf.CreateZtoProvisioningRecordRequest) (*lf.ZtoProvisioningRecord, error) {
      record, err := store_zto.CreateProvisioning(ctx, s.db, req)
      if err != nil {
          return nil, err
      }
      eventData := map[string]any{
          "event_type":           "zto_provisioning",
          "request_datetime":     time.Now().Format("2006-01-02 15:04:05"),
          "network_id":           req.NetworkID,
          "network_tier":         req.NetworkTier,
          "network_name":         req.NetworkName,
          "region":               req.Region,
          "zr01_wan1_config":     req.Zr01Wan1Config,
          "zr02_wan1_config":     req.Zr02Wan1Config,
          "claim_oid_or_sn_list": req.ClaimOidOrSnList,
          "claim_device_list":    req.ClaimDeviceList,
          "requester":            req.Requester,
          "zto_provisioning_id":  record.ID,
      }
      if _, _, err := s.CreateOrAggregateEvent(ctx, "zto_provisioning", eventData); err != nil {
          return nil, fmt.Errorf("CreateZtoProvisioningRecord: send event: %w", err)
      }
      return record, nil
  }

  func (s *Server) CreateZtoAddAccessSwitchRecord(ctx context.Context, req *lf.CreateZtoAddAccessSwitchRequest) (*lf.ZtoProvisioningRecord, error) {
      record, err := store_zto.CreateAddAccessSwitch(ctx, s.db, req)
      if err != nil {
          return nil, err
      }
      eventData := map[string]any{
          "event_type":           "zto_add_access_switch",
          "request_datetime":     time.Now().Format("2006-01-02 15:04:05"),
          "network_name":         req.NetworkName,
          "claim_oid_or_sn_list": req.ClaimOidOrSnList,
          "claim_device_list":    req.ClaimDeviceList,
          "requester":            req.Requester,
          "zto_provisioning_id":  record.ID,
      }
      if _, _, err := s.CreateOrAggregateEvent(ctx, "zto_add_access_switch", eventData); err != nil {
          return nil, fmt.Errorf("CreateZtoAddAccessSwitchRecord: send event: %w", err)
      }
      return record, nil
  }
  ```

  Note: `CreateOrAggregateEvent` returns `(eventID, workflowID int64, err error)` — check existing signature before adding.

- [ ] **Step 2: Add HTTP handler to `handlers/http_handler.go`**

  Add after the `ZtoMaintenanceRecordHandler` block:

  ```go
  // ZtoProvisioningRecordHandler serves GET/POST/PATCH for /v1/workflow/zto-provisioning-record[/{id}].
  func (h *HTTPHandler) ZtoProvisioningRecordHandler(w http.ResponseWriter, r *http.Request) {
      ctx := r.Context()
      log := LoggerFromCtx(ctx)
      const prefix = "/v1/workflow/zto-provisioning-record"

      id, err := parseIDFromPath(r.URL.Path, prefix)
      if err != nil {
          http.Error(w, "invalid id", http.StatusBadRequest)
          return
      }

      switch r.Method {
      case http.MethodGet:
          if id == 0 {
              if qs := r.URL.Query().Get("id"); qs != "" {
                  id, _ = strconv.ParseInt(qs, 10, 64)
              }
          }
          resp, err := h.server.ListZtoProvisioningRecords(ctx, id)
          if err != nil {
              log.Error("ListZtoProvisioningRecords", "err", err)
              http.Error(w, err.Error(), http.StatusInternalServerError)
              return
          }
          if id > 0 && resp.Count == 0 {
              http.Error(w, "not found", http.StatusNotFound)
              return
          }
          writeJSON(w, resp)

      case http.MethodPost:
          var req lf.CreateZtoProvisioningRecordRequest
          if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
              http.Error(w, "invalid request body", http.StatusBadRequest)
              return
          }
          if err := validateZtoProvisioningRequest(&req); err != nil {
              http.Error(w, err.Error(), http.StatusBadRequest)
              return
          }
          // Requester comes from HTTP_USER header (same as Python: request.META["HTTP_USER"])
          if req.Requester == "" {
              req.Requester = r.Header.Get("User")
          }
          record, err := h.server.CreateZtoProvisioningRecord(ctx, &req)
          if err != nil {
              log.Error("CreateZtoProvisioningRecord", "err", err)
              http.Error(w, err.Error(), http.StatusInternalServerError)
              return
          }
          log.Info("created ZTO provisioning record", "id", record.ID)
          writeCreated(w, record)

      default:
          http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
      }
  }

  // ZtoAddAccessSwitchHandler serves POST for /v1/workflow/zto-add-access-switch-record.
  func (h *HTTPHandler) ZtoAddAccessSwitchHandler(w http.ResponseWriter, r *http.Request) {
      ctx := r.Context()
      log := LoggerFromCtx(ctx)

      if r.Method != http.MethodPost {
          http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
          return
      }
      var req lf.CreateZtoAddAccessSwitchRequest
      if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
          http.Error(w, "invalid request body", http.StatusBadRequest)
          return
      }
      if req.NetworkName == "" {
          http.Error(w, "network_name is required", http.StatusBadRequest)
          return
      }
      if req.Requester == "" {
          req.Requester = r.Header.Get("User")
      }
      record, err := h.server.CreateZtoAddAccessSwitchRecord(ctx, &req)
      if err != nil {
          log.Error("CreateZtoAddAccessSwitchRecord", "err", err)
          http.Error(w, err.Error(), http.StatusInternalServerError)
          return
      }
      log.Info("created ZTO add-access-switch record", "id", record.ID)
      writeCreated(w, record)
  }

  func validateZtoProvisioningRequest(req *lf.CreateZtoProvisioningRecordRequest) error {
      if req.NetworkName == "" {
          return fmt.Errorf("network_name is required")
      }
      if req.NetworkTier == "" {
          return fmt.Errorf("network_tier is required")
      }
      if req.Region == "" {
          return fmt.Errorf("region is required")
      }
      if len(req.ClaimDeviceList) == 0 {
          return fmt.Errorf("claim_device_list must not be empty")
      }
      return nil
  }
  ```

- [ ] **Step 3: Register routes in `main.go`**

  In the HTTP mux block, add:

  ```go
  mux.HandleFunc("/v1/workflow/zto-provisioning-record", h.ZtoProvisioningRecordHandler)
  mux.HandleFunc("/v1/workflow/zto-provisioning-record/", h.ZtoProvisioningRecordHandler)
  mux.HandleFunc("/v1/workflow/zto-add-access-switch-record", h.ZtoAddAccessSwitchHandler)
  ```

- [ ] **Step 4: Build**

  ```bash
  cd /Users/kartisharma/Documents/lightouse/lighthouse-flow-go && go build ./...
  ```

- [ ] **Step 5: Commit**

  ```bash
  git add protos/lighthouse_flow.go rpci/server.go handlers/http_handler.go main.go
  git commit -m "feat(zto-provisioning): add REST API endpoints for provisioning and add-access-switch"
  ```

---

## Task 3: Email Action (`send_email` via SMTP/ATOM)

**Files:**
- Create: `rpci/drivers/email_action.go`

**Interfaces:**
- Produces: `RegisterEmailActions()` — registers `send_email`
- `send_email` inputs: `subject_content string`, `user_email []string | string`, `message string`
- `send_email` output: `{"status": "ok"}`

Design: Python fired a Celery task and returned `{"task_id": ...}`. In Go, we call SMTP synchronously and return `{"status": "ok"}` — no task_id needed because no downstream COLLECT polls it. The workflow template should use `send_email` as a terminal TRIGGER (followed by `good_end` / `bad_end`), matching how the existing `send_slack_notify` action works.

- [ ] **Step 1: Create `rpci/drivers/email_action.go`**

  ```go
  package drivers

  import (
      "context"
      "fmt"
      "net/smtp"
      "os"
      "strings"

      "lighthouse-flow-go/rpci/engine/actions"
      lf "lighthouse-flow-go/protos"
  )

  // RegisterEmailActions registers the send_email action.
  // Call from main.go after action registration.
  func RegisterEmailActions() {
      actions.RegisterAction("send_email", actions.ActionTypeTrigger, sendEmail)
  }

  // sendEmail sends an HTML email via SMTP using the ATOM mail relay.
  // Matches Python: atom.send_email_by_atom(email_receivers, message, subject_content).
  //
  // Inputs:
  //   subject_content: string
  //   user_email: string or []any (list of strings)
  //   message: string (HTML body)
  //
  // Env vars:
  //   ATOM_HOST   — SMTP host (default: atom.corp.ebay.com)
  //   ATOM_PORT   — SMTP port (default: 25)
  //   ATOM_SENDER — From address (default: Lighthouse_NO_REPLY@ebay.com)
  func sendEmail(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
      subject, _ := inputs["subject_content"].(string)
      message, _ := inputs["message"].(string)

      var recipients []string
      switch v := inputs["user_email"].(type) {
      case string:
          recipients = []string{v}
      case []any:
          for _, e := range v {
              if s, ok := e.(string); ok {
                  recipients = append(recipients, s)
              }
          }
      }

      if len(recipients) == 0 {
          return nil, fmt.Errorf("send_email: no recipients")
      }

      host := os.Getenv("ATOM_HOST")
      if host == "" {
          host = "atom.corp.ebay.com"
      }
      port := os.Getenv("ATOM_PORT")
      if port == "" {
          port = "25"
      }
      sender := os.Getenv("ATOM_SENDER")
      if sender == "" {
          sender = "Lighthouse_NO_REPLY@ebay.com"
      }

      header := fmt.Sprintf(
          "From: Lighthouse<%s>\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/html; charset=utf-8\r\n\r\n",
          sender,
          strings.Join(recipients, ", "),
          subject,
      )
      body := header + message

      if err := smtp.SendMail(host+":"+port, nil, sender, recipients, []byte(body)); err != nil {
          return nil, fmt.Errorf("send_email: smtp: %w", err)
      }
      return map[string]any{"status": "ok"}, nil
  }
  ```

- [ ] **Step 2: Add `RegisterEmailActions()` call to `main.go`**

  In the action registration block:

  ```go
  drivers.RegisterEmailActions()
  ```

- [ ] **Step 3: Build**

  ```bash
  cd /Users/kartisharma/Documents/lightouse/lighthouse-flow-go && go build ./...
  ```

- [ ] **Step 4: Commit**

  ```bash
  git add rpci/drivers/email_action.go main.go
  git commit -m "feat(zto-provisioning): add send_email action via SMTP/ATOM"
  ```

---

## Task 4: Jira Actions (OAuth1 RSA-SHA1)

**Files:**
- Create: `rpci/drivers/jira_action.go`

**Interfaces:**
- Produces: `RegisterJiraActions()` — registers `create_jira_ticket_for_zto_provisioning`, `add_watcher_to_jira_ticket_for_zto_provisioning`
- Inputs for `create_jira_ticket_for_zto_provisioning`: `requestor string`, `network_name string`, `mx_static_ip_on_zr01 string`, `mx_static_ip_on_zr02 string`
- Output: `{"status": "SUCCESS", "result": {"issue_id": "...", "detail": "done"}}`
- Inputs for `add_watcher_to_jira_ticket_for_zto_provisioning`: `issue_id string`, `watcher string`
- Output: `{"status": "SUCCESS", "result": {"is_success": true, "detail": "done"}}`

Design: Python used Celery async + the `oauth2` library with RSA-SHA1. Go replaces this with a synchronous call using `crypto/rsa` + `crypto/sha1` for signing. No synthetic task_id needed here — these actions are called as TRIGGERs and return results directly. On error, they return a "done with error" result (matching Python's try/except pattern) rather than failing the workflow node.

Env vars: `JIRA_HOST` (default `https://jirap.corp.ebay.com`), `JIRA_OAUTH_TOKEN`, `JIRA_OAUTH_TOKEN_SECRET`, `JIRA_CONSUMER_KEY`, `JIRA_OAUTH_PRIVATE_KEY` (PEM-encoded PKCS#8 RSA private key), `ZTO_PROVISIONING_JIRA_PROJECT_ID`, `ZTO_PROVISIONING_JIRA_ISSUETYPE_ID`, `ZTO_PROVISIONING_JIRA_PRIORITY_ID`, `ZTO_PROVISIONING_JIRA_COMPONENTS_ID`, `ZTO_PROVISIONING_JIRA_ASSIGNEE`.

- [ ] **Step 1: Create `rpci/drivers/jira_action.go`**

  ```go
  package drivers

  import (
      "bytes"
      "context"
      "crypto"
      "crypto/rand"
      "crypto/rsa"
      "crypto/sha1"  //nolint:gosec — Jira OAuth1 requires SHA1
      "crypto/tls"
      "crypto/x509"
      "encoding/base64"
      "encoding/json"
      "encoding/pem"
      "fmt"
      "io"
      "net/http"
      "net/url"
      "os"
      "strconv"
      "strings"
      "time"

      "lighthouse-flow-go/rpci/engine/actions"
      lf "lighthouse-flow-go/protos"
  )

  var jiraHTTPClient = &http.Client{
      Timeout: 30 * time.Second,
      Transport: &http.Transport{
          TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec
      },
  }

  // RegisterJiraActions registers Jira ticket actions.
  func RegisterJiraActions() {
      actions.RegisterAction("create_jira_ticket_for_zto_provisioning", actions.ActionTypeTrigger, createJiraTicket)
      actions.RegisterAction("add_watcher_to_jira_ticket_for_zto_provisioning", actions.ActionTypeTrigger, addJiraWatcher)
  }

  // createJiraTicket mirrors Python: jira.create_issue(...) in work_flow/tasks.py.
  // On error returns a "done with error" result (same as Python's try/except) rather
  // than failing the node — the workflow template checks issue_id != "error".
  func createJiraTicket(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
      requestor, _ := inputs["requestor"].(string)
      networkName, _ := inputs["network_name"].(string)
      zr01IP, _ := inputs["mx_static_ip_on_zr01"].(string)
      zr02IP, _ := inputs["mx_static_ip_on_zr02"].(string)

      summary := fmt.Sprintf("ZTO Provisioning(automation): Add ZTO Public IPs to Client Settings on Global Protect for %s", networkName)
      description := fmt.Sprintf("Requestor: %s\r\n\r\n    Add the following IPs to Client Settings on Global Protect for ZTO_Office for %s\r\n    ZTO Public IP:\r\n    %s\r\n    %s",
          requestor, networkName, zr01IP, zr02IP)

      body := map[string]any{
          "fields": map[string]any{
              "project":     map[string]string{"id": os.Getenv("ZTO_PROVISIONING_JIRA_PROJECT_ID")},
              "summary":     summary,
              "issuetype":   map[string]string{"id": os.Getenv("ZTO_PROVISIONING_JIRA_ISSUETYPE_ID")},
              "assignee":    map[string]string{"name": os.Getenv("ZTO_PROVISIONING_JIRA_ASSIGNEE")},
              "priority":    map[string]string{"id": os.Getenv("ZTO_PROVISIONING_JIRA_PRIORITY_ID")},
              "description": description,
              "components":  []map[string]string{{"id": os.Getenv("ZTO_PROVISIONING_JIRA_COMPONENTS_ID")}},
          },
      }
      bodyBytes, _ := json.Marshal(body)

      jiraHost := os.Getenv("JIRA_HOST")
      if jiraHost == "" {
          jiraHost = "https://jirap.corp.ebay.com"
      }

      resp, err := jiraRequest(http.MethodPost, jiraHost+"/rest/api/2/issue", bodyBytes)
      if err != nil {
          return map[string]any{"status": "SUCCESS", "result": map[string]any{"issue_id": "error", "detail": "done with error"}}, nil
      }
      defer resp.Body.Close()
      if resp.StatusCode != 201 {
          return map[string]any{"status": "SUCCESS", "result": map[string]any{"issue_id": "error", "detail": "done with error"}}, nil
      }
      var result map[string]any
      if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
          return map[string]any{"status": "SUCCESS", "result": map[string]any{"issue_id": "error", "detail": "done with error"}}, nil
      }
      issueID, _ := result["key"].(string)
      return map[string]any{"status": "SUCCESS", "result": map[string]any{"issue_id": issueID, "detail": "done"}}, nil
  }

  // addJiraWatcher mirrors Python: jira.add_watchers(issue_id, watcher).
  func addJiraWatcher(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
      issueID, _ := inputs["issue_id"].(string)
      watcher, _ := inputs["watcher"].(string)

      jiraHost := os.Getenv("JIRA_HOST")
      if jiraHost == "" {
          jiraHost = "https://jirap.corp.ebay.com"
      }
      uri := fmt.Sprintf("%s/rest/api/2/issue/%s/watchers", jiraHost, issueID)
      bodyBytes, _ := json.Marshal(watcher)

      resp, err := jiraRequest(http.MethodPost, uri, bodyBytes)
      if err != nil {
          return map[string]any{"status": "SUCCESS", "result": map[string]any{"is_success": false, "detail": "done with error"}}, nil
      }
      defer resp.Body.Close()
      if resp.StatusCode != 204 {
          return map[string]any{"status": "SUCCESS", "result": map[string]any{"is_success": false, "detail": "done with error"}}, nil
      }
      return map[string]any{"status": "SUCCESS", "result": map[string]any{"is_success": true, "detail": "done"}}, nil
  }

  // jiraRequest performs an OAuth1 RSA-SHA1 signed HTTP request to Jira.
  // Matches Python gns_api/jira_api.py: oauth.Client with SignatureMethodRSASHA1.
  func jiraRequest(method, uri string, body []byte) (*http.Response, error) {
      privateKey, err := parseJiraPrivateKey()
      if err != nil {
          return nil, fmt.Errorf("jiraRequest: parse private key: %w", err)
      }

      oauthToken := os.Getenv("JIRA_OAUTH_TOKEN")
      oauthTokenSecret := os.Getenv("JIRA_OAUTH_TOKEN_SECRET")
      consumerKey := os.Getenv("JIRA_CONSUMER_KEY")
      nonce := base64.StdEncoding.EncodeToString([]byte(strconv.FormatInt(time.Now().UnixNano(), 10)))
      timestamp := strconv.FormatInt(time.Now().Unix(), 10)

      // Build OAuth1 base string (RFC 5849).
      params := url.Values{}
      params.Set("oauth_consumer_key", consumerKey)
      params.Set("oauth_nonce", nonce)
      params.Set("oauth_signature_method", "RSA-SHA1")
      params.Set("oauth_timestamp", timestamp)
      params.Set("oauth_token", oauthToken)
      params.Set("oauth_version", "1.0")

      parsedURL, _ := url.Parse(uri)
      baseURL := parsedURL.Scheme + "://" + parsedURL.Host + parsedURL.Path

      baseString := strings.Join([]string{
          url.QueryEscape(method),
          url.QueryEscape(baseURL),
          url.QueryEscape(params.Encode()),
      }, "&")

      // Sign with RSA-SHA1.
      hashed := sha1.Sum([]byte(baseString)) //nolint:gosec
      sig, err := rsa.SignPKCS1v15(rand.Reader, privateKey, crypto.SHA1, hashed[:])
      if err != nil {
          return nil, fmt.Errorf("jiraRequest: sign: %w", err)
      }
      params.Set("oauth_signature", base64.StdEncoding.EncodeToString(sig))
      _ = oauthTokenSecret // not used in RSA-SHA1 (matches Python behavior)

      authHeader := `OAuth ` + buildOAuthHeader(params)

      req, err := http.NewRequest(method, uri, bytes.NewReader(body))
      if err != nil {
          return nil, err
      }
      req.Header.Set("Content-Type", "application/json")
      req.Header.Set("Authorization", authHeader)

      return jiraHTTPClient.Do(req)
  }

  func buildOAuthHeader(params url.Values) string {
      parts := []string{}
      for _, k := range []string{"oauth_consumer_key", "oauth_nonce", "oauth_signature", "oauth_signature_method", "oauth_timestamp", "oauth_token", "oauth_version"} {
          parts = append(parts, fmt.Sprintf(`%s="%s"`, k, url.QueryEscape(params.Get(k))))
      }
      return strings.Join(parts, ", ")
  }

  func parseJiraPrivateKey() (*rsa.PrivateKey, error) {
      pemData := os.Getenv("JIRA_OAUTH_PRIVATE_KEY")
      if pemData == "" {
          return nil, fmt.Errorf("JIRA_OAUTH_PRIVATE_KEY not set")
      }
      block, _ := pem.Decode([]byte(pemData))
      if block == nil {
          return nil, fmt.Errorf("failed to decode PEM block")
      }
      key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
      if err != nil {
          return nil, fmt.Errorf("ParsePKCS8PrivateKey: %w", err)
      }
      rsaKey, ok := key.(*rsa.PrivateKey)
      if !ok {
          return nil, fmt.Errorf("not an RSA private key")
      }
      return rsaKey, nil
  }
  ```

- [ ] **Step 2: Add `RegisterJiraActions()` to `main.go`**

  ```go
  drivers.RegisterJiraActions()
  ```

- [ ] **Step 3: Build**

  ```bash
  cd /Users/kartisharma/Documents/lightouse/lighthouse-flow-go && go build ./...
  ```

- [ ] **Step 4: Commit**

  ```bash
  git add rpci/drivers/jira_action.go main.go
  git commit -m "feat(zto-provisioning): add Jira OAuth1 RSA-SHA1 actions"
  ```

---

## Task 5: SNow Provisioning Actions

**Files:**
- Modify: `rpci/drivers/snow_action.go`

**Interfaces:**
- Consumes: `getSnowToken()`, `snowPost()`, `encodeSNRTaskID()` / `decodeSNRTaskID()` already in `snow_action.go`
- Produces: action `create_cr_ticket_in_snow` (TRIGGER) — generic CR for ZTO provisioning
- Produces: action `create_standard_request_in_snow` (TRIGGER) — Corp Firewall Request or Email Forwarding SR

Before starting: read the full `snow_action.go` to understand `encodeSNRTaskID`, `snowPost`, `snowGet`, and `collectResultByTaskID` (the existing COLLECT).

**Note on system design change:** Python's `create_cr_ticket_in_snow` (in `snow_driver.py`) fired a Celery task and returned a raw Celery `task_id`. The COLLECT was `collect_result_by_task_id` (already in `snow_action.go`). In Go, we use the same synthetic `snr:` encoding: the TRIGGER does the SNow call inline and encodes the result, the COLLECT decodes it instantly. No polling needed.

- [ ] **Step 1: Add `create_cr_ticket_in_snow` to `snow_action.go`**

  Read the full `snow_action.go` first, then add in the `RegisterSnowActions` function and as a new action function:

  ```go
  // In RegisterSnowActions(), add:
  actions.RegisterAction("create_cr_ticket_in_snow", actions.ActionTypeTrigger, createCrTicketInSnow)
  actions.RegisterAction("create_standard_request_in_snow", actions.ActionTypeTrigger, createStandardRequestInSnow)
  ```

  ```go
  // create_cr_ticket_in_snow opens a generic ServiceNow CR.
  // Used by ZTO Provisioning. Matches Python snow_driver.py → tasks.create_cr_ticket_in_snow.
  // Inputs: cr_info map (pre-built by zto_provisioning_generate_cr_info action).
  // Returns: {"task_id": "snr:<base64({"transaction_id":"..."})>"}
  func createCrTicketInSnow(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
      crInfo, ok := inputs["cr_info"].(map[string]any)
      if !ok {
          return nil, fmt.Errorf("create_cr_ticket_in_snow: cr_info must be an object")
      }

      token, err := getSnowToken()
      if err != nil {
          return nil, fmt.Errorf("create_cr_ticket_in_snow: get token: %w", err)
      }

      bodyBytes, _ := json.Marshal(crInfo)
      vipHost := os.Getenv("SNOW_VIP_HOST")
      resp, err := snowPost(token, vipHost+"/api/message/send", bodyBytes)
      if err != nil {
          return nil, fmt.Errorf("create_cr_ticket_in_snow: post: %w", err)
      }
      defer resp.Body.Close()

      var result map[string]any
      if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
          return nil, fmt.Errorf("create_cr_ticket_in_snow: decode response: %w", err)
      }

      transactionID, _ := result["transaction_id"].(string)
      taskID, err := encodeSNRTaskID(map[string]any{"transaction_id": transactionID})
      if err != nil {
          return nil, fmt.Errorf("create_cr_ticket_in_snow: encode task_id: %w", err)
      }
      return map[string]any{"task_id": taskID}, nil
  }

  // create_standard_request_in_snow creates a Corp Firewall Request or Email Forwarding SR.
  // Matches Python snow_driver.py → create_standard_request_in_snow.
  // Inputs: tag ("Corp Firewall Request" or "Email Forwarding"), requested_for, network_name,
  //         mx_static_ip_on_zr01, mx_static_ip_on_zr02, plus optional override fields.
  // Returns: {"task_id": "snr:<base64({"transaction_id":"..."})>"}
  func createStandardRequestInSnow(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
      tag, _ := inputs["tag"].(string)
      requestedFor, _ := inputs["requested_for"].(string)
      networkName, _ := inputs["network_name"].(string)
      zr01IP, _ := inputs["mx_static_ip_on_zr01"].(string)
      zr02IP, _ := inputs["mx_static_ip_on_zr02"].(string)

      var payload map[string]any

      switch tag {
      case "Corp Firewall Request":
          destIP, _ := inputs["v_destination_ip_hostname"].(string)
          if destIP == "" {
              destIP = os.Getenv("ZTO_PROVISIONING_SNOW_CORP_FW_DEST_IP")
          }
          destPort, _ := inputs["v_destination_port_protocol_services"].(string)
          if destPort == "" {
              destPort = os.Getenv("ZTO_PROVISIONING_SNOW_CORP_FW_DEST_PORT")
          }
          desc, _ := inputs["u_description"].(string)
          if desc == "" {
              desc = fmt.Sprintf("Allow traffic from ZTO Public IP to ATOM Public IP for ZTO provisioning for %s", networkName)
          }
          payload = map[string]any{
              "short_description": os.Getenv("ZTO_PROVISIONING_SNOW_CORP_FW_SHORT_DESC"),
              "requested_for":     requestedFor,
              "category":          os.Getenv("ZTO_PROVISIONING_SNOW_CORP_FW_CATEGORY"),
              "type":              os.Getenv("ZTO_PROVISIONING_SNOW_CORP_FW_TYPE"),
              "subtype":           os.Getenv("ZTO_PROVISIONING_SNOW_CORP_FW_SUBTYPE"),
              "variables": map[string]any{
                  "v_source_ip_hostname":                zr01IP + ", " + zr02IP,
                  "v_destination_ip_hostname":           destIP,
                  "v_destination_port_protocol_services": destPort,
                  "u_description":                      desc,
              },
          }
      case "Email Forwarding":
          desc, _ := inputs["description"].(string)
          if desc == "" {
              desc = fmt.Sprintf("<p>Public IP allow list for %s</p><p>%s</p><p>%s</p>", networkName, zr01IP, zr02IP)
          }
          payload = map[string]any{
              "short_description": os.Getenv("ZTO_PROVISIONING_SNOW_EMAIL_FWD_SHORT_DESC"),
              "description":       desc,
              "requested_for":     requestedFor,
              "category":          os.Getenv("ZTO_PROVISIONING_SNOW_EMAIL_FWD_CATEGORY"),
              "type":              os.Getenv("ZTO_PROVISIONING_SNOW_EMAIL_FWD_TYPE"),
              "subtype":           os.Getenv("ZTO_PROVISIONING_SNOW_EMAIL_FWD_SUBTYPE"),
          }
      default:
          return nil, fmt.Errorf("create_standard_request_in_snow: unknown tag %q", tag)
      }

      token, err := getSnowToken()
      if err != nil {
          return nil, fmt.Errorf("create_standard_request_in_snow: get token: %w", err)
      }
      bodyBytes, _ := json.Marshal(payload)
      vipHost := os.Getenv("SNOW_VIP_HOST")
      resp, err := snowPost(token, vipHost+"/api/message/send", bodyBytes)
      if err != nil {
          return nil, fmt.Errorf("create_standard_request_in_snow: post: %w", err)
      }
      defer resp.Body.Close()

      var result map[string]any
      json.NewDecoder(resp.Body).Decode(&result) //nolint:errcheck
      transactionID, _ := result["transaction_id"].(string)
      taskID, err := encodeSNRTaskID(map[string]any{"transaction_id": transactionID, "tag": tag})
      if err != nil {
          return nil, fmt.Errorf("create_standard_request_in_snow: encode: %w", err)
      }
      return map[string]any{"task_id": taskID}, nil
  }
  ```

  **Note:** Check whether `encodeSNRTaskID` / `decodeSNRTaskID` are already exported functions or unexported helpers in `snow_action.go`. If unexported, either export them or copy the encoding logic (it's just `"snr:" + base64url(json)`).

- [ ] **Step 2: Build**

  ```bash
  cd /Users/kartisharma/Documents/lightouse/lighthouse-flow-go && go build ./...
  ```

- [ ] **Step 3: Commit**

  ```bash
  git add rpci/drivers/snow_action.go
  git commit -m "feat(zto-provisioning): add create_cr_ticket_in_snow and create_standard_request_in_snow actions"
  ```

---

## Task 6: ZTO Provisioning Local DB Actions

**Files:**
- Create: `rpci/drivers/zto_provisioning_action.go`

**Interfaces:**
- Consumes: `store_zto.GetPendingWan1CorrectRecord(ctx, db, workflowID)` from Task 1
- Produces: `RegisterZtoProvisioningActions(db *sql.DB)` — registers all 12 actions below

**Action inventory** (Python source: `zto/local_actions.py`):

| Action | Type | What it does |
|---|---|---|
| `zto_provisioning_generate_general_n8n_flow_inputs` | TRIGGER | Packages record data as `{"general_inputs": {...}}` for n8n |
| `zto_provisioning_generate_approval_request_email_info` | TRIGGER | Builds HTML email body + recipient list for approval notification |
| `zto_provisioning_generate_cr_info` | TRIGGER | Builds SNow CR `cr_info` dict |
| `zto_provisioning_update_cr_into_record` | TRIGGER | Writes `transaction_id` to `zto_ztoprovisioningrecord` |
| `zto_provisioning_update_n8n_general_inputs` | TRIGGER | Patches `network_id` into existing `general_inputs` |
| `zto_provisioning_verify_base_on_wan_correct_record` | COLLECT | Polls DB for pending `Wan1CorrectRecord`; returns updated inputs when found |
| `zto_provisioning_add_request_record` | TRIGGER | Links `ZtoProvisioningRecord` to workflow+event FKs |
| `zto_provisioning_update_network_name_to_valid` | TRIGGER | Sets `is_network_name_valid=true` |
| `zto_provisioning_sync_snow_req_number` | COLLECT | Polls SNow GET for REQ number by `target_link` |
| `zto_add_access_switch_generate_general_n8n_flow_inputs` | TRIGGER | Same as `zto_provisioning_generate_general_n8n_flow_inputs` but without WAN configs |
| `zto_add_access_switch_generate_approval_request_email_info` | TRIGGER | Builds approval email for Add Access Switch flow |
| `zto_add_access_switch_generate_cr_info` | TRIGGER | Builds SNow CR for Add Access Switch |

- [ ] **Step 1: Create `rpci/drivers/zto_provisioning_action.go`**

  ```go
  package drivers

  import (
      "context"
      "database/sql"
      "encoding/json"
      "fmt"
      "os"
      "strings"
      "time"

      "lighthouse-flow-go/rpci/engine/actions"
      lf "lighthouse-flow-go/protos"
      store_zto "lighthouse-flow-go/rpci/store/zto"
  )

  // RegisterZtoProvisioningActions registers all ZTO provisioning workflow actions.
  func RegisterZtoProvisioningActions(db *sql.DB) {
      // ── shared n8n input packagers ───────────────────────────────────────────
      actions.RegisterAction("zto_provisioning_generate_general_n8n_flow_inputs", actions.ActionTypeTrigger, ztoProvisioningGenerateN8nInputs)
      actions.RegisterAction("zto_add_access_switch_generate_general_n8n_flow_inputs", actions.ActionTypeTrigger, ztoAddAccessSwitchGenerateN8nInputs)

      // ── email info builders ──────────────────────────────────────────────────
      actions.RegisterAction("zto_provisioning_generate_approval_request_email_info", actions.ActionTypeTrigger, ztoProvisioningGenerateEmailInfo)
      actions.RegisterAction("zto_add_access_switch_generate_approval_request_email_info", actions.ActionTypeTrigger, ztoAddAccessSwitchGenerateEmailInfo)

      // ── CR info builders ─────────────────────────────────────────────────────
      actions.RegisterAction("zto_provisioning_generate_cr_info", actions.ActionTypeTrigger, ztoProvisioningGenerateCrInfo)
      actions.RegisterAction("zto_add_access_switch_generate_cr_info", actions.ActionTypeTrigger, ztoAddAccessSwitchGenerateCrInfo)

      // ── DB CRUD actions ──────────────────────────────────────────────────────
      actions.RegisterAction("zto_provisioning_update_cr_into_record", actions.ActionTypeTrigger, makeZtoProvisioningUpdateCr(db))
      actions.RegisterAction("zto_provisioning_update_n8n_general_inputs", actions.ActionTypeTrigger, ztoProvisioningUpdateN8nInputs)
      actions.RegisterAction("zto_provisioning_add_request_record", actions.ActionTypeTrigger, makeZtoProvisioningAddRequestRecord(db))
      actions.RegisterAction("zto_provisioning_update_network_name_to_valid", actions.ActionTypeTrigger, makeZtoProvisioningUpdateNetworkNameValid(db))

      // ── COLLECT actions ──────────────────────────────────────────────────────
      actions.RegisterAction("zto_provisioning_verify_base_on_wan_correct_record", actions.ActionTypeCollect, makeZtoProvisioningVerifyWan1(db))
      actions.RegisterAction("zto_provisioning_sync_snow_req_number", actions.ActionTypeCollect, ztoProvisioningSyncSnowReqNumber)
  }

  // ── n8n input packagers ───────────────────────────────────────────────────────

  // zto_provisioning_generate_general_n8n_flow_inputs packages provisioning record
  // fields as n8n inputs. Lowercases hostname in each claim device entry.
  // Matches Python local_actions.py → zto_provisioning_generate_general_n8n_flow_inputs.
  func ztoProvisioningGenerateN8nInputs(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
      networkName, _ := inputs["network_name"].(string)
      networkTier, _ := inputs["network_tier"].(string)
      region, _ := inputs["region"].(string)
      networkID, _ := inputs["network_id"].(string)
      zr01, _ := inputs["zr01_wan1_config"].(map[string]any)
      zr02, _ := inputs["zr02_wan1_config"].(map[string]any)
      rawList, _ := inputs["claim_device_list"].([]any)

      claimDeviceList := normalizeClaimDeviceList(rawList)

      return map[string]any{
          "general_inputs": map[string]any{
              "network_id":        networkID,
              "network_tier":      networkTier,
              "network_name":      networkName,
              "region":            region,
              "zr01_wan1_config":  zr01,
              "zr02_wan1_config":  zr02,
              "claim_device_list": claimDeviceList,
          },
      }, nil
  }

  // zto_add_access_switch_generate_general_n8n_flow_inputs — same as above but
  // without WAN configs (Add Access Switch doesn't configure WAN interfaces).
  func ztoAddAccessSwitchGenerateN8nInputs(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
      networkName, _ := inputs["network_name"].(string)
      rawList, _ := inputs["claim_device_list"].([]any)
      claimDeviceList := normalizeClaimDeviceList(rawList)
      return map[string]any{
          "general_inputs": map[string]any{
              "network_name":      networkName,
              "claim_device_list": claimDeviceList,
          },
      }, nil
  }

  // normalizeClaimDeviceList extracts {mac_address, serial_number, hostname} from each
  // claim device and lowercases hostname. Matches Python list comprehension in local_actions.py.
  func normalizeClaimDeviceList(raw []any) []map[string]any {
      result := make([]map[string]any, 0, len(raw))
      for _, item := range raw {
          if cdl, ok := item.(map[string]any); ok {
              hostname, _ := cdl["hostname"].(string)
              result = append(result, map[string]any{
                  "mac_address":   cdl["mac_address"],
                  "serial_number": cdl["serial_number"],
                  "hostname":      strings.ToLower(hostname),
              })
          }
      }
      return result
  }

  // ── email info builders ───────────────────────────────────────────────────────

  func ztoProvisioningGenerateEmailInfo(_ context.Context, inputs map[string]any, flow *lf.WorkflowDetail) (map[string]any, error) {
      requester, _ := inputs["requester"].(string)
      networkName, _ := inputs["network_name"].(string)
      region, _ := inputs["region"].(string)
      zr01, _ := inputs["zr01_wan1_config"].(map[string]any)
      zr02, _ := inputs["zr02_wan1_config"].(map[string]any)
      oidList := toStringSlice(inputs["claim_oid_or_sn_list"])
      rawDevices, _ := inputs["claim_device_list"].([]any)

      baseURL := os.Getenv("LIGHTHOUSE_BASE_URL")
      if baseURL == "" {
          baseURL = "https://lighthouse.corp.ebay.com"
      }
      pageLink := fmt.Sprintf("%s/toolbox/ZTO-provisioning?filters=%%7B%%22flow_id%%22%%3A%%20%d%%7D&detailModalVisible=1", baseURL, flow.ID)

      sendTo := []string{requester + "@ebay.com"}
      for _, e := range strings.Split(os.Getenv("ZTO_PROVISIONING_APPROVE_EMAIL_TO"), ",") {
          if e = strings.TrimSpace(e); e != "" {
              sendTo = append(sendTo, e)
          }
      }

      hostnameLines := buildDeviceLines(rawDevices)
      content := buildProvisioningEmailHTML(pageLink, networkName, region, zr01, zr02, strings.Join(oidList, ", "), hostnameLines)

      return map[string]any{
          "subject_content": "[ZTO Provisioning] CNS > Request submitted",
          "user_email":      sendTo,
          "message":         content,
      }, nil
  }

  func ztoAddAccessSwitchGenerateEmailInfo(_ context.Context, inputs map[string]any, flow *lf.WorkflowDetail) (map[string]any, error) {
      requester, _ := inputs["requester"].(string)
      networkName, _ := inputs["network_name"].(string)
      oidList := toStringSlice(inputs["claim_oid_or_sn_list"])
      rawDevices, _ := inputs["claim_device_list"].([]any)

      baseURL := os.Getenv("LIGHTHOUSE_BASE_URL")
      if baseURL == "" {
          baseURL = "https://lighthouse.corp.ebay.com"
      }
      pageLink := fmt.Sprintf("%s/toolbox/ZTO-provisioning?filters=%%7B%%22flow_id%%22%%3A%%20%d%%7D&detailModalVisible=1", baseURL, flow.ID)

      sendTo := []string{requester + "@ebay.com"}
      for _, e := range strings.Split(os.Getenv("ZTO_ADD_ACCESS_SWITCH_APPROVE_EMAIL_TO"), ",") {
          if e = strings.TrimSpace(e); e != "" {
              sendTo = append(sendTo, e)
          }
      }

      hostnameLines := buildDeviceLines(rawDevices)
      content := buildAddAccessSwitchEmailHTML(pageLink, networkName, strings.Join(oidList, ", "), hostnameLines)

      return map[string]any{
          "subject_content": "[ZTO Add Access Switch] CNS > Request submitted",
          "user_email":      sendTo,
          "message":         content,
      }, nil
  }

  // ── CR info builders ──────────────────────────────────────────────────────────

  func ztoProvisioningGenerateCrInfo(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
      requester, _ := inputs["requester"].(string)
      networkName, _ := inputs["network_name"].(string)
      rawDevices, _ := inputs["claim_device_list"].([]any)
      hostnames := extractHostnames(rawDevices)

      return map[string]any{
          "cr_info": map[string]any{
              "source": "lighthouse",
              "table":  "x_ebay_change_mgmt_import_change_api_data",
              "payload": map[string]any{
                  "short_description":     fmt.Sprintf("NoDown-%s-ZTO Meraki Deployment for %s", networkName, networkName),
                  "category":             "CNS CoreNetwork",
                  "type":                 "Configuration",
                  "subtype":              "Other",
                  "cis":                  hostnames,
                  "implementation_plan":  "Use automation with API and follow deployment steps of SOP. https://wiki.corp.ebay.com/display/OGNS/SOP+for+Cisco+Meraki+Deployment",
                  "verification_plan":    "Each step is defined with expected response from API call.",
                  "rollback_plan":        "Engineer will delete the network and alert template when rollback is required.",
                  "business_justification": "ZTO new site network deployment",
                  "environment":          "Production",
                  "assigned_group":       "CNS CoreNetwork",
                  "human_trigger":        "true",
                  "status":               "Implement",
                  "requested_by":         requester,
                  "x_ebay_core_config_type": "Configuration",
              },
          },
      }, nil
  }

  func ztoAddAccessSwitchGenerateCrInfo(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
      requester, _ := inputs["requester"].(string)
      networkName, _ := inputs["network_name"].(string)
      rawDevices, _ := inputs["claim_device_list"].([]any)
      hostnames := extractHostnames(rawDevices)

      return map[string]any{
          "cr_info": map[string]any{
              "source": "lighthouse",
              "table":  "x_ebay_change_mgmt_import_change_api_data",
              "payload": map[string]any{
                  "short_description":     fmt.Sprintf("NoDown-%s-ZTO Meraki ZA Switch Deployment for %s", networkName, networkName),
                  "category":             "CNS CoreNetwork",
                  "type":                 "Configuration",
                  "subtype":              "Other",
                  "cis":                  hostnames,
                  "implementation_plan":  "Use automation to deploy the new switches to the existing network. Follow the https://wiki.corp.ebay.com/display/OGNS/SOP+for+Cisco+Meraki+Deployment to deploy ZA switches only.",
                  "verification_plan":    "Each step is defined with expected response from API call.",
                  "rollback_plan":        "Engineer will remove the switches from the network and de-claim the switches from the org level.",
                  "business_justification": "ZTO new access switch deployment.",
                  "environment":          "Production",
                  "assigned_group":       "CNS CoreNetwork",
                  "human_trigger":        "true",
                  "status":               "Implement",
                  "requested_by":         requester,
                  "x_ebay_core_config_type": "Configuration",
              },
          },
      }, nil
  }

  // ── DB CRUD actions ───────────────────────────────────────────────────────────

  func makeZtoProvisioningUpdateCr(db *sql.DB) actions.ActionFunc {
      return func(ctx context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
          idRaw, _ := inputs["zto_provisioning_id"]
          var id int64
          switch v := idRaw.(type) {
          case float64:
              id = int64(v)
          case int64:
              id = v
          }
          transactionID, _ := inputs["transaction_id"].(string)

          res, err := db.ExecContext(ctx,
              `UPDATE zto_ztoprovisioningrecord SET transaction_id=?, last_updated=NOW() WHERE id=?`,
              transactionID, id,
          )
          if err != nil {
              return nil, fmt.Errorf("zto_provisioning_update_cr_into_record: %w", err)
          }
          n, _ := res.RowsAffected()
          if n == 0 {
              return map[string]any{"status": "not ok"}, nil
          }
          return map[string]any{"status": "ok"}, nil
      }
  }

  func ztoProvisioningUpdateN8nInputs(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
      networkID, _ := inputs["network_id"].(string)
      generalInputs, _ := inputs["general_inputs"].(map[string]any)

      updated := make(map[string]any, len(generalInputs)+1)
      for k, v := range generalInputs {
          updated[k] = v
      }
      updated["network_id"] = networkID
      return map[string]any{"updated_inputs": updated}, nil
  }

  func makeZtoProvisioningAddRequestRecord(db *sql.DB) actions.ActionFunc {
      return func(ctx context.Context, inputs map[string]any, flow *lf.WorkflowDetail) (map[string]any, error) {
          idRaw, _ := inputs["zto_provisioning_id"]
          var id int64
          switch v := idRaw.(type) {
          case float64:
              id = int64(v)
          case int64:
              id = v
          }
          res, err := db.ExecContext(ctx,
              `UPDATE zto_ztoprovisioningrecord SET workflow_id=?, event_id=?, last_updated=NOW() WHERE id=?`,
              flow.WorkflowID, flow.EventID, id,
          )
          if err != nil {
              return nil, fmt.Errorf("zto_provisioning_add_request_record: %w", err)
          }
          n, _ := res.RowsAffected()
          if n == 0 {
              return map[string]any{"status": "not ok"}, nil
          }
          return map[string]any{"status": "ok"}, nil
      }
  }

  func makeZtoProvisioningUpdateNetworkNameValid(db *sql.DB) actions.ActionFunc {
      return func(ctx context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
          idRaw, _ := inputs["zto_provisioning_id"]
          var id int64
          switch v := idRaw.(type) {
          case float64:
              id = int64(v)
          case int64:
              id = v
          }
          res, err := db.ExecContext(ctx,
              `UPDATE zto_ztoprovisioningrecord SET is_network_name_valid=true, last_updated=NOW() WHERE id=?`,
              id,
          )
          if err != nil {
              return nil, fmt.Errorf("zto_provisioning_update_network_name_to_valid: %w", err)
          }
          n, _ := res.RowsAffected()
          if n == 0 {
              return map[string]any{"status": "not ok"}, nil
          }
          return map[string]any{"status": "ok"}, nil
      }
  }

  // ── COLLECT actions ───────────────────────────────────────────────────────────

  // makeZtoProvisioningVerifyWan1 polls for a pending Wan1CorrectRecord.
  // Returns nil, nil (engine retries) until a pending record exists with node_index+1 == current_node_index.
  // Matches Python local_actions.py → zto_provisioning_verify_base_on_wan_correct_record.
  func makeZtoProvisioningVerifyWan1(db *sql.DB) actions.ActionFunc {
      return func(ctx context.Context, inputs map[string]any, flow *lf.WorkflowDetail) (map[string]any, error) {
          // Determine current node index from last chain entry.
          var currentNodeIndex int
          if len(flow.Chains) > 0 {
              last := flow.Chains[len(flow.Chains)-1]
              if ni, ok := last["node_index"].(float64); ok {
                  currentNodeIndex = int(ni)
              }
          }

          rec, err := store_zto.GetPendingWan1CorrectRecord(ctx, db, flow.WorkflowID)
          if err != nil {
              return nil, fmt.Errorf("zto_provisioning_verify_base_on_wan_correct_record: %w", err)
          }
          if rec == nil {
              return nil, nil // no pending record yet — stay at this node
          }

          if rec.NodeIndex+1 != currentNodeIndex {
              return nil, fmt.Errorf("unexpected node index: current=%d, prev=%d", currentNodeIndex, rec.NodeIndex)
          }

          // Deep-copy inputs and inject updated WAN configs.
          updatedInputs := make(map[string]any, len(inputs)+2)
          for k, v := range inputs {
              updatedInputs[k] = v
          }
          updatedInputs["zr01_wan1_config"] = rec.Zr01Wan1Config
          updatedInputs["zr02_wan1_config"] = rec.Zr02Wan1Config

          return map[string]any{"updated_inputs": updatedInputs}, nil
      }
  }

  // ztoProvisioningSyncSnowReqNumber polls SNow for a REQ number via target_link.
  // Returns nil, nil while pending. Returns result on success.
  // Matches Python local_actions.py → zto_provisioning_sync_snow_req_number.
  // Note: Python's `count` countdown is replaced by the engine's normal COLLECT retry cycle.
  func ztoProvisioningSyncSnowReqNumber(ctx context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
      tag, _ := inputs["tag"].(string)
      targetLink, _ := inputs["target_link"].(string)

      token, err := getSnowToken()
      if err != nil {
          return nil, fmt.Errorf("zto_provisioning_sync_snow_req_number: get token: %w", err)
      }

      snowHost := os.Getenv("SNOW_HOST")
      queryURL := fmt.Sprintf("%s/api/now/table/change_request?sysparm_query=x_ebay_message_bus_msb_transaction_id=%s", snowHost, targetLink)

      req, err := http.NewRequestWithContext(ctx, http.MethodGet, queryURL, nil)
      if err != nil {
          return nil, fmt.Errorf("zto_provisioning_sync_snow_req_number: build req: %w", err)
      }
      req.Header.Set("Authorization", "Bearer "+token)
      resp, err := snowExtHTTPClient.Do(req)
      if err != nil {
          return nil, nil // treat as still pending
      }
      defer resp.Body.Close()

      var result struct {
          Result []struct {
              Number string `json:"number"`
          } `json:"result"`
      }
      if err := json.NewDecoder(resp.Body).Decode(&result); err != nil || len(result.Result) == 0 {
          return nil, nil // not ready yet
      }

      reqNumber := result.Result[0].Number
      return map[string]any{
          "status": "SUCCESS",
          "result": map[string]any{
              tag + "_REQ_Number": reqNumber,
              "detail":           "done",
          },
      }, nil
  }

  // ── HTML builder helpers ──────────────────────────────────────────────────────

  func buildProvisioningEmailHTML(pageLink, networkName, region string, zr01, zr02 map[string]any, oidList, hostnameLines string) string {
      return fmt.Sprintf(`<html><head><style>p{line-height:1.6;}</style></head><body>
  <p>The below ZTO provisioning request has been <b>submitted and pending on approval!</b> Go to approve or reject the request <a href="%s">here</a>.<br>
  <b>Network Name:</b> %s<br><b>Region:</b> %s<br>
  <b>>>>WAN1 on ZR01<<<</b><br>
  <b>DHCP Enabled:</b> %v<br><b>VLAN ID:</b> %v<br><b>MX Static IP:</b> %v<br><b>Subnet Mask:</b> %v<br><b>Gateway IP:</b> %v<br><b>Primary DNS:</b> %v<br><b>Secondary DNS:</b> %v<br>
  <b>>>>WAN1 on ZR02<<<</b><br>
  <b>DHCP Enabled:</b> %v<br><b>VLAN ID:</b> %v<br><b>MX Static IP:</b> %v<br><b>Subnet Mask:</b> %v<br><b>Gateway IP:</b> %v<br><b>Primary DNS:</b> %v<br><b>Secondary DNS:</b> %v<br>
  <b>Claim Devices:</b> %s<br><b>Hostname Mapping:</b><br>%s<br>
  Find an issue? Report to <a href="dl-ebay-cns-devtooling@ebay.com">dl-ebay-cns-devtooling@ebay.com</a>.</p></body></html>`,
          pageLink, networkName, region,
          zr01["dhcp_enabled"], zr01["vlan_id"], zr01["mx_static_ip"], zr01["subnet_mask"], zr01["gateway_ip"], zr01["primary_dns"], zr01["secondary_dns"],
          zr02["dhcp_enabled"], zr02["vlan_id"], zr02["mx_static_ip"], zr02["subnet_mask"], zr02["gateway_ip"], zr02["primary_dns"], zr02["secondary_dns"],
          oidList, hostnameLines,
      )
  }

  func buildAddAccessSwitchEmailHTML(pageLink, networkName, oidList, hostnameLines string) string {
      return fmt.Sprintf(`<html><head><style>p{line-height:1.6;}</style></head><body>
  <p>The below "ZTO Add Access Switch" request has been <b>submitted and pending on approval!</b> Go to approve or reject the request <a href="%s">here</a>.<br>
  <b>Network Name:</b> %s<br><b>Claim Devices:</b> %s<br><b>Hostname Mapping:</b><br>%s<br>
  Find an issue? Report to <a href="dl-ebay-cns-devtooling@ebay.com">dl-ebay-cns-devtooling@ebay.com</a>.</p></body></html>`,
          pageLink, networkName, oidList, hostnameLines,
      )
  }

  func buildDeviceLines(rawDevices []any) string {
      lines := make([]string, 0, len(rawDevices))
      for _, item := range rawDevices {
          if cdl, ok := item.(map[string]any); ok {
              lines = append(lines, fmt.Sprintf("%v, %v, %v, %v, %v",
                  cdl["order_number"], cdl["model"], cdl["mac_address"], cdl["serial_number"], cdl["hostname"]))
          }
      }
      return strings.Join(lines, "<br>")
  }

  func extractHostnames(rawDevices []any) []string {
      hostnames := make([]string, 0, len(rawDevices))
      for _, item := range rawDevices {
          if cdl, ok := item.(map[string]any); ok {
              if h, ok := cdl["hostname"].(string); ok {
                  hostnames = append(hostnames, h)
              }
          }
      }
      return hostnames
  }

  func toStringSlice(v any) []string {
      raw, _ := v.([]any)
      result := make([]string, 0, len(raw))
      for _, item := range raw {
          if s, ok := item.(string); ok {
              result = append(result, s)
          }
      }
      return result
  }
  ```

  **Note:** `flow.WorkflowID` and `flow.EventID` — check the actual field names on `*lf.WorkflowDetail` in `protos/lighthouse_flow.go` before using them. Use whatever fields hold the workflow ID and event ID.

- [ ] **Step 2: Build**

  ```bash
  cd /Users/kartisharma/Documents/lightouse/lighthouse-flow-go && go build ./...
  ```

- [ ] **Step 3: Commit**

  ```bash
  git add rpci/drivers/zto_provisioning_action.go
  git commit -m "feat(zto-provisioning): add all 12 local DB + COLLECT actions for ZTO provisioning flows"
  ```

---

## Task 7: Wire Everything in `main.go` + Final Cleanup

**Files:**
- Modify: `main.go`
- Modify: `.claude/plan.md`

- [ ] **Step 1: Add all registration calls to `main.go`**

  In the action registration block (after existing driver registrations):

  ```go
  drivers.RegisterEmailActions()
  drivers.RegisterJiraActions()
  drivers.RegisterZtoProvisioningActions(db)
  // snow_action.go already has RegisterSnowActions() — the new provisioning actions
  // are added to that function in Task 5, so no new call needed here.
  ```

- [ ] **Step 2: Verify routes registered in `main.go`**

  Confirm these routes appear (added in Task 2):

  ```go
  mux.HandleFunc("/v1/workflow/zto-provisioning-record", h.ZtoProvisioningRecordHandler)
  mux.HandleFunc("/v1/workflow/zto-provisioning-record/", h.ZtoProvisioningRecordHandler)
  mux.HandleFunc("/v1/workflow/zto-add-access-switch-record", h.ZtoAddAccessSwitchHandler)
  ```

- [ ] **Step 3: Full build + smoke test**

  ```bash
  cd /Users/kartisharma/Documents/lightouse/lighthouse-flow-go && go build ./...
  ```

  Then start the server locally and confirm `POST /v1/workflow/zto-provisioning-record` returns 201 with a record ID.

- [ ] **Step 4: Update `.claude/plan.md`**

  Mark "ZTO Provisioning (future)" item as done with today's date and note all new files.

- [ ] **Step 5: Final commit**

  ```bash
  git add main.go .claude/plan.md
  git commit -m "feat(zto-provisioning): wire all provisioning actions and routes in main.go"
  ```

---

## Self-Review Checklist

**Spec coverage:**

| Requirement | Task |
|---|---|
| `zto_provisioning_generate_general_n8n_flow_inputs` | Task 6 |
| `zto_provisioning_generate_approval_request_email_info` | Task 6 |
| `zto_provisioning_generate_cr_info` | Task 6 |
| `zto_provisioning_update_cr_into_record` | Task 6 |
| `zto_provisioning_update_n8n_general_inputs` | Task 6 |
| `zto_provisioning_verify_base_on_wan_correct_record` | Task 6 |
| `zto_provisioning_add_request_record` | Task 6 |
| `zto_provisioning_update_network_name_to_valid` | Task 6 |
| `zto_provisioning_sync_snow_req_number` | Task 6 |
| `zto_add_access_switch_*` (3 actions) | Task 6 |
| `send_email` via ATOM SMTP | Task 3 |
| `create_jira_ticket_for_zto_provisioning` | Task 4 |
| `add_watcher_to_jira_ticket_for_zto_provisioning` | Task 4 |
| `create_cr_ticket_in_snow` | Task 5 |
| `create_standard_request_in_snow` | Task 5 |
| `POST /v1/workflow/zto-provisioning-record` | Task 2 |
| `GET /v1/workflow/zto-provisioning-record[/{id}]` | Task 2 |
| `POST /v1/workflow/zto-add-access-switch-record` | Task 2 |
| Proto types + DB store | Task 1 |

**Known open items (system design decisions to make before implementing):**
1. `flow.WorkflowID` vs `flow.ID` — check exact field names on `*lf.WorkflowDetail` before Task 6.
2. `encodeSNRTaskID` / `decodeSNRTaskID` — check if exported in `snow_action.go` before Task 5; if not, export them.
3. `snowPost` / `snowGet` helpers — check if they exist as named functions or if the POST logic is inline in each action.
4. The `zto_provisioning_sync_snow_req_number` action needs `snowExtHTTPClient` which is defined in `snow_action.go` — this means the action must live in the same package (`drivers`), which it does. No issue.
5. DB table name: Python uses `zto_ztoprovisioningrecord` (Django app_label `zto` + model name). Verify against actual DB schema before running.
6. `Wan1CorrectRecord` table name: `zto_wan1correctrecord` — verify in DB.
