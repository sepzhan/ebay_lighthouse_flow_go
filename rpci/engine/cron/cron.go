package cron

// cron.go — time-based workflow triggers.
//
// ZTO maintenance plans are created by users via the CRUD API (with plan_start_at,
// plan_end_at set). This goroutine polls on the given interval and fires
// CreateOrAggregateEvent when plan_start_at <= NOW and the plan has not been
// triggered yet.
//
// The triggered-check is: mist_event_id IS NULL AND meraki_event_id IS NULL.
// Once the first workflow action (update_zto_maintenance_record_for_mist/meraki)
// runs, it writes those FKs back, and the plan is excluded from future polls.

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"time"

	"lighthouse-flow-go/rpci/config"
	"lighthouse-flow-go/rpci"
)

// RunZtoMaintenanceCron polls every interval for due maintenance plans and fires
// CreateOrAggregateEvent for each. Call in a goroutine: go RunZtoMaintenanceCron(ctx, server, db, interval)
func RunZtoMaintenanceCron(ctx context.Context, server *rpci.Server, db *sql.DB, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	log.Printf("cron: zto-maintenance cron started (interval=%s)", interval)
	for {
		select {
		case <-ticker.C:
			triggerDuePlans(ctx, server, db)
		case <-ctx.Done():
			log.Printf("cron: zto-maintenance cron stopped")
			return
		}
	}
}

// triggerDuePlans is called on each tick. It mirrors Python's
// trigger_event_to_mq_for_zto_maintenance Celery task.
//
// A per-tick advisory lock (zto_cron_leader) ensures only one pod runs the
// body on any given tick. All other pods call GET_LOCK and get 0 immediately,
// then return. If the leader pod crashes, MySQL releases the advisory lock when
// the connection drops, so the next pod wins leadership on the next tick.
func triggerDuePlans(ctx context.Context, server *rpci.Server, db *sql.DB) {
	conn, err := db.Conn(ctx)
	if err != nil {
		log.Printf("cron: failed to get DB conn for leader lock: %v", err)
		return
	}
	defer conn.Close()

	var acquired int
	if err := conn.QueryRowContext(ctx, "SELECT GET_LOCK('zto_cron_leader', 0)").Scan(&acquired); err != nil || acquired != 1 {
		return // another pod is handling this tick
	}
	defer conn.ExecContext(context.Background(), "SELECT RELEASE_LOCK('zto_cron_leader')") //nolint:errcheck

	plans, err := server.GetDueZtoMaintenanceRecords(ctx)
	if err != nil {
		log.Printf("cron: GetDueZtoMaintenanceRecords: %v", err)
		return
	}
	if len(plans) == 0 {
		return
	}
	log.Printf("cron: leader acquired — %d due maintenance plan(s) found", len(plans))

	for _, plan := range plans {
		triggerPlan(ctx, server, db, plan)
	}
}

// triggerPlan processes a single due maintenance plan under a per-plan advisory lock.
// The lock key "zto_plan_{id}" prevents two pods from triggering the same plan even
// if their cron ticks overlap (e.g. at startup or due to interval drift). The lock is
// released when the function returns; MySQL releases it automatically if the pod crashes.
func triggerPlan(ctx context.Context, server *rpci.Server, db *sql.DB, plan rpci.DueMaintenancePlan) {
	lockKey := fmt.Sprintf("zto_plan_%d", plan.ID)
	planConn, err := db.Conn(ctx)
	if err != nil {
		log.Printf("cron: plan %d: failed to get DB conn for plan lock: %v", plan.ID, err)
		return
	}
	defer planConn.Close()

	var ok int
	if err := planConn.QueryRowContext(ctx, "SELECT GET_LOCK(?, 0)", lockKey).Scan(&ok); err != nil || ok != 1 {
		return // another pod is processing this plan right now
	}
	defer planConn.ExecContext(context.Background(), "SELECT RELEASE_LOCK(?)", lockKey) //nolint:errcheck

	maintenanceTime := int(plan.PlanEndAt.Sub(plan.PlanStartAt).Seconds())
	baseData := map[string]any{
		"zto_maintenance_record_id": plan.ID,
		"requester":                 plan.Requester,
		"region":                    plan.Region,
		"device_type":               plan.DeviceType,
		"device_name":               plan.DeviceName,
		"business_justification":    plan.BusinessJustification,
		"maintenance_time":          maintenanceTime,
	}

	if isMerakiType(plan.DeviceType) {
		merakiData := copyWithNetworkName(baseData, plan.NetworkName)
		eventID, workflowID, err := server.CreateOrAggregateEvent(ctx, config.EventTypeZtoMaintenanceMeraki, merakiData)
		if err != nil {
			log.Printf("cron: CreateOrAggregateEvent meraki plan_id=%d: %v", plan.ID, err)
		} else if eventID > 0 {
			if err := server.SetZtoMaintenanceWorkflowAndEvent(ctx, plan.ID, workflowID, eventID, false); err != nil {
				log.Printf("cron: SetZtoMaintenanceWorkflowAndEvent meraki plan_id=%d: %v", plan.ID, err)
			}
		}
	}

	if isMistType(plan.DeviceType) {
		// Mirrors Python utils.py: SLC01-DC-Office1 and SLC01-DC-Office2 are both
		// represented as SLC01-DC-Office in Mist — deduplicate after normalizing.
		mistData := copyWithNetworkName(baseData, normalizeMistNetworkNames(plan.NetworkName))
		eventID, workflowID, err := server.CreateOrAggregateEvent(ctx, config.EventTypeZtoMaintenanceMist, mistData)
		if err != nil {
			log.Printf("cron: CreateOrAggregateEvent mist plan_id=%d: %v", plan.ID, err)
		} else if eventID > 0 {
			if err := server.SetZtoMaintenanceWorkflowAndEvent(ctx, plan.ID, workflowID, eventID, true); err != nil {
				log.Printf("cron: SetZtoMaintenanceWorkflowAndEvent mist plan_id=%d: %v", plan.ID, err)
			}
		}
	}
}

// normalizeMistNetworkNames replaces SLC01-DC-Office1 and SLC01-DC-Office2 with
// SLC01-DC-Office (Mist represents both sub-sites as one site), then deduplicates.
// Mirrors Python zto_maintenance/utils.py → trigger_event.
func normalizeMistNetworkNames(names []string) []string {
	seen := make(map[string]bool, len(names))
	result := make([]string, 0, len(names))
	for _, name := range names {
		if name == "SLC01-DC-Office1" || name == "SLC01-DC-Office2" {
			name = "SLC01-DC-Office"
		}
		if !seen[name] {
			seen[name] = true
			result = append(result, name)
		}
	}
	return result
}

// copyWithNetworkName returns a shallow copy of base with network_name set to names.
// Avoids mutating the shared baseData map between meraki and mist paths.
func copyWithNetworkName(base map[string]any, names []string) map[string]any {
	m := make(map[string]any, len(base)+1)
	for k, v := range base {
		m[k] = v
	}
	m["network_name"] = names
	return m
}

func isMerakiType(dt string) bool {
	return dt == config.DeviceTypeMX || dt == config.DeviceTypeSwitchWithAP || dt == config.DeviceTypeWholeNetwork
}

func isMistType(dt string) bool {
	return dt == config.DeviceTypeAP || dt == config.DeviceTypeSwitchWithAP || dt == config.DeviceTypeWholeNetwork
}
