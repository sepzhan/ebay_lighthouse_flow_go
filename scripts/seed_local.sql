-- seed_local.sql — event templates + REAL ZTO workflow templates for local testing.
-- Auto-loaded by Docker on first start.
-- Safe to re-run manually: INSERT IGNORE on event templates, REPLACE on workflow templates.

USE lighthouse_flow;

-- ── Event Templates ──────────────────────────────────────────────────────────

INSERT IGNORE INTO work_flow_eventtemplate
  (id, created_at, last_updated, name, data_schema, related_flow_templates,
   description, status, naming_template, identified_info_template)
VALUES
-- cert_renew
(1,
 NOW(), NOW(),
 'cert_renew',
 '{"properties":{"hostname":{"type":"string"},"cert_name":{"type":"string"},"partition":{"type":"string"},"expire_time":{"type":"string"}},"required_params":[]}',
 '["renew_cert_flow"]',
 'renew cert',
 'deployed',
 'certificate: /{{$Event.data["partition"]}}/{{$Event.data["cert_name"]}} renew',
 '{{$Event.data["hostname"]}}:/{{$Event.data["partition"]}}/{{$Event.data["cert_name"]}}'
),
-- zto_maintenance_meraki
(14,
 NOW(), NOW(),
 'zto_maintenance_meraki',
 '{"properties":{"region":{"type":"string"},"requester":{"type":"string"},"device_name":{"type":"list"},"device_type":{"type":"string"},"network_name":{"type":"list"},"maintenance_time":{"type":"int"},"business_justification":{"type":"string"},"zto_maintenance_record_id":{"type":"int"}}}',
 '["zto_maintenance_meraki"]',
 'zto maintenance meraki',
 'deployed',
 'zto maintenance: meraki',
 'zto maintenance meraki {{$Event.data["requester"]}} : {{$Event.data["zto_maintenance_record_id"]}}'
),
-- zto_maintenance_mist
(15,
 NOW(), NOW(),
 'zto_maintenance_mist',
 '{"properties":{"region":{"type":"string"},"requester":{"type":"string"},"device_name":{"type":"list"},"device_type":{"type":"string"},"network_name":{"type":"list"},"maintenance_time":{"type":"int"},"business_justification":{"type":"string"},"zto_maintenance_record_id":{"type":"int"}}}',
 '["zto_maintenance_mist"]',
 'zto maintenance mist',
 'deployed',
 'zto maintenance: mist',
 'zto maintenance mist {{$Event.data["requester"]}} : {{$Event.data["zto_maintenance_record_id"]}}'
);

-- ── Workflow Templates (REAL — full action chain) ────────────────────────────
-- DELETE first so re-runs get the latest version.

DELETE FROM work_flow_workflowtemplate WHERE name IN ('zto_maintenance_meraki', 'zto_maintenance_mist', 'renew_cert_flow');

-- ── renew_cert_flow (stub — cert flow not being tested here) ─────────────────
INSERT INTO work_flow_workflowtemplate
  (name, nodes, stage_nodes_relations, connections, first_node_name,
   invoke_by, status, version, is_enable, hidden_inputs_and_outputs, created_at, last_updated)
VALUES (
  'renew_cert_flow',
  '{"stub":{"action":"stub","input_schema":{},"output_schema":{}}}',
  '[]',
  '{"stub":{"input_expressions":{},"condition_branches":[{"condition":"","next":"GOOD_END","description":"always"}]}}',
  'stub',
  'event', 'deployed', 1, 1, '[]',
  NOW(), NOW()
);

