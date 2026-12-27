# LB Cert Renewal (`renew_cert_flow`)

**DB template ID:** 1  
**First node:** `retrieve_serial_number__trigger`  
**Trigger:** Zabbix detects an expiring cert → Lighthouse publishes to RabbitMQ `lh-workflow-event` → Go consumer → `CreateOrAggregateEvent("cert_renew", rawData)`.

---

## Event Data (from Zabbix / Lighthouse)

```json
{
  "event_type": "cert_renew",
  "hostname": "lab1-entlb-003.lab.corpnet.ebay.com",
  "cert_name": "lighthousedev1.corpnet.ebay.com.crt",
  "partition": "Common",
  "expire_time": "2026-07-01T00:00:00+00:00"
}
```

---

## DB Tables Used

```
cert_renew_certrenewrecord:
  id, old_serial_number (unique), new_serial_number, cert_content,
  old_cert_name, new_cert_name, old_expired_time, new_expired_time,
  latest_host_cert_imported_at, latest_host_cert_activated_at,
  latest_cr_number, workflow_id (FK), reserved_field, created_at, last_updated

cert_renew_certrenewhost:
  id, hostname, status (in_progress/done), role (source/replica),
  cert_renew_record_id (FK), workflow_id (OneToOneField → unique),
  reserved_field, created_at, last_updated
```

---

## Phase 1 — Discovery

```mermaid
flowchart TD
    START([Event: cert_renew\nfrom RabbitMQ consumer]) --> rsn_t

    rsn_t["retrieve_serial_number__trigger\naction: retrieve_serial_number__trigger\nPOST /retrieve_serial_number/ to GNS Ansible\ninputs: hostname, cert_name, partition\noutput: task_id"]
    rsn_t -->|"task_id != None"| rsn_c

    rsn_c["retrieve_serial_number__collect\naction: retrieve_serial_number__collect\nGET /gns_ansible/api/v1/task/result/{task_id}/\nCOLLECT: PENDING/STARTED → retry; SUCCESS → serial_number"]
    rsn_c -->|"serial_number == None\n(cert not found on F5)"| BAD1([❌ bad_end])
    rsn_c -->|"serial_number != None"| rci_t

    rci_t["retrieve_cert_info__trigger\naction: retrieve_cert_info__trigger\nPOST /retrieve_cert_info/\ninputs: hostname, cert_name, partition"]
    rci_t -->|"task_id != None"| rci_c

    rci_c["retrieve_cert_info__collect\naction: retrieve_cert_info__collect\nreturns: issuer, common_name, ou, city, state, country, organization, email_address, subject_alternative_name\nAll used to generate CSR later"]
    rci_c -->|"success == True"| cicu_t

    cicu_t["check_if_cert_in_use__trigger\naction: check_if_cert_in_use__trigger\nPOST /check_if_cert_in_use/\ninputs: hostname, cert_name, partition"]
    cicu_t -->|"task_id != None"| cicu_c

    cicu_c["check_if_cert_in_use__collect\naction: check_if_cert_in_use__collect\noutput: in_use (bool)"]
    cicu_c -->|"in_use == False\n(cert not attached to any Virtual Server)"| BAD2([❌ bad_end])
    cicu_c -->|"in_use == True"| ext

    ext["check_if_external\naction: check_if_external\ninput: issuer (from retrieve_cert_info__collect)\noutput: is_external = !strings.Contains(toLower(issuer), 'ebay')"]
    ext -->|"is_external == True\n(issuer does not contain 'ebay' — external cert, skip)"| BAD3([❌ bad_end\nexternal cert])
    ext -->|"is_external != True\n(issuer contains 'ebay' — eBay-internal cert, proceed)"| cithcu
```

---

## Phase 2 — Multi-Region Gate

```mermaid
flowchart TD
    cithcu["check_if_this_host_cert_updated\naction: check_if_this_host_cert_updated\nLooks for a DONE certrenewhost row for this hostname\nbelonging to a DIFFERENT workflow_id\noutput: if_this_host_cert_updated (bool)"]
    cithcu -->|"if_this_host_cert_updated == True\n(another workflow already renewed cert for this host)"| GOOD1([✅ good_end\nalready done by another workflow])
    cithcu -->|"if_this_host_cert_updated != True"| circa

    circa["check_if_request_cert_apply\naction: check_if_request_cert_apply\nLooks up certrenewrecord by old_serial_number\nFirst time: INSERT record with new_serial_number='collecting', new_cert_name='generating'\nSame workflow: no-op\nDifferent workflow: multi-region case (another host is SOURCE)\noutput: if_request_cert_apply (bool)"]
    circa -->|"if_request_cert_apply == True\n(SOURCE already requested cert — this is REPLICA)"| REPLICA
    circa -->|"if_request_cert_apply != True\n(no record yet — this is SOURCE)"| SOURCE
```

