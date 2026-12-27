-- migration_slack_thread.sql
-- Redesigns slack_notification for general workflow thread tracking
-- and adds slack_notification_step for per-node audit trail.
-- Safe to re-run: drops and recreates both tables (neither is in production yet).

USE lighthouse_flow;

-- ── Parent table: one row per workflow ────────────────────────────────────────
-- Stores the Slack parent message ts so all node steps can be posted as thread
-- replies and the parent can be updated when the workflow reaches a terminal state.

DROP TABLE IF EXISTS slack_notification_step;
DROP TABLE IF EXISTS slack_notification;

CREATE TABLE slack_notification (
    id            INT          NOT NULL AUTO_INCREMENT,
    workflow_id   BIGINT       NOT NULL,
    workflow_name VARCHAR(128) NOT NULL,   -- template name, for readability
    channel_id    VARCHAR(64)  NOT NULL,
    thread_ts     VARCHAR(64)  NOT NULL,   -- parent message ts (used for threading + chat.update)
    status        VARCHAR(32)  NOT NULL DEFAULT 'running',
    created_at    DATETIME     NOT NULL DEFAULT NOW(),
    last_updated  DATETIME     NOT NULL DEFAULT NOW() ON UPDATE NOW(),
    PRIMARY KEY (id),
    UNIQUE KEY uq_workflow_id (workflow_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- ── Child table: one row per node execution ───────────────────────────────────
-- Provides a DB-level audit trail for every step posted as a thread reply.
-- message_ts is the Slack ts of the thread reply (reserved for future updates).

CREATE TABLE slack_notification_step (
    id            INT          NOT NULL AUTO_INCREMENT,
    workflow_id   BIGINT       NOT NULL,
    node_index    INT          NOT NULL,
    node_name     VARCHAR(128) NOT NULL,
    action        VARCHAR(128) NOT NULL,
    status        VARCHAR(32)  NOT NULL,   -- "done" or "error"
    message_ts    VARCHAR(64)  NOT NULL,   -- ts of this thread reply
    created_at    DATETIME     NOT NULL DEFAULT NOW(),
    PRIMARY KEY (id),
    KEY idx_workflow_id (workflow_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
