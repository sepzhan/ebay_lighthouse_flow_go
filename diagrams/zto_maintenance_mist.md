# ZTO Maintenance — Mist (`zto_maintenance_mist`)

**DB template ID:** 15  
**First node:** `update_zto_maintenance_record_for_mist`  
**Trigger:** ZTO cron finds a Mist record where `plan_start_at <= NOW()` and `mist_event_id IS NULL` and `is_canceled = 0`.

---

## Event Data (from ZTO cron)

```json
{
  "zto_maintenance_record_id": 123,
  "network_name": ["SLC01-DC-Office"],
  "region": "us",
  "requester": "user@ebay.com",
  "device_type": "AP",
  "device_name": ["AP-001"],
  "business_justification": "Scheduled maintenance",
  "maintenance_time": 60
}
```

> **Note:** Mist network name normalization: `SLC01-DC-Office1` and `SLC01-DC-Office2` are both normalized to `SLC01-DC-Office` before the event is fired (deduplication). Applies only to Mist path.

---

## Flow Diagram

```mermaid
flowchart TD
    START([Event: zto_maintenance_mist\nfrom ZTO cron]) --> A

    A["update_zto_maintenance_record_for_mist\naction: update_zto_maintenance_record_for_mist\nGo: no-op — cron already set mist_event_id + mist_workflow_id\nPython: wrote FKs inside workflow action"]
    A -->|"status == 'ok'"| B

    B["zto_maintenance_generate_general_n8n_flow_inputs\naction: zto_maintenance_generate_general_n8n_flow_inputs\nPackages event fields into general_inputs dict"]
    B -->|"True — always"| C

    C["trigger_n8n_add_site_or_site_group_to_suppressed_alarms\naction: trigger_n8n_flow_general\ntask_name = 'add_site_or_site_group_to_suppressed_alarms'\nGenerates task_id = 'n8n-meta-{wf_id}-{node_idx}-{unix_ts}'\nPOSTs {task_id, ...general_inputs} to n8n webhook with Basic Auth\nn8n suppresses Mist alarms for the site and writes result to Redis DB-4"]
    C -->|"task_id is truthy"| D

    D["collect_n8n_add_site_or_site_group_to_suppressed_alarms\naction: collect_n8n_result\nCOLLECT: polls Redis DB-4 for n8n result\nResult includes status + result dict (with 'detail' list)"]
    D -->|"status == 'SUCCESS'\nAND result.detail[0] == 'find site id is empty'\n(Mist site not found by network_name)\n⚠️ FORMULA BUG: Go cannot evaluate dict subscript result['detail'][0]"| BAD1([❌ bad_end\nMist site ID not found])
    D -->|"status == 'SUCCESS'\n(site suppressed, maintenance window open)"| E

    E["sleep_until_at_plan_end_time\naction: sleep_until_at_plan_end_time\nCOLLECT: SELECT plan_end_at FROM zto_maintenance_ztomaintenancerecord WHERE id=?\npolls DB each engine tick until plan_end_at <= NOW()"]
    E -->|"status == 'ok'"| F

    F["trigger_n8n_remove_site_or_site_group_to_suppressed_alarms_and_liveness_check\naction: trigger_n8n_flow_general\ntask_name = 'remove_site_or_site_group_to_suppressed_alarms_and_liveness_check'\nRemoves Mist alarm suppression + runs liveness check on APs"]
    F -->|"task_id is truthy"| G

    G["collect_n8n_remove_site_or_site_group_to_suppressed_alarms_and_liveness_check\naction: collect_n8n_result\nCOLLECT: polls Redis DB-4\nResult includes status + result dict (before/after device state)"]
    G -->|"status == 'SUCCESS'"| H

    H["check_disconnected_device_for_mist\naction: check_disconnected_device_for_mist\nComputes set(after.detail) − set(before.detail)\nAPs in after but not in before = newly disconnected during maintenance\nNote: Python source has typo 'defore' for 'before' — preserved in Go input key"]
    H -->|"slack_details is truthy\n(newly disconnected APs found)"| I
    H -->|"not slack_details\n(all APs healthy after maintenance)"| GOOD([✅ good_end])

    I["generate_slack_blocks_for_mist\naction: generate_slack_blocks_for_mist\nBuilds Slack Block Kit payload — one block pair per disconnected AP\nIncludes: ap_name, time_detected, business_justification, Mist GUI link"]
    I -->|"blocks is truthy"| J

    J["send_slack_notify_for_general\naction: send_slack_notify_for_general\nPOST to SLACK_WEBHOOK_URL\ninputs: blocks list (no channel_id override for Mist)"]
    J -->|"task_id is truthy"| BAD2([❌ bad_end\nSlack alert sent about disconnected APs])
```