---

## Phase 3a — SOURCE Path: Request New Certificate

```mermaid
flowchart TD
    SOURCE["→ from check_if_request_cert_apply (SOURCE path)"]

    rii["record_init_info\naction: record_init_info\nTx: UPDATE certrenewrecord SET old_cert_name, old_expired_time\n    UPSERT certrenewhost (role='source', status='in_progress')\noutput: status='recorded'"]
    rii -->|"status == 'recorded'"| ucn

    ucn["update_cert_name\naction: update_cert_name\ninput: cert_name (from retrieve_cert_info.common_name)\nGenerates: {common_name}-{YYYY-MM}.crt using time.Now()\noutput: new_cert_name"]
    ucn -->|"new_cert_name != None"| rncn

    rncn["record_new_cert_name\naction: record_new_cert_name\nUPDATE certrenewrecord SET new_cert_name=? WHERE old_serial_number=?\noutput: status='recorded'"]
    rncn -->|"status == 'recorded'"| gcspk_t

    gcspk_t["generate_csr_and_pk__trigger\naction: generate_csr_and_pk__trigger\nPOST /generate_csr_and_pk/ to GNS Ansible\ninputs: hostname, cert_name (=new_cert_name), ou, city, state, country,\n        common_name, organization, email_address, subject_alternative_name\n(falls back to CERT_DEFAULT_EMAIL_ADDRESS env if email_address empty)"]
    gcspk_t -->|"task_id != None"| gcspk_c

    gcspk_c["generate_csr_and_pk__collect\naction: generate_csr_and_pk__collect\nGET GNS Ansible task result\noutput: csr_content, success"]
    gcspk_c -->|"success == True"| act_t

    act_t["apply_cert__trigger\naction: apply_cert__trigger\nOAuth2 token (client_credentials) → CERT_PORTAL_OAUTH_URL\nPOST CERT_PORTAL_URL/certportalambient/api/csr/autosubmit\nbody: {groupEmail, csrPem, webServerType='ReverseProxy'}\nValidates resp.status == 'OK'\noutput: request_id"]
    act_t -->|"request_id != None"| act_c

    act_c["apply_cert__collect\naction: apply_cert__collect\nGET CERT_PORTAL_URL/certportalambient/api/cert/autorenewal/{request_id}\nCOLLECT: pemBytes null → retry; pemBytes present → strip CRLF, wrap PEM headers\noutput: cert_content, success"]
    act_c -->|"success == True\n(cert issued by cert portal)"| raac

    raac["record_after_apply_cert\naction: record_after_apply_cert\nParses PEM via crypto/x509: extracts new_serial_number (colon-hex) + new_expired_time\nUPDATE certrenewrecord SET cert_content, new_serial_number, new_expired_time\noutput: status='recorded'"]
    raac -->|"status == 'recorded'"| CERTREADY
```

---

## Phase 3b — REPLICA Path: Wait for Source

```mermaid
flowchart TD
    REPLICA["→ from check_if_request_cert_apply (REPLICA path)"]

    rrh["record_replica_host\naction: record_replica_host\nUPSERT certrenewhost (role='replica', status='in_progress')\nON DUPLICATE KEY UPDATE (workflow_id is unique)\noutput: status='recorded'"]
    rrh -->|"status == 'recorded'"| CERTREADY
```

---

## Phase 4 — Wait for Cert in Record Table (Source + Replica converge here)

