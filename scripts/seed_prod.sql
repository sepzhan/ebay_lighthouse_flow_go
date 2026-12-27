-- seed_prod.sql — first-time ZTO maintenance setup on the production DB.
--
-- Run against prod MySQL BEFORE deploying the Go app:
--   mysql -h 10.248.65.22 -u lighthouse_flow_user -p lighthouse_flow < scripts/seed_prod.sql
--
-- Safe to re-run:
--   - CREATE TABLE IF NOT EXISTS: no-op if table exists
--   - Procedure-based index creation: no-op if index exists (MySQL 5.7 compatible)
--   - INSERT IGNORE: skips row if name already exists (unique key)
--   - DELETE + INSERT on workflow templates: idempotent update to Go versions
--
-- IMPORTANT: Run this AFTER stopping the Python Celery Beat task
--            trigger_event_to_mq_for_zto_maintenance, to prevent double-firing.

USE lighthouse_flow;

-- ── Migration: gap-lock index on work_flow_event ──────────────────────────────
-- CREATE INDEX IF NOT EXISTS is MySQL 8.0+; use a procedure for 5.7 compatibility.

DROP PROCEDURE IF EXISTS _add_idx_event_name_info;
DELIMITER //
CREATE PROCEDURE _add_idx_event_name_info()
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM information_schema.statistics
    WHERE table_schema = DATABASE()
      AND table_name   = 'work_flow_event'
      AND index_name   = 'idx_event_name_info'
  ) THEN
    CREATE INDEX idx_event_name_info ON work_flow_event (name, identified_info);
  END IF;
END //
DELIMITER ;
CALL _add_idx_event_name_info();
DROP PROCEDURE IF EXISTS _add_idx_event_name_info;

-- ── Migration: Slack notification tables ──────────────────────────────────────

