-- migration_20260706_multipod.sql — run once on existing databases before deploying multi-pod setup.
--
-- Adds an index on (name, identified_info) to work_flow_event so that
-- SELECT ... FOR UPDATE in CreateOrAggregateEvent can acquire a precise gap lock
-- instead of a table-level lock. Without this index MySQL scans the full table
-- and locks everything, serialising all event creation unnecessarily.
--
-- Does NOT add a UNIQUE KEY: the same (name, identified_info) pair is intentionally
-- reused across time for repeated operations (e.g. cert_renew for the same cert).

USE lighthouse_flow;

ALTER TABLE work_flow_event
    ADD KEY idx_event_name_info (name, identified_info);
