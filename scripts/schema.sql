-- schema.sql — lighthouse_flow local dev schema
-- Auto-loaded by Docker on first start via /docker-entrypoint-initdb.d/

CREATE DATABASE IF NOT EXISTS lighthouse_flow;
USE lighthouse_flow;

-- ── Event Template ──────────────────────────────────────────────────────────
CREATE TABLE IF NOT EXISTS work_flow_eventtemplate (
    id                      BIGINT AUTO_INCREMENT PRIMARY KEY,
    name                    VARCHAR(255) NOT NULL,
    data_schema             LONGTEXT     NOT NULL DEFAULT '{}',
    related_flow_templates  TEXT         NOT NULL DEFAULT '[]',
    description             TEXT,
    status                  VARCHAR(50)  NOT NULL DEFAULT 'saved',
    naming_template         TEXT,
    identified_info_template TEXT,
    created_at              DATETIME(6),
    last_updated            DATETIME(6),
    UNIQUE KEY uq_et_name (name)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- ── Event ───────────────────────────────────────────────────────────────────
CREATE TABLE IF NOT EXISTS work_flow_event (
    id              BIGINT AUTO_INCREMENT PRIMARY KEY,
    name            VARCHAR(255) NOT NULL DEFAULT '',
    identified_info VARCHAR(512),
    validated_data  LONGTEXT,
    event_type      VARCHAR(100) NOT NULL DEFAULT '',
    created_at      DATETIME(6),
    last_updated    DATETIME(6),
    KEY idx_event_type (event_type),
    KEY idx_event_name_info (name, identified_info)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- ── Workflow Template ────────────────────────────────────────────────────────
CREATE TABLE IF NOT EXISTS work_flow_workflowtemplate (
    id                      BIGINT AUTO_INCREMENT PRIMARY KEY,
    name                    VARCHAR(255) NOT NULL,
    nodes                   LONGTEXT     NOT NULL DEFAULT '{}',
    stage_nodes_relations   LONGTEXT     NOT NULL DEFAULT '[]',
    connections             LONGTEXT     NOT NULL DEFAULT '{}',
    first_node_name         VARCHAR(255) NOT NULL DEFAULT '',
    invoke_by               VARCHAR(100) NOT NULL DEFAULT 'event',
    status                  VARCHAR(50)  NOT NULL DEFAULT 'saved',
    version                 INT          NOT NULL DEFAULT 1,
    is_enable               TINYINT(1)  NOT NULL DEFAULT 1,
    hidden_inputs_and_outputs LONGTEXT   NOT NULL DEFAULT '[]',
    created_at              DATETIME(6),
    last_updated            DATETIME(6),
    UNIQUE KEY uq_wt_name (name)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- ── Workflow ─────────────────────────────────────────────────────────────────
CREATE TABLE IF NOT EXISTS work_flow_workflow (
    id              BIGINT AUTO_INCREMENT PRIMARY KEY,
    status          VARCHAR(50)  NOT NULL DEFAULT 'READY',
    chains          LONGTEXT     NOT NULL DEFAULT '[]',
    stop            TINYINT(1)  NOT NULL DEFAULT 0,
    event_id        BIGINT       NOT NULL,
    flow_template_id BIGINT      NOT NULL,
    duration        BIGINT       NOT NULL DEFAULT 0,
    exit_info       TEXT         NOT NULL DEFAULT '',
    created_at      DATETIME(6),
    last_updated    DATETIME(6),
    KEY idx_wf_status (status),
    KEY idx_wf_event_id (event_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- ── Node (action catalogue) ──────────────────────────────────────────────────
CREATE TABLE IF NOT EXISTS work_flow_node (
    id            BIGINT AUTO_INCREMENT PRIMARY KEY,
    action        VARCHAR(255) NOT NULL,
    input_schema  LONGTEXT     NOT NULL DEFAULT '{}',
    output_schema LONGTEXT     NOT NULL DEFAULT '{}',
    created_at    DATETIME(6),
    last_updated  DATETIME(6)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- ── Node Operation (approval queue) ─────────────────────────────────────────
CREATE TABLE IF NOT EXISTS work_flow_nodeoperation (
    id             BIGINT AUTO_INCREMENT PRIMARY KEY,
    workflow_id    BIGINT       NOT NULL,
    node_index     INT          NOT NULL DEFAULT 0,
    operation      VARCHAR(100) NOT NULL DEFAULT '',
    operator       VARCHAR(255) NOT NULL DEFAULT '',
    status         VARCHAR(50)  NOT NULL DEFAULT 'pending',
    created_at     DATETIME(6),
    executed_at    DATETIME(6)  NULL,
    execution_info TEXT         NULL,
    KEY idx_no_workflow_id (workflow_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- ── ZTO Maintenance Record ────────────────────────────────────────────────────
CREATE TABLE IF NOT EXISTS zto_maintenance_ztomaintenancerecord (
    id                     BIGINT AUTO_INCREMENT PRIMARY KEY,
    network_name           LONGTEXT,
    region                 VARCHAR(100),
    plan_start_at          DATETIME(6),
    plan_end_at            DATETIME(6),
    device_type            VARCHAR(100) NOT NULL DEFAULT '',
    device_name            LONGTEXT,
    requester              VARCHAR(255),
    business_justification TEXT,
    is_canceled            TINYINT(1)  NOT NULL DEFAULT 0,
    mist_event_id          BIGINT       NULL,
    mist_workflow_id       BIGINT       NULL,
    meraki_event_id        BIGINT       NULL,
    meraki_workflow_id     BIGINT       NULL,
    created_at             DATETIME(6),
    last_updated           DATETIME(6),
    KEY idx_zto_plan_start (plan_start_at),
    KEY idx_zto_mist_event (mist_event_id),
    KEY idx_zto_meraki_event (meraki_event_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