CREATE TABLE IF NOT EXISTS slack_notification (
    id            INT          NOT NULL AUTO_INCREMENT,
    workflow_id   BIGINT       NOT NULL,
    workflow_name VARCHAR(128) NOT NULL,
    channel_id    VARCHAR(64)  NOT NULL,
    thread_ts     VARCHAR(64)  NOT NULL,
    status        VARCHAR(32)  NOT NULL DEFAULT 'running',
    created_at    DATETIME     NOT NULL DEFAULT NOW(),
    last_updated  DATETIME     NOT NULL DEFAULT NOW() ON UPDATE NOW(),
    PRIMARY KEY (id),
    UNIQUE KEY uq_workflow_id (workflow_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS slack_notification_step (
    id            INT          NOT NULL AUTO_INCREMENT,
    workflow_id   BIGINT       NOT NULL,
    node_index    INT          NOT NULL,
    node_name     VARCHAR(128) NOT NULL,
    action        VARCHAR(128) NOT NULL,
    status        VARCHAR(32)  NOT NULL,
    message_ts    VARCHAR(64)  NOT NULL,
    created_at    DATETIME     NOT NULL DEFAULT NOW(),
    PRIMARY KEY (id),
    KEY idx_workflow_id (workflow_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- ── Event Templates ───────────────────────────────────────────────────────────

INSERT IGNORE INTO work_flow_eventtemplate
  (created_at, last_updated, name, data_schema, related_flow_templates,
   description, status, naming_template, identified_info_template)
VALUES
(
 NOW(), NOW(),
 'zto_maintenance_meraki',
 '{"properties":{"region":{"type":"string"},"requester":{"type":"string"},"device_name":{"type":"list"},"device_type":{"type":"string"},"network_name":{"type":"list"},"maintenance_time":{"type":"int"},"business_justification":{"type":"string"},"zto_maintenance_record_id":{"type":"int"}}}',
 '["zto_maintenance_meraki"]',
 'zto maintenance meraki',
 'deployed',
 'zto maintenance: meraki',
 'zto maintenance meraki {{$Event.data["requester"]}} : {{$Event.data["zto_maintenance_record_id"]}}'
),
(
 NOW(), NOW(),
 'zto_maintenance_mist',
 '{"properties":{"region":{"type":"string"},"requester":{"type":"string"},"device_name":{"type":"list"},"device_type":{"type":"string"},"network_name":{"type":"list"},"maintenance_time":{"type":"int"},"business_justification":{"type":"string"},"zto_maintenance_record_id":{"type":"int"}}}',
 '["zto_maintenance_mist"]',
 'zto maintenance mist',
 'deployed',
 'zto maintenance: mist',
 'zto maintenance mist {{$Event.data["requester"]}} : {{$Event.data["zto_maintenance_record_id"]}}'
);

-- ── Workflow Templates (Go versions — full action chain) ──────────────────────
-- DELETE + INSERT replaces any existing Python-style workflow with the Go one.

DELETE FROM work_flow_workflowtemplate WHERE name IN ('zto_maintenance_meraki', 'zto_maintenance_mist');

-- ── zto_maintenance_meraki ────────────────────────────────────────────────────

INSERT INTO work_flow_workflowtemplate
  (name, nodes, stage_nodes_relations, connections, first_node_name,
   invoke_by, status, version, is_enable, hidden_inputs_and_outputs, created_at, last_updated)
VALUES (
  'zto_maintenance_meraki',

  -- nodes --
  '{"update_zto_maintenance_record_for_meraki":{"action":"update_zto_maintenance_record_for_meraki","input_schema":{},"output_schema":{}},"zto_maintenance_generate_general_n8n_flow_inputs":{"action":"zto_maintenance_generate_general_n8n_flow_inputs","input_schema":{},"output_schema":{}},"trigger_n8n_update_networks_and_devices_tag_to_maintain":{"action":"trigger_n8n_flow_general","input_schema":{},"output_schema":{}},"collect_n8n_update_networks_and_devices_tag_to_maintain":{"action":"collect_n8n_result","input_schema":{},"output_schema":{}},"sleep_until_at_plan_end_time":{"action":"sleep_until_at_plan_end_time","input_schema":{},"output_schema":{}},"trigger_n8n_update_networks_and_devices_tag_to_prod_and_liveness_check":{"action":"trigger_n8n_flow_general","input_schema":{},"output_schema":{}},"collect_n8n_update_networks_and_devices_tag_to_prod_and_liveness_check":{"action":"collect_n8n_result","input_schema":{},"output_schema":{}},"generate_slack_blocks_for_meraki":{"action":"generate_slack_blocks_for_meraki","input_schema":{},"output_schema":{}},"send_slack_notify_for_general":{"action":"send_slack_notify_for_general","input_schema":{},"output_schema":{}}}',

  '[]',

  -- connections (\" inside template expressions is escaped as \\" so MySQL stores valid JSON) --
  '{"update_zto_maintenance_record_for_meraki":{"input_expressions":{"zto_maintenance_record_id":"{{$Event.data[\\"zto_maintenance_record_id\\"]}}"},"condition_branches":[{"condition":"","next":"zto_maintenance_generate_general_n8n_flow_inputs","description":"always"}]},"zto_maintenance_generate_general_n8n_flow_inputs":{"input_expressions":{"network_name":"{{$Event.data[\\"network_name\\"]}}","region":"{{$Event.data[\\"region\\"]}}","requester":"{{$Event.data[\\"requester\\"]}}","device_type":"{{$Event.data[\\"device_type\\"]}}","device_name":"{{$Event.data[\\"device_name\\"]}}","business_justification":"{{$Event.data[\\"business_justification\\"]}}","maintenance_time":"{{$Event.data[\\"maintenance_time\\"]}}"},"condition_branches":[{"condition":"","next":"trigger_n8n_update_networks_and_devices_tag_to_maintain","description":"always"}]},"trigger_n8n_update_networks_and_devices_tag_to_maintain":{"input_expressions":{"task_name":"update_networks_and_devices_tag_to_maintain","inputs":"{{$Node[\\"zto_maintenance_generate_general_n8n_flow_inputs\\"].output.general_inputs}}"},"condition_branches":[{"condition":"","next":"collect_n8n_update_networks_and_devices_tag_to_maintain","description":"always"}]},"collect_n8n_update_networks_and_devices_tag_to_maintain":{"input_expressions":{"task_id":"{{$Node[\\"trigger_n8n_update_networks_and_devices_tag_to_maintain\\"].output.task_id}}"},"condition_branches":[{"condition":"","next":"sleep_until_at_plan_end_time","description":"always"}]},"sleep_until_at_plan_end_time":{"input_expressions":{"zto_maintenance_record_id":"{{$Event.data[\\"zto_maintenance_record_id\\"]}}"},"condition_branches":[{"condition":"","next":"trigger_n8n_update_networks_and_devices_tag_to_prod_and_liveness_check","description":"always"}]},"trigger_n8n_update_networks_and_devices_tag_to_prod_and_liveness_check":{"input_expressions":{"task_name":"update_networks_and_devices_tag_to_prod_and_liveness_check","inputs":"{{$Node[\\"zto_maintenance_generate_general_n8n_flow_inputs\\"].output.general_inputs}}"},"condition_branches":[{"condition":"","next":"collect_n8n_update_networks_and_devices_tag_to_prod_and_liveness_check","description":"always"}]},"collect_n8n_update_networks_and_devices_tag_to_prod_and_liveness_check":{"input_expressions":{"task_id":"{{$Node[\\"trigger_n8n_update_networks_and_devices_tag_to_prod_and_liveness_check\\"].output.task_id}}"},"condition_branches":[{"condition":"{{$Node[\\"collect_n8n_update_networks_and_devices_tag_to_prod_and_liveness_check\\"].output.slack_details}}","next":"generate_slack_blocks_for_meraki","description":"devices failed"},{"condition":"","next":"GOOD_END","description":"all devices healthy"}]},"generate_slack_blocks_for_meraki":{"input_expressions":{"slack_details":"{{$Node[\\"collect_n8n_update_networks_and_devices_tag_to_prod_and_liveness_check\\"].output.slack_details}}"},"condition_branches":[{"condition":"","next":"send_slack_notify_for_general","description":"always"}]},"send_slack_notify_for_general":{"input_expressions":{"blocks":"{{$Node[\\"generate_slack_blocks_for_meraki\\"].output.blocks}}"},"condition_branches":[{"condition":"","next":"BAD_END","description":"always"}]}}',

  'update_zto_maintenance_record_for_meraki',
  'event', 'deployed', 1, 1, '[]',
  NOW(), NOW()
);

-- ── zto_maintenance_mist ──────────────────────────────────────────────────────

INSERT INTO work_flow_workflowtemplate
  (name, nodes, stage_nodes_relations, connections, first_node_name,
   invoke_by, status, version, is_enable, hidden_inputs_and_outputs, created_at, last_updated)
VALUES (
  'zto_maintenance_mist',

  -- nodes --
  '{"update_zto_maintenance_record_for_mist":{"action":"update_zto_maintenance_record_for_mist","input_schema":{},"output_schema":{}},"zto_maintenance_generate_general_n8n_flow_inputs":{"action":"zto_maintenance_generate_general_n8n_flow_inputs","input_schema":{},"output_schema":{}},"trigger_n8n_add_site_or_site_group_to_suppressed_alarms":{"action":"trigger_n8n_flow_general","input_schema":{},"output_schema":{}},"collect_n8n_add_site_or_site_group_to_suppressed_alarms":{"action":"collect_n8n_result","input_schema":{},"output_schema":{}},"sleep_until_at_plan_end_time":{"action":"sleep_until_at_plan_end_time","input_schema":{},"output_schema":{}},"trigger_n8n_remove_site_or_site_group_to_suppressed_alarms_and_liveness_check":{"action":"trigger_n8n_flow_general","input_schema":{},"output_schema":{}},"collect_n8n_remove_site_or_site_group_to_suppressed_alarms_and_liveness_check":{"action":"collect_n8n_result","input_schema":{},"output_schema":{}},"check_disconnected_device_for_mist":{"action":"check_disconnected_device_for_mist","input_schema":{},"output_schema":{}},"generate_slack_blocks_for_mist":{"action":"generate_slack_blocks_for_mist","input_schema":{},"output_schema":{}},"send_slack_notify_for_general":{"action":"send_slack_notify_for_general","input_schema":{},"output_schema":{}}}',

  '[]',

  -- connections --
  '{"update_zto_maintenance_record_for_mist":{"input_expressions":{"zto_maintenance_record_id":"{{$Event.data[\\"zto_maintenance_record_id\\"]}}"},"condition_branches":[{"condition":"","next":"zto_maintenance_generate_general_n8n_flow_inputs","description":"always"}]},"zto_maintenance_generate_general_n8n_flow_inputs":{"input_expressions":{"network_name":"{{$Event.data[\\"network_name\\"]}}","region":"{{$Event.data[\\"region\\"]}}","requester":"{{$Event.data[\\"requester\\"]}}","device_type":"{{$Event.data[\\"device_type\\"]}}","device_name":"{{$Event.data[\\"device_name\\"]}}","business_justification":"{{$Event.data[\\"business_justification\\"]}}","maintenance_time":"{{$Event.data[\\"maintenance_time\\"]}}"},"condition_branches":[{"condition":"","next":"trigger_n8n_add_site_or_site_group_to_suppressed_alarms","description":"always"}]},"trigger_n8n_add_site_or_site_group_to_suppressed_alarms":{"input_expressions":{"task_name":"add_site_or_site_group_to_suppressed_alarms","inputs":"{{$Node[\\"zto_maintenance_generate_general_n8n_flow_inputs\\"].output.general_inputs}}"},"condition_branches":[{"condition":"","next":"collect_n8n_add_site_or_site_group_to_suppressed_alarms","description":"always"}]},"collect_n8n_add_site_or_site_group_to_suppressed_alarms":{"input_expressions":{"task_id":"{{$Node[\\"trigger_n8n_add_site_or_site_group_to_suppressed_alarms\\"].output.task_id}}"},"condition_branches":[{"condition":"","next":"sleep_until_at_plan_end_time","description":"always"}]},"sleep_until_at_plan_end_time":{"input_expressions":{"zto_maintenance_record_id":"{{$Event.data[\\"zto_maintenance_record_id\\"]}}"},"condition_branches":[{"condition":"","next":"trigger_n8n_remove_site_or_site_group_to_suppressed_alarms_and_liveness_check","description":"always"}]},"trigger_n8n_remove_site_or_site_group_to_suppressed_alarms_and_liveness_check":{"input_expressions":{"task_name":"remove_site_or_site_group_to_suppressed_alarms_and_liveness_check","inputs":"{{$Node[\\"zto_maintenance_generate_general_n8n_flow_inputs\\"].output.general_inputs}}"},"condition_branches":[{"condition":"","next":"collect_n8n_remove_site_or_site_group_to_suppressed_alarms_and_liveness_check","description":"always"}]},"collect_n8n_remove_site_or_site_group_to_suppressed_alarms_and_liveness_check":{"input_expressions":{"task_id":"{{$Node[\\"trigger_n8n_remove_site_or_site_group_to_suppressed_alarms_and_liveness_check\\"].output.task_id}}"},"condition_branches":[{"condition":"","next":"check_disconnected_device_for_mist","description":"always"}]},"check_disconnected_device_for_mist":{"input_expressions":{"defore_maintain_result":"{{$Node[\\"collect_n8n_add_site_or_site_group_to_suppressed_alarms\\"].output.result}}","after_maintain_result":"{{$Node[\\"collect_n8n_remove_site_or_site_group_to_suppressed_alarms_and_liveness_check\\"].output.result}}"},"condition_branches":[{"condition":"{{$Node[\\"check_disconnected_device_for_mist\\"].output.slack_details}}","next":"generate_slack_blocks_for_mist","description":"APs disconnected"},{"condition":"","next":"GOOD_END","description":"all APs healthy"}]},"generate_slack_blocks_for_mist":{"input_expressions":{"slack_details":"{{$Node[\\"check_disconnected_device_for_mist\\"].output.slack_details}}","business_justification":"{{$Event.data[\\"business_justification\\"]}}"},"condition_branches":[{"condition":"","next":"send_slack_notify_for_general","description":"always"}]},"send_slack_notify_for_general":{"input_expressions":{"blocks":"{{$Node[\\"generate_slack_blocks_for_mist\\"].output.blocks}}"},"condition_branches":[{"condition":"","next":"BAD_END","description":"always"}]}}',

  'update_zto_maintenance_record_for_mist',
  'event', 'deployed', 1, 1, '[]',
  NOW(), NOW()
);

-- ── Verify ────────────────────────────────────────────────────────────────────
SELECT CONCAT('event_templates zto_maintenance_meraki: ', COUNT(*)) AS info
FROM work_flow_eventtemplate WHERE name = 'zto_maintenance_meraki';

SELECT CONCAT('event_templates zto_maintenance_mist: ', COUNT(*)) AS info
FROM work_flow_eventtemplate WHERE name = 'zto_maintenance_mist';

SELECT name, status, is_enable, first_node_name FROM work_flow_workflowtemplate
WHERE name IN ('zto_maintenance_meraki', 'zto_maintenance_mist');

SELECT CONCAT('slack_notification table: ', COUNT(*)) AS info FROM slack_notification;