-- ── zto_maintenance_meraki ────────────────────────────────────────────────────
-- Flow: update_record → gen_inputs → trigger_n8n_pre → collect_n8n_pre
--       → sleep_plan_end → trigger_n8n_post → collect_n8n_post
--       → [if slack_details] gen_slack_blocks → send_slack → BAD_END
--       → [else] GOOD_END
--
-- Note on escaping: within this single-quoted SQL string,
--   \\\" → \" (stored in DB) → " (after JSON decode in Go)
-- So {{$Event.data[\\\"key\\\"]}} becomes {{$Event.data["key"]}} in Go.

INSERT INTO work_flow_workflowtemplate
  (name, nodes, stage_nodes_relations, connections, first_node_name,
   invoke_by, status, version, is_enable, hidden_inputs_and_outputs, created_at, last_updated)
VALUES (
  'zto_maintenance_meraki',

  -- nodes --
  '{"update_record":{"action":"update_zto_maintenance_record_for_meraki","input_schema":{},"output_schema":{}},"gen_inputs":{"action":"zto_maintenance_generate_general_n8n_flow_inputs","input_schema":{},"output_schema":{}},"trigger_n8n_pre":{"action":"trigger_n8n_flow_general","input_schema":{},"output_schema":{}},"collect_n8n_pre":{"action":"collect_n8n_result","input_schema":{},"output_schema":{}},"sleep_plan_end":{"action":"sleep_until_at_plan_end_time","input_schema":{},"output_schema":{}},"trigger_n8n_post":{"action":"trigger_n8n_flow_general","input_schema":{},"output_schema":{}},"collect_n8n_post":{"action":"collect_n8n_result","input_schema":{},"output_schema":{}},"gen_slack_blocks":{"action":"generate_slack_blocks_for_meraki","input_schema":{},"output_schema":{}},"send_slack":{"action":"send_slack_notify_for_general","input_schema":{},"output_schema":{}}}',

  '[]',

  -- connections --
  '{"update_record":{"input_expressions":{"zto_maintenance_record_id":"{{$Event.data[\\\"zto_maintenance_record_id\\\"]}}"},"condition_branches":[{"condition":"","next":"gen_inputs","description":"always"}]},"gen_inputs":{"input_expressions":{"network_name":"{{$Event.data[\\\"network_name\\\"]}}","region":"{{$Event.data[\\\"region\\\"]}}","requester":"{{$Event.data[\\\"requester\\\"]}}","device_type":"{{$Event.data[\\\"device_type\\\"]}}","device_name":"{{$Event.data[\\\"device_name\\\"]}}","business_justification":"{{$Event.data[\\\"business_justification\\\"]}}","maintenance_time":"{{$Event.data[\\\"maintenance_time\\\"]}}"},"condition_branches":[{"condition":"","next":"trigger_n8n_pre","description":"always"}]},"trigger_n8n_pre":{"input_expressions":{"general_inputs":"{{$Node[\\\"gen_inputs\\\"].output.general_inputs}}"},"condition_branches":[{"condition":"","next":"collect_n8n_pre","description":"always"}]},"collect_n8n_pre":{"input_expressions":{"task_id":"{{$Node[\\\"trigger_n8n_pre\\\"].output.task_id}}"},"condition_branches":[{"condition":"","next":"sleep_plan_end","description":"always"}]},"sleep_plan_end":{"input_expressions":{"zto_maintenance_record_id":"{{$Event.data[\\\"zto_maintenance_record_id\\\"]}}"},"condition_branches":[{"condition":"","next":"trigger_n8n_post","description":"always"}]},"trigger_n8n_post":{"input_expressions":{"general_inputs":"{{$Node[\\\"gen_inputs\\\"].output.general_inputs}}"},"condition_branches":[{"condition":"","next":"collect_n8n_post","description":"always"}]},"collect_n8n_post":{"input_expressions":{"task_id":"{{$Node[\\\"trigger_n8n_post\\\"].output.task_id}}"},"condition_branches":[{"condition":"{{$Node[\\\"collect_n8n_post\\\"].output.slack_details}}","next":"gen_slack_blocks","description":"devices failed"},{"condition":"","next":"GOOD_END","description":"all devices healthy"}]},"gen_slack_blocks":{"input_expressions":{"slack_details":"{{$Node[\\\"collect_n8n_post\\\"].output.slack_details}}"},"condition_branches":[{"condition":"","next":"send_slack","description":"always"}]},"send_slack":{"input_expressions":{"blocks":"{{$Node[\\\"gen_slack_blocks\\\"].output.blocks}}"},"condition_branches":[{"condition":"","next":"BAD_END","description":"always"}]}}',

  'update_record',
  'event', 'deployed', 1, 1, '[]',
  NOW(), NOW()
);

-- ── zto_maintenance_mist ──────────────────────────────────────────────────────
-- Flow: update_record → gen_inputs → trigger_n8n_pre → collect_n8n_pre
--       → sleep_plan_end → trigger_n8n_post → collect_n8n_post
--       → check_devices (diff pre vs post AP state)
--       → [if slack_details] gen_slack_blocks → send_slack → BAD_END
--       → [else] GOOD_END

INSERT INTO work_flow_workflowtemplate
  (name, nodes, stage_nodes_relations, connections, first_node_name,
   invoke_by, status, version, is_enable, hidden_inputs_and_outputs, created_at, last_updated)
VALUES (
  'zto_maintenance_mist',

  -- nodes --
  '{"update_record":{"action":"update_zto_maintenance_record_for_mist","input_schema":{},"output_schema":{}},"gen_inputs":{"action":"zto_maintenance_generate_general_n8n_flow_inputs","input_schema":{},"output_schema":{}},"trigger_n8n_pre":{"action":"trigger_n8n_flow_general","input_schema":{},"output_schema":{}},"collect_n8n_pre":{"action":"collect_n8n_result","input_schema":{},"output_schema":{}},"sleep_plan_end":{"action":"sleep_until_at_plan_end_time","input_schema":{},"output_schema":{}},"trigger_n8n_post":{"action":"trigger_n8n_flow_general","input_schema":{},"output_schema":{}},"collect_n8n_post":{"action":"collect_n8n_result","input_schema":{},"output_schema":{}},"check_devices":{"action":"check_disconnected_device_for_mist","input_schema":{},"output_schema":{}},"gen_slack_blocks":{"action":"generate_slack_blocks_for_mist","input_schema":{},"output_schema":{}},"send_slack":{"action":"send_slack_notify_for_general","input_schema":{},"output_schema":{}}}',

  '[]',

  -- connections --
  '{"update_record":{"input_expressions":{"zto_maintenance_record_id":"{{$Event.data[\\\"zto_maintenance_record_id\\\"]}}"},"condition_branches":[{"condition":"","next":"gen_inputs","description":"always"}]},"gen_inputs":{"input_expressions":{"network_name":"{{$Event.data[\\\"network_name\\\"]}}","region":"{{$Event.data[\\\"region\\\"]}}","requester":"{{$Event.data[\\\"requester\\\"]}}","device_type":"{{$Event.data[\\\"device_type\\\"]}}","device_name":"{{$Event.data[\\\"device_name\\\"]}}","business_justification":"{{$Event.data[\\\"business_justification\\\"]}}","maintenance_time":"{{$Event.data[\\\"maintenance_time\\\"]}}"},"condition_branches":[{"condition":"","next":"trigger_n8n_pre","description":"always"}]},"trigger_n8n_pre":{"input_expressions":{"general_inputs":"{{$Node[\\\"gen_inputs\\\"].output.general_inputs}}"},"condition_branches":[{"condition":"","next":"collect_n8n_pre","description":"always"}]},"collect_n8n_pre":{"input_expressions":{"task_id":"{{$Node[\\\"trigger_n8n_pre\\\"].output.task_id}}"},"condition_branches":[{"condition":"","next":"sleep_plan_end","description":"always"}]},"sleep_plan_end":{"input_expressions":{"zto_maintenance_record_id":"{{$Event.data[\\\"zto_maintenance_record_id\\\"]}}"},"condition_branches":[{"condition":"","next":"trigger_n8n_post","description":"always"}]},"trigger_n8n_post":{"input_expressions":{"general_inputs":"{{$Node[\\\"gen_inputs\\\"].output.general_inputs}}"},"condition_branches":[{"condition":"","next":"collect_n8n_post","description":"always"}]},"collect_n8n_post":{"input_expressions":{"task_id":"{{$Node[\\\"trigger_n8n_post\\\"].output.task_id}}"},"condition_branches":[{"condition":"","next":"check_devices","description":"always"}]},"check_devices":{"input_expressions":{"defore_maintain_result":"{{$Node[\\\"collect_n8n_pre\\\"].output.result}}","after_maintain_result":"{{$Node[\\\"collect_n8n_post\\\"].output.result}}"},"condition_branches":[{"condition":"{{$Node[\\\"check_devices\\\"].output.slack_details}}","next":"gen_slack_blocks","description":"APs disconnected"},{"condition":"","next":"GOOD_END","description":"all APs healthy"}]},"gen_slack_blocks":{"input_expressions":{"slack_details":"{{$Node[\\\"check_devices\\\"].output.slack_details}}","business_justification":"{{$Event.data[\\\"business_justification\\\"]}}"},"condition_branches":[{"condition":"","next":"send_slack","description":"always"}]},"send_slack":{"input_expressions":{"blocks":"{{$Node[\\\"gen_slack_blocks\\\"].output.blocks}}"},"condition_branches":[{"condition":"","next":"BAD_END","description":"always"}]}}',

  'update_record',
  'event', 'deployed', 1, 1, '[]',
  NOW(), NOW()
);

-- ── Verify ───────────────────────────────────────────────────────────────────
SELECT CONCAT('event_templates: ', COUNT(*)) AS info FROM work_flow_eventtemplate;
SELECT CONCAT('workflow_templates: ', COUNT(*)) AS info FROM work_flow_workflowtemplate;
SELECT name, status, is_enable, first_node_name FROM work_flow_workflowtemplate;