```mermaid
flowchart TD
    CERTREADY["→ both SOURCE and REPLICA paths converge here"]

    gnert["get_new_cert_from_record_table\naction: get_new_cert_from_record_table\nSELECT cert_content, new_cert_name FROM certrenewrecord WHERE old_serial_number=?\noutput: new_cert_content, new_cert_name"]
    gnert -->|"new_cert_content not in [None,''] AND new_cert_name != None\n(source has finished applying cert — proceed to import)"| cinipk
    gnert -->|"new_cert_content in [None,''] OR new_cert_name == None\n(source not done yet — replica must wait)"| sfm_s

    sfm_s["suspend_for_20_minutes__start\naction: suspend_for_minutes__start\ninput: minutes=20 (hardcoded in template)\nUPDATE workflow SET resume_at = NOW() + 20min\nEngine filter: resume_at IS NULL OR resume_at <= NOW()\noutput: task_id"]
    sfm_s -->|"task_id != None"| sfm_e

    sfm_e["suspend_for_20_minutes__end\naction: suspend_for_minutes__end\nCOLLECT: SELECT resume_at WHERE id=workflowID\nresume_at still future → nil,nil (engine already filters this out)\nresume_at passed → output: status='SUCCESS'"]
    sfm_e -->|"status == 'SUCCESS'\n(20 min elapsed — loop back and check again)"| gnert
```

---

## Phase 5 — Import Certificate onto F5

```mermaid
flowchart TD
    cinipk["check_if_need_import_pk\naction: check_if_need_import_pk\nLooks up certrenewhost role by serial_number + hostname\noutput: if_need_import_pk = (role != 'source')"]
    cinipk -->|"if_need_import_pk == True\n(REPLICA host — needs private key from source F5)"| gibipk
    cinipk -->|"if_need_import_pk != True\n(SOURCE host — already has the private key)"| ic_t

    gibipk["get_info_before_import_pk\naction: get_info_before_import_pk\nJOIN certrenewhost + certrenewrecord WHERE role='source'\noutput: src_host (source F5 hostname), new_cert_name"]
    gibipk -->|"new_cert_name != None AND src_host != None"| ipk_t

    ipk_t["import_pk__trigger\naction: import_pk__trigger\nPOST /import_private_key/ to GNS Ansible\ninputs: src_host, key_name (=new_cert_name), dest_host (=event.hostname)"]
    ipk_t -->|"task_id != None"| ipk_c

    ipk_c["import_pk__collect\naction: import_pk__collect\nGET GNS Ansible task result\noutput: success"]
    ipk_c -->|"success == True"| ic_t

    ic_t["import_cert__trigger\naction: import_cert__trigger\nPOST /import_cert/ to GNS Ansible\ninputs: hostname, cert_content (=new_cert_content), new_cert_name"]
    ic_t -->|"task_id != None"| ic_c

    ic_c["import_cert__collect\naction: import_cert__collect\noutput: success"]
    ic_c -->|"success == True"| sc_t

    sc_t["save_config__trigger\naction: save_config__trigger\nPOST /save_config/ to GNS Ansible\nSaves F5 running config to disk\ninputs: hostname"]
    sc_t -->|"task_id != None"| sc_c

    sc_c["save_config__collect\naction: save_config__collect\noutput: success"]
    sc_c -->|"success == True"| raci

    raci["record_after_cert_imported\naction: record_after_cert_imported\nTx: UPDATE certrenewhost SET status='done'\n    UPDATE certrenewrecord SET latest_host_cert_imported_at=NOW()\noutput: status='recorded'"]
    raci -->|"status == 'recorded'"| rifac_t
```

---

## Phase 6 — Cert Activation (ServiceNow CR + MMI)