---

## ⚠️ Known Formula Resolver Bug

The `collect_n8n_add_site_or_site_group_to_suppressed_alarms` bad_end condition uses:

```
status == "SUCCESS" 
and result["detail"] 
and result["detail"][0] == "find site id is empty"
```

The Go formula resolver (`engine/formula.go`) does **not** support dict subscript access (`result["detail"]`). As a result:
- The bad_end branch cannot be correctly evaluated in Go.
- The clause `{{...output.result}}["detail"]` is treated as a plain string literal (always truthy).
- In practice, the second branch (`status == "SUCCESS"`) fires first and the bad_end is never reached for the "site not found" case.
- **Fix required:** Enhance `resolveNodeOutput` to support subscript access, or restructure the n8n result so `detail[0]` is a top-level output key.

---

## Go Implementation Status

| Node | Action | Go file | Status |
|---|---|---|---|
| `update_zto_maintenance_record_for_mist` | `update_zto_maintenance_record_for_mist` | `rpci/drivers/zto_maintenance_action.go` | ✅ Done (no-op) |
| `zto_maintenance_generate_general_n8n_flow_inputs` | `zto_maintenance_generate_general_n8n_flow_inputs` | `rpci/drivers/zto_maintenance_action.go` | ✅ Done |
| `trigger_n8n_add_site_or_site_group_to_suppressed_alarms` | `trigger_n8n_flow_general` | `rpci/drivers/zto_maintenance_action.go` | ✅ Done |
| `collect_n8n_add_site_or_site_group_to_suppressed_alarms` | `collect_n8n_result` | `rpci/drivers/zto_maintenance_action.go` | ✅ Done (action OK; bad_end branch has formula bug) |
| `sleep_until_at_plan_end_time` | `sleep_until_at_plan_end_time` | `rpci/drivers/zto_maintenance_action.go` | ✅ Done |
| `trigger_n8n_remove_site_or_site_group_to_suppressed_alarms_and_liveness_check` | `trigger_n8n_flow_general` | `rpci/drivers/zto_maintenance_action.go` | ✅ Done |
| `collect_n8n_remove_site_or_site_group_to_suppressed_alarms_and_liveness_check` | `collect_n8n_result` | `rpci/drivers/zto_maintenance_action.go` | ✅ Done |
| `check_disconnected_device_for_mist` | `check_disconnected_device_for_mist` | `rpci/drivers/zto_maintenance_action.go` | ✅ Done |
| `generate_slack_blocks_for_mist` | `generate_slack_blocks_for_mist` | `rpci/drivers/zto_maintenance_action.go` | ✅ Done |
| `send_slack_notify_for_general` | `send_slack_notify_for_general` | `rpci/drivers/zto_maintenance_action.go` | ✅ Done |

## Python vs Go Differences

| Behaviour | Python | Go | Reason |
|---|---|---|---|
| `update_zto_maintenance_record_for_*` | Writes `mist_workflow` + `mist_event` FKs inside workflow action | No-op — cron sets FKs immediately | Prevents cron re-triggering |
| Network name normalization | `zto_maintenance/utils.py` pre-processes Mist event data | `engine/cron/cron.go` applies same normalization | Same logic, different location |
| n8n result storage | Redis DB-4 | Redis DB-4 | Identical |
| Slack send | Celery task → HTTP | Direct HTTP POST | No Celery needed |

## Cron Entry Path (Go)

```
engine/cron/cron.go tick (ZTO_CRON_INTERVAL_SECONDS, default 60s):
  GetDueZtoMaintenanceRecords()
    WHERE plan_start_at <= NOW()
      AND mist_event_id IS NULL
      AND is_canceled = 0
      AND device_type IN (AP, Switch, WholeNetwork)
  → network_name normalization: SLC01-DC-Office1/2 → SLC01-DC-Office
  → CreateOrAggregateEvent("zto_maintenance_mist", mistRawData)
  → SetZtoMaintenanceWorkflowAndEvent(id, eventID, workflowID)
    — writes mist_event_id + mist_workflow_id immediately
```
