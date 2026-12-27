package zto

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
	_ "time/tzdata"

	lf "lighthouse-flow-go/protos"
)

// DueMaintenancePlan carries the fields needed by the cron to build event data.
type DueMaintenancePlan struct {
	ID                    int64
	NetworkName           []string
	Region                string
	PlanStartAt           time.Time
	PlanEndAt             time.Time
	DeviceType            string
	DeviceName            []string
	Requester             string
	BusinessJustification string
}

// List returns all records, or a single one when id > 0.
func List(ctx context.Context, db *sql.DB, id int64) (*lf.ListZtoMaintenanceRecordsResponse, error) {
	query := `
		SELECT id, network_name, region, plan_start_at, plan_end_at,
		       device_type, device_name, requester, business_justification,
		       is_canceled,
		       mist_event_id, mist_workflow_id,
		       meraki_event_id, meraki_workflow_id,
		       created_at, last_updated
		FROM zto_maintenance_ztomaintenancerecord
		WHERE 1=1`
	args := []any{}
	if id > 0 {
		query += " AND id = ?"
		args = append(args, id)
	}
	query += " ORDER BY id DESC"

	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("zto.List query: %w", err)
	}
	defer rows.Close()

	var records []*lf.ZtoMaintenanceRecord
	for rows.Next() {
		r, err := scanRecord(rows)
		if err != nil {
			return nil, fmt.Errorf("zto.List scan: %w", err)
		}
		records = append(records, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("zto.List rows: %w", err)
	}
	return &lf.ListZtoMaintenanceRecordsResponse{
		Count:   int32(len(records)),
		Records: records,
	}, nil
}