```mermaid
flowchart TD
    rifac_t["retrieve_infos_for_activation_cert__trigger\naction: retrieve_infos_for_activation_cert__trigger\nPOST /retrieve_infos_for_activation_cert/ to GNS Ansible\ninputs: hostname, cert_name (old), new_cert_name, partition\nReturns list of SSL profiles to activate"]
    rifac_t -->|"task_id != None"| rifac_c

    rifac_c["retrieve_infos_for_activation_cert__collect\naction: retrieve_infos_for_activation_cert__collect\noutput: infos_for_activation_cert (list of ssl profile dicts)"]
    rifac_c -->|"infos_for_activation_cert == []\n(no SSL profiles using this cert)"| BAD_INFOS([❌ bad_end])
    rifac_c -->|"infos_for_activation_cert != []"| cctis

    cctis["create_cr_ticket_in_snow_for_activation_cert\naction: create_cr_ticket_in_snow_for_activation_cert\nBuilds tmsh commands for cert swap\nPOST to SNOW_VIP_HOST/api/message/send (OAuth2 password grant)\nGo: does HTTP call immediately, encodes result as synthetic task_id 'snr:<base64>'\noutput: task_id"]
    cctis -->|"task_id != None"| gtidis

    gtidis["get_transaction_id_in_snow_for_activation_cert\naction: collect_result_by_task_id\nDecodes synthetic task_id 'snr:...' instantly\noutput: transaction_id"]
    gtidis -->|"transaction_id != None"| srtgcn

    srtgcn["send_request_to_get_CR_number_in_snow\naction: get_cr_number_in_snow\nGET SNOW_HOST/api/now/table/change_request?sysparm_query=x_ebay_message_bus_msb_transaction_id=...\nEncodes cr_number + transaction_id as synthetic task_id\noutput: task_id"]
    srtgcn -->|"task_id != None"| gcnis

    gcnis["get_cr_number_in_snow_for_activation_cert\naction: collect_result_by_task_id\nDecodes synthetic task_id\noutput: cr_number, transaction_id"]
    gcnis -->|"cr_number != None"| cmmi

    cmmi["check_MMI\naction: check_if_MMI_allowed\nGET MMI_HOST/api/change/check/{cr_number}\n404 → if_MMI_allowed=null; response → true/false\nEncodes result as synthetic task_id\noutput: task_id"]
    cmmi -->|"task_id != None"| gmmi

    gmmi["get_MMI\naction: collect_result_by_task_id\nDecodes synthetic task_id\noutput: if_MMI_allowed (True/False/null)"]
    gmmi -->|"if_MMI_allowed == False\n(Meraki Maintenance Inhibit is blocking)"| stwt
    gmmi -->|"if_MMI_allowed == True\n(MMI clear — proceed to implementation)"| cctis2

    stwt["start_to_wait_10_minutes\naction: suspend_for_minutes__start\ninput: minutes=10 (hardcoded in template)\nUPDATE workflow SET resume_at = NOW() + 10min\noutput: task_id"]
    stwt -->|"task_id != None"| moat

    moat["move_on_after_10_minutes\naction: collect_result_by_task_id\nDecodes synthetic task_id\nCondition: True (unconditional loop back)"]
    moat -->|"True — always loop back"| cmmi

    cctis2["change_cr_ticket_to_implementation_in_snow\naction: change_cr_ticket_to_implementation_in_snow\nPOST to SNOW_VIP_HOST with status=Implement + transaction_id\nEncodes is_success=true as synthetic task_id\noutput: task_id"]
    cctis2 -->|"task_id != None"| ciccts

    ciccts["check_if_cr_ticket_change_status_successfully\naction: collect_result_by_task_id\nDecodes synthetic task_id\noutput: is_success"]
    ciccts -->|"is_success == True"| act_t2

    act_t2["activation_cert__trigger\naction: activation_cert__trigger\nLoops over retrieve_info_list (SSL profiles)\nFires one POST /activation_cert/ per SSL profile\noutput: task_ids (list — one per SSL profile)"]
    act_t2 -->|"task_ids != []"| act_c2

    act_c2["activation_cert__collect\naction: activation_cert__collect\nCOLLECT: Polls ALL task_ids\nAny still PENDING/STARTED → nil,nil (retry)\nAny FAILURE → error\nAll SUCCESS → output: success=true/false"]
    act_c2 -->|"success == False\n(activation failed)"| cctiaf
    act_c2 -->|"success == True\n(all SSL profiles activated)"| aacs_t
```

---

## Phase 7 — Failure Path

```mermaid
flowchart TD
    cctiaf["close_cr_ticket_in_snow_after_activation_failed\naction: close_cr_ticket_in_snow_failed\nPOST to SNOW_VIP_HOST with status=Closed, close_code='rolled back/incomplete'\ninputs: transaction_id (from get_cr_number_in_snow_for_activation_cert)\noutput: task_id"]
    cctiaf -->|"task_id != None"| cicctfs

    cicctfs["check_if_closed_cr_ticket_failed_successfully\naction: check_if_task_done_with_succeed\nAny valid task_id → output: is_success=true"]
    cicctfs -->|"is_success == True"| sslack

    sslack["send_slack_notify\naction: send_slack_notify\nPOST to SLACK_API_HOST/api/chat.postMessage with Bearer SLACK_API_TOKEN\ninputs: hostname (event), channel_id='C04GW0EQLPN', new_cert_name\nUrgent activation failure alert\noutput: task_id='done'"]
    sslack -->|"task_id != None"| BAD_ACT([❌ bad_end\nactivation failed, CR closed, Slack sent])
```

