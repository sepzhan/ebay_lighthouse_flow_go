# ZTO Maintenance — Meraki (`zto_maintenance_meraki`)

**DB template ID:** 14  
**First node:** `update_zto_maintenance_record_for_meraki`  
**Trigger:** ZTO cron finds a Meraki record where `plan_start_at <= NOW()` and `meraki_event_id IS NULL` and `is_canceled = 0`.

---

## Event Data (from ZTO cron)

```json
{
  "zto_maintenance_record_id": 123,
  "network_name": ["SLC01-DC-Office"],
  "region": "us",
  "requester": "user@ebay.com",
  "device_type": "MX",
  "device_name": ["MX-001"],
  "business_justification": "Scheduled maintenance",
  "maintenance_time": 60
}
```

---

## Flow Diagram

```mermaid
flowchart TD
    START([Event: zto_maintenance_meraki\nfrom ZTO cron]) --> A

    A["update_zto_maintenance_record_for_meraki\naction: update_zto_maintenance_record_for_meraki\nGo: no-op — cron already set meraki_event_id + meraki_workflow_id\nPython: wrote FKs inside workflow action"]
    A -->|"status == 'ok'"| B

    B["zto_maintenance_generate_general_n8n_flow_inputs\naction: zto_maintenance_generate_general_n8n_flow_inputs\nPackages event fields into general_inputs dict"]
    B -->|"True — always"| C

    C["trigger_n8n_update_networks_and_devices_tag_to_maintain\naction: trigger_n8n_flow_general\ntask_name = 'update_networks_and_devices_tag_to_maintain'\nGenerates task_id = 'n8n-meta-{wf_id}-{node_idx}-{unix_ts}'\nPOSTs {task_id, ...general_inputs} to n8n webhook with Basic Auth\nn8n writes result to Redis DB-4 when done"]
    C -->|"task_id is truthy"| D

    D["collect_n8n_update_networks_and_devices_tag_to_maintain\naction: collect_n8n_result\nCOLLECT: redis.GET(task_id) — nil → retry; value → check status"]
    D -->|"status == 'SUCCESS'"| E

    E["sleep_until_at_plan_end_time\naction: sleep_until_at_plan_end_time\nCOLLECT: SELECT plan_end_at FROM zto_maintenance_ztomaintenancerecord WHERE id=?\npolls DB each engine tick until plan_end_at <= NOW()"]
    E -->|"status == 'ok'"| F

    F["trigger_n8n_update_networks_and_devices_tag_to_prod_and_liveness_check\naction: trigger_n8n_flow_general\ntask_name = 'update_networks_and_devices_tag_to_prod_and_liveness_check'\nSame n8n trigger pattern — same general_inputs"]
    F -->|"task_id is truthy"| G

    G["collect_n8n_update_networks_and_devices_tag_to_prod_and_liveness_check\naction: collect_n8n_result\nCOLLECT: polls Redis DB-4\nResult includes status + optional slack_details list"]
    G -->|"status == 'SUCCESS'\nAND slack_details is truthy\n(n8n found device liveness issues)"| H
    G -->|"status == 'SUCCESS'\nAND not slack_details\n(all devices healthy — no issues)"| GOOD([✅ good_end])

    H["generate_slack_blocks_for_meraki\naction: generate_slack_blocks_for_meraki\nBuilds Slack Block Kit payload from slack_details list\nEach item: organization_name, network_name, network_tags, hostname, serial, model, device_tags, ping_loss"]
    H -->|"blocks is truthy"| I

    I["send_slack_notify_for_general\naction: send_slack_notify_for_general\nPOST to SLACK_WEBHOOK_URL\ninputs: blocks list + channel_id = 'C07C2RSGR8D'"]
    I -->|"task_id is truthy"| BAD([❌ bad_end\nSlack alert sent about liveness failures])
```

---

## Go Implementation Status

| Node | Action | Go file | Status |
|---|---|---|---|
| `update_zto_maintenance_record_for_meraki` | `update_zto_maintenance_record_for_meraki` | `rpci/drivers/zto_maintenance_action.go` | ✅ Done (no-op) |
| `zto_maintenance_generate_general_n8n_flow_inputs` | `zto_maintenance_generate_general_n8n_flow_inputs` | `rpci/drivers/zto_maintenance_action.go` | ✅ Done |
| `trigger_n8n_update_networks_and_devices_tag_to_maintain` | `trigger_n8n_flow_general` | `rpci/drivers/zto_maintenance_action.go` | ✅ Done |
| `collect_n8n_update_networks_and_devices_tag_to_maintain` | `collect_n8n_result` | `rpci/drivers/zto_maintenance_action.go` | ✅ Done |
| `sleep_until_at_plan_end_time` | `sleep_until_at_plan_end_time` | `rpci/drivers/zto_maintenance_action.go` | ✅ Done |
| `trigger_n8n_update_networks_and_devices_tag_to_prod_and_liveness_check` | `trigger_n8n_flow_general` | `rpci/drivers/zto_maintenance_action.go` | ✅ Done |
| `collect_n8n_update_networks_and_devices_tag_to_prod_and_liveness_check` | `collect_n8n_result` | `rpci/drivers/zto_maintenance_action.go` | ✅ Done |
| `generate_slack_blocks_for_meraki` | `generate_slack_blocks_for_meraki` | `rpci/drivers/zto_maintenance_action.go` | ✅ Done |
| `send_slack_notify_for_general` | `send_slack_notify_for_general` | `rpci/drivers/zto_maintenance_action.go` | ✅ Done |

## Python vs Go Differences

| Behaviour | Python | Go | Reason |
|---|---|---|---|
| `update_zto_maintenance_record_for_*` | Writes `meraki_workflow` + `meraki_event` FKs to DB inside workflow action | No-op — cron sets FKs immediately before workflow starts | Prevents cron from re-triggering the same plan on next tick |
| n8n result storage | n8n writes result to Redis DB-4 | Same Redis lookup | Identical |
| Slack send | Celery task → worker → HTTP | Direct HTTP POST | No Celery needed |

## Cron Entry Path (Go)

```
engine/cron/cron.go tick (ZTO_CRON_INTERVAL_SECONDS, default 60s):
  GetDueZtoMaintenanceRecords()
    WHERE plan_start_at <= NOW()
      AND meraki_event_id IS NULL
      AND is_canceled = 0
      AND device_type IN (MX, Switch, WholeNetwork)
  → CreateOrAggregateEvent("zto_maintenance_meraki", rawData)
  → SetZtoMaintenanceWorkflowAndEvent(id, eventID, workflowID)
    — writes meraki_event_id + meraki_workflow_id immediately
    — prevents re-fire on next cron tick
```