// Create inserts a new record and returns it.
func Create(ctx context.Context, db *sql.DB, req *lf.CreateZtoMaintenanceRecordRequest) (*lf.ZtoMaintenanceRecord, error) {
	networkNames := req.NetworkName
	if networkNames == nil {
		networkNames = []string{}
	}
	deviceNames := req.DeviceName
	if deviceNames == nil {
		deviceNames = []string{}
	}
	networkNameJSON, err := json.Marshal(networkNames)
	if err != nil {
		return nil, fmt.Errorf("zto.Create: marshal network_name: %w", err)
	}
	deviceNameJSON, err := json.Marshal(deviceNames)
	if err != nil {
		return nil, fmt.Errorf("zto.Create: marshal device_name: %w", err)
	}

	requester := req.Requester
	if requester == "" {
		requester = req.OrgName
	}

	planStartAt, err := parseMaintTime(req.PlanStartAt)
	if err != nil {
		return nil, fmt.Errorf("zto.Create: parse plan_start_at: %w", err)
	}
	planEndAt, err := parseMaintTime(req.PlanEndAt)
	if err != nil {
		return nil, fmt.Errorf("zto.Create: parse plan_end_at: %w", err)
	}
	now := time.Now()

	result, err := db.ExecContext(ctx, `
		INSERT INTO zto_maintenance_ztomaintenancerecord
		  (network_name, region, plan_start_at, plan_end_at,
		   device_type, device_name, requester, business_justification,
		   is_canceled, created_at, last_updated)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?)`,
		string(networkNameJSON), req.Region, planStartAt, planEndAt,
		req.DeviceType, string(deviceNameJSON), requester, req.BusinessJustification,
		now, now,
	)
	if err != nil {
		return nil, fmt.Errorf("zto.Create insert: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("zto.Create last insert id: %w", err)
	}
	resp, err := List(ctx, db, id)
	if err != nil || len(resp.Records) == 0 {
		return nil, fmt.Errorf("zto.Create fetch: %w", err)
	}
	return resp.Records[0], nil
}

// Update updates mutable fields (currently only is_canceled).
func Update(ctx context.Context, db *sql.DB, id int64, req *lf.UpdateZtoMaintenanceRecordRequest) (*lf.ZtoMaintenanceRecord, error) {
	if req.IsCanceled == nil {
		return nil, fmt.Errorf("zto.Update: nothing to update")
	}
	_, err := db.ExecContext(ctx,
		`UPDATE zto_maintenance_ztomaintenancerecord SET is_canceled=?, last_updated=? WHERE id=?`,
		*req.IsCanceled, time.Now(), id,
	)
	if err != nil {
		return nil, fmt.Errorf("zto.Update id=%d: %w", id, err)
	}
	resp, err := List(ctx, db, id)
	if err != nil || len(resp.Records) == 0 {
		return nil, fmt.Errorf("zto.Update fetch: %w", err)
	}
	return resp.Records[0], nil
}

// SetWorkflowAndEvent writes the event_id and workflow_id back to a record.
func SetWorkflowAndEvent(ctx context.Context, db *sql.DB, recordID, workflowID, eventID int64, isMist bool) error {
	var query string
	if isMist {
		query = `UPDATE zto_maintenance_ztomaintenancerecord
		         SET mist_workflow_id=?, mist_event_id=?, last_updated=? WHERE id=?`
	} else {
		query = `UPDATE zto_maintenance_ztomaintenancerecord
		         SET meraki_workflow_id=?, meraki_event_id=?, last_updated=? WHERE id=?`
	}
	_, err := db.ExecContext(ctx, query, workflowID, eventID, time.Now(), recordID)
	if err != nil {
		return fmt.Errorf("zto.SetWorkflowAndEvent id=%d isMist=%v: %w", recordID, isMist, err)
	}
	return nil
}

// GetDueRecords returns plans where plan_start_at <= NOW and haven't been triggered yet.
func GetDueRecords(ctx context.Context, db *sql.DB) ([]DueMaintenancePlan, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, network_name, region, plan_start_at, plan_end_at,
		       device_type, device_name, requester, business_justification
		FROM zto_maintenance_ztomaintenancerecord
		WHERE plan_start_at <= UTC_TIMESTAMP()
		  AND mist_event_id IS NULL
		  AND meraki_event_id IS NULL
		  AND is_canceled = 0`)
	if err != nil {
		return nil, fmt.Errorf("zto.GetDueRecords query: %w", err)
	}
	defer rows.Close()

	var plans []DueMaintenancePlan
	for rows.Next() {
		var (
			id                    int64
			networkNameJSON       string
			region                sql.NullString
			planStartAt           time.Time
			planEndAt             time.Time
			deviceType            string
			deviceNameJSON        string
			requester             sql.NullString
			businessJustification string
		)
		if err := rows.Scan(&id, &networkNameJSON, &region, &planStartAt, &planEndAt,
			&deviceType, &deviceNameJSON, &requester, &businessJustification); err != nil {
			return nil, fmt.Errorf("zto.GetDueRecords scan: %w", err)
		}
		var networkName, deviceName []string
		_ = json.Unmarshal([]byte(networkNameJSON), &networkName)
		_ = json.Unmarshal([]byte(deviceNameJSON), &deviceName)
		plans = append(plans, DueMaintenancePlan{
			ID:                    id,
			NetworkName:           networkName,
			Region:                region.String,
			PlanStartAt:           planStartAt,
			PlanEndAt:             planEndAt,
			DeviceType:            deviceType,
			DeviceName:            deviceName,
			Requester:             nullString(requester),
			BusinessJustification: businessJustification,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("zto.GetDueRecords rows: %w", err)
	}
	return plans, nil
}

func scanRecord(rows *sql.Rows) (*lf.ZtoMaintenanceRecord, error) {
	var (
		id                    int64
		networkName           sql.NullString
		region                sql.NullString
		planStartAt           sql.NullTime
		planEndAt             sql.NullTime
		deviceType            string
		deviceName            sql.NullString
		requester             sql.NullString
		businessJustification string
		isCanceled            bool
		mistEventID           sql.NullInt64
		mistWorkflowID        sql.NullInt64
		merakiEventID         sql.NullInt64
		merakiWorkflowID      sql.NullInt64
		createdAt             sql.NullTime
		lastUpdated           sql.NullTime
	)
	if err := rows.Scan(
		&id, &networkName, &region, &planStartAt, &planEndAt,
		&deviceType, &deviceName, &requester, &businessJustification,
		&isCanceled,
		&mistEventID, &mistWorkflowID,
		&merakiEventID, &merakiWorkflowID,
		&createdAt, &lastUpdated,
	); err != nil {
		return nil, err
	}
	return &lf.ZtoMaintenanceRecord{
		ID:                    id,
		NetworkName:           nullString(networkName),
		Region:                nullString(region),
		PlanStartAt:           nullTime(planStartAt),
		PlanEndAt:             nullTime(planEndAt),
		DeviceType:            deviceType,
		DeviceName:            nullString(deviceName),
		Requester:             nullString(requester),
		BusinessJustification: businessJustification,
		IsCanceled:            isCanceled,
		MistEventID:           nullInt64(mistEventID),
		MistWorkflowID:        nullInt64(mistWorkflowID),
		MerakiEventID:         nullInt64(merakiEventID),
		MerakiWorkflowID:      nullInt64(merakiWorkflowID),
		CreatedAt:             nullTime(createdAt),
		LastUpdated:           nullTime(lastUpdated),
	}, nil
}

func nullString(ns sql.NullString) string {
	if ns.Valid {
		return ns.String
	}
	return ""
}

func nullInt64(ni sql.NullInt64) int64 {
	if ni.Valid {
		return ni.Int64
	}
	return 0
}

func nullTime(nt sql.NullTime) string {
	if nt.Valid {
		return nt.Time.Format(time.RFC3339Nano)
	}
	return ""
}

// parseMaintTime parses a maintenance time string.
// Accepts RFC3339 (with timezone offset), a naive datetime with T separator ("2006-01-02T15:04:05"),
// or a naive datetime with space separator ("2006-01-02 15:04:05"), both treated as Pacific Time.
// Always returns UTC.
func parseMaintTime(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC(), nil
	}
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		return time.Time{}, fmt.Errorf("load Pacific timezone: %w", err)
	}
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid datetime %q (expected RFC3339 or YYYY-MM-DDTHH:MM:SS Pacific)", s)
}