---

## Phase 8 — Success Path

```mermaid
flowchart TD
    aacs_t["after_activation_save_config__trigger\naction: save_config__trigger\nPOST /save_config/ to GNS Ansible after cert swap\ninputs: hostname"]
    aacs_t -->|"task_id != None"| aacs_c

    aacs_c["after_activation_save_config__collect\naction: save_config__collect\noutput: success"]
    aacs_c -->|"success == True"| cctias

    cctias["close_cr_ticket_in_snow_after_activation_successfully\naction: close_cr_ticket_in_snow\nPOST to SNOW_VIP_HOST with status=Closed, close_code=successful\ninputs: transaction_id (from get_cr_number_in_snow_for_activation_cert)\noutput: task_id"]
    cctias -->|"task_id != None"| ciccts2

    ciccts2["check_if_closed_cr_ticket_successfully\naction: check_if_task_done_with_succeed\noutput: is_success"]
    ciccts2 -->|"is_success == True"| raca

    raca["record_after_cert_activated\naction: record_after_cert_activated\nTx: UPDATE certrenewhost SET status='done'\n    UPDATE certrenewrecord SET latest_host_cert_activated_at=NOW(), latest_cr_number=cr_number\noutput: status='recorded'"]
    raca -->|"status == 'recorded'"| GOOD_DONE([✅ good_end\ncert renewed and activated])
```

---

## ⚠️ Known Formula Resolver Bugs

### ~~Bug 1~~ — `check_if_external` node — **FIXED**

**Was:** `local_judge` (no-op) + Python `in`/`not in` conditions referencing `$Node.input.issuer` — Go formula resolver cannot evaluate these.

**Fix applied:**
- New action `check_if_external` added to `rpci/drivers/cert_renew_action.go` — returns `{"is_external": !strings.Contains(toLower(issuer), "ebay")}`
- DB template updated: action → `check_if_external`, conditions → `== True` / `!= True` on `$Node["check_if_external"].output.is_external`

### Bug 2 — `get_new_cert_from_record_table` condition: Python list membership

The condition for branching to `suspend_for_20_minutes__start` is:

```
{{...new_cert_content}} in [None, ''] or {{...new_cert_name}} == None
```

The `in [None, '']` clause is not handled by Go's `evaluateClause` (no `==`/`!=` split, just truthy check). It would be treated as a string literal — always truthy. This means the **suspend branch always triggers** regardless of whether cert_content is present.

**Fix:** Change the template conditions to use explicit `== None` and `== ""` checks with `and`/`or` clauses that the Go resolver can handle. Or restructure the action to return `{"cert_ready": true/false}` and change condition to `cert_ready == True`/`cert_ready != True`.

---

## Go Implementation Status

| Node | Action | Go file | Status |
|---|---|---|---|
| `retrieve_serial_number__trigger/collect` | `retrieve_serial_number__trigger/collect` | `rpci/drivers/ansible_action.go` | ✅ Done |
| `retrieve_cert_info__trigger/collect` | `retrieve_cert_info__trigger/collect` | `rpci/drivers/ansible_action.go` | ✅ Done |
| `check_if_cert_in_use__trigger/collect` | `check_if_cert_in_use__trigger/collect` | `rpci/drivers/ansible_action.go` | ✅ Done |
| `check_if_external` | `check_if_external` | `rpci/drivers/cert_renew_action.go` | ✅ Done (action + DB template fixed) |
| `check_if_this_host_cert_updated` | `check_if_this_host_cert_updated` | `rpci/drivers/cert_renew_action.go` | ✅ Done |
| `check_if_request_cert_apply` | `check_if_request_cert_apply` | `rpci/drivers/cert_renew_action.go` | ✅ Done |
| `record_init_info` | `record_init_info` | `rpci/drivers/cert_renew_action.go` | ✅ Done |
| `update_cert_name` | `update_cert_name` | `rpci/drivers/cert_renew_action.go` | ✅ Done |
| `record_new_cert_name` | `record_new_cert_name` | `rpci/drivers/cert_renew_action.go` | ✅ Done |
| `generate_csr_and_pk__trigger/collect` | `generate_csr_and_pk__trigger/collect` | `rpci/drivers/ansible_action.go` | ✅ Done |
| `apply_cert__trigger/collect` | `apply_cert__trigger/collect` | `rpci/drivers/cert_portal_action.go` | ✅ Done |
| `record_after_apply_cert` | `record_after_apply_cert` | `rpci/drivers/cert_renew_action.go` | ✅ Done |
| `record_replica_host` | `record_replica_host` | `rpci/drivers/cert_renew_action.go` | ✅ Done |
| `get_new_cert_from_record_table` | `get_new_cert_from_record_table` | `rpci/drivers/cert_renew_action.go` | ✅ Done — ⚠️ condition formula bug |
| `suspend_for_20_minutes__start/end` | `suspend_for_minutes__start/end` | `rpci/drivers/local_task_action.go` | ✅ Done |
| `check_if_need_import_pk` | `check_if_need_import_pk` | `rpci/drivers/cert_renew_action.go` | ✅ Done |
| `get_info_before_import_pk` | `get_info_before_import_pk` | `rpci/drivers/cert_renew_action.go` | ✅ Done |
| `import_pk__trigger/collect` | `import_pk__trigger/collect` | `rpci/drivers/ansible_action.go` | ✅ Done |
| `import_cert__trigger/collect` | `import_cert__trigger/collect` | `rpci/drivers/ansible_action.go` | ✅ Done |
| `save_config__trigger/collect` | `save_config__trigger/collect` | `rpci/drivers/ansible_action.go` | ✅ Done |
| `record_after_cert_imported` | `record_after_cert_imported` | `rpci/drivers/cert_renew_action.go` | ✅ Done |
| `retrieve_infos_for_activation_cert__trigger/collect` | `retrieve_infos_for_activation_cert__trigger/collect` | `rpci/drivers/ansible_action.go` | ✅ Done |
| `create_cr_ticket_in_snow_for_activation_cert` | `create_cr_ticket_in_snow_for_activation_cert` | `rpci/drivers/snow_action.go` | ✅ Done |
| `get_transaction_id_in_snow_for_activation_cert` | `collect_result_by_task_id` | `rpci/drivers/snow_action.go` | ✅ Done |
| `send_request_to_get_CR_number_in_snow` | `get_cr_number_in_snow` | `rpci/drivers/snow_action.go` | ✅ Done |
| `get_cr_number_in_snow_for_activation_cert` | `collect_result_by_task_id` | `rpci/drivers/snow_action.go` | ✅ Done |
| `check_MMI` | `check_if_MMI_allowed` | `rpci/drivers/snow_action.go` | ✅ Done |
| `get_MMI` | `collect_result_by_task_id` | `rpci/drivers/snow_action.go` | ✅ Done |
| `start_to_wait_10_minutes` | `suspend_for_minutes__start` | `rpci/drivers/local_task_action.go` | ✅ Done |
| `move_on_after_10_minutes` | `collect_result_by_task_id` | `rpci/drivers/snow_action.go` | ✅ Done |
| `change_cr_ticket_to_implementation_in_snow` | `change_cr_ticket_to_implementation_in_snow` | `rpci/drivers/snow_action.go` | ✅ Done |
| `check_if_cr_ticket_change_status_successfully` | `collect_result_by_task_id` | `rpci/drivers/snow_action.go` | ✅ Done |
| `activation_cert__trigger/collect` | `activation_cert__trigger/collect` | `rpci/drivers/ansible_action.go` | ✅ Done |
| `close_cr_ticket_in_snow_after_activation_failed` | `close_cr_ticket_in_snow_failed` | `rpci/drivers/snow_action.go` | ✅ Done |
| `check_if_closed_cr_ticket_failed_successfully` | `check_if_task_done_with_succeed` | `rpci/drivers/snow_action.go` | ✅ Done |
| `send_slack_notify` | `send_slack_notify` | `rpci/drivers/snow_action.go` | ✅ Done |
| `after_activation_save_config__trigger/collect` | `save_config__trigger/collect` | `rpci/drivers/ansible_action.go` | ✅ Done |
| `close_cr_ticket_in_snow_after_activation_successfully` | `close_cr_ticket_in_snow` | `rpci/drivers/snow_action.go` | ✅ Done |
| `check_if_closed_cr_ticket_successfully` | `check_if_task_done_with_succeed` | `rpci/drivers/snow_action.go` | ✅ Done |
| `record_after_cert_activated` | `record_after_cert_activated` | `rpci/drivers/cert_renew_action.go` | ✅ Done |
