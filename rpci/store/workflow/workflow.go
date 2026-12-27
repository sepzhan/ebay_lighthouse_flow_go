package workflow

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"lighthouse-flow-go/rpci/store/event"
	lf "lighthouse-flow-go/protos"
)

// SetResumeAt sets the resume_at column on a workflow to the given time.
func SetResumeAt(ctx context.Context, db *sql.DB, workflowID int64, resumeAt time.Time) error {
	_, err := db.ExecContext(ctx,
		`UPDATE work_flow_workflow SET resume_at=?, last_updated=? WHERE id=?`,
		resumeAt, time.Now(), workflowID,
	)
	if err != nil {
		return fmt.Errorf("workflow.SetResumeAt id=%d: %w", workflowID, err)
	}
	return nil
}

// List returns all workflows, filtered by id/status when provided.
func List(ctx context.Context, db *sql.DB, id int64, status string) (*lf.ListWorkflowsResponse, error) {
	query := `
		SELECT w.id, w.chains, w.status, w.stop,
		       w.flow_template_id, w.event_id, w.duration, w.exit_info,
		       w.created_at, w.last_updated,
		       e.event_type, w.resume_at
		FROM work_flow_workflow w
		LEFT JOIN work_flow_event e ON w.event_id = e.id
		WHERE 1=1`
	args := []any{}

	if id > 0 {
		query += " AND w.id = ?"
		args = append(args, id)
	}
	if status != "" {
		query += " AND w.status = ?"
		args = append(args, status)
	}
	query += " ORDER BY w.id DESC"

	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("workflow.List query: %w", err)
	}
	defer rows.Close()

	var records []*lf.Workflow
	for rows.Next() {
		var r struct {
			ID             int64
			Chains         string
			Status         string
			Stop           string
			FlowTemplateID int64
			EventID        int64
			Duration       sql.NullInt64
			ExitInfo       string
			CreatedAt      sql.NullTime
			LastUpdated    sql.NullTime
			EventType      sql.NullString
			ResumeAt       sql.NullTime
		}
		if err := rows.Scan(
			&r.ID, &r.Chains, &r.Status, &r.Stop,
			&r.FlowTemplateID, &r.EventID, &r.Duration, &r.ExitInfo,
			&r.CreatedAt, &r.LastUpdated,
			&r.EventType, &r.ResumeAt,
		); err != nil {
			return nil, fmt.Errorf("workflow.List scan: %w", err)
		}
		wf := &lf.Workflow{
			ID:             r.ID,
			Chains:         r.Chains,
			Status:         r.Status,
			Stop:           r.Stop,
			FlowTemplateID: r.FlowTemplateID,
			EventID:        r.EventID,
			Duration:       nullInt64(r.Duration),
			ExitInfo:       r.ExitInfo,
			CreatedAt:      nullTime(r.CreatedAt),
			LastUpdated:    nullTime(r.LastUpdated),
			EventType:      nullString(r.EventType),
		}
		if r.ResumeAt.Valid {
			s := r.ResumeAt.Time.Format(time.RFC3339Nano)
			wf.ResumeAt = &s
		}
		records = append(records, wf)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("workflow.List rows: %w", err)
	}

	return &lf.ListWorkflowsResponse{
		Count:   int32(len(records)),
		Records: records,
	}, nil
}

// Create inserts a new workflow row in READY status and returns it.
func Create(ctx context.Context, db *sql.DB, req *lf.CreateWorkflowRequest) (*lf.Workflow, error) {
	now := time.Now()
	result, err := db.ExecContext(ctx,
		`INSERT INTO work_flow_workflow (status, chains, stop, event_id, flow_template_id, duration, exit_info, created_at, last_updated)
		 VALUES (?, ?, 0, ?, ?, 0, '', ?, ?)`,
		lf.WorkflowStatusReady, "[]", req.EventID, req.FlowTemplateID, now, now,
	)
	if err != nil {
		return nil, fmt.Errorf("workflow.Create insert: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("workflow.Create last insert id: %w", err)
	}
	resp, err := List(ctx, db, id, "")
	if err != nil || len(resp.Records) == 0 {
		return nil, fmt.Errorf("workflow.Create fetch: %w", err)
	}
	return resp.Records[0], nil
}

// GetByStatus returns workflows in the given status that are ready to run.
// Workflows with resume_at > NOW() are excluded.
func GetByStatus(ctx context.Context, db *sql.DB, status string) ([]*lf.Workflow, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT w.id, w.chains, w.status, w.stop,
		       w.flow_template_id, w.event_id, w.duration, w.exit_info,
		       w.created_at, w.last_updated,
		       e.event_type, w.resume_at
		FROM work_flow_workflow w
		LEFT JOIN work_flow_event e ON w.event_id = e.id
		WHERE w.status = ?
		  AND (w.resume_at IS NULL OR w.resume_at <= NOW())
		ORDER BY w.id DESC`,
		status,
	)
	if err != nil {
		return nil, fmt.Errorf("workflow.GetByStatus query: %w", err)
	}
	defer rows.Close()

	var records []*lf.Workflow
	for rows.Next() {
		var r struct {
			ID             int64
			Chains         string
			Status         string
			Stop           string
			FlowTemplateID int64
			EventID        int64
			Duration       sql.NullInt64
			ExitInfo       string
			CreatedAt      sql.NullTime
			LastUpdated    sql.NullTime
			EventType      sql.NullString
			ResumeAt       sql.NullTime
		}
		if err := rows.Scan(
			&r.ID, &r.Chains, &r.Status, &r.Stop,
			&r.FlowTemplateID, &r.EventID, &r.Duration, &r.ExitInfo,
			&r.CreatedAt, &r.LastUpdated,
			&r.EventType, &r.ResumeAt,
		); err != nil {
			return nil, fmt.Errorf("workflow.GetByStatus scan: %w", err)
		}
		wf := &lf.Workflow{
			ID:             r.ID,
			Chains:         r.Chains,
			Status:         r.Status,
			Stop:           r.Stop,
			FlowTemplateID: r.FlowTemplateID,
			EventID:        r.EventID,
			Duration:       nullInt64(r.Duration),
			ExitInfo:       r.ExitInfo,
			CreatedAt:      nullTime(r.CreatedAt),
			LastUpdated:    nullTime(r.LastUpdated),
			EventType:      nullString(r.EventType),
		}
		if r.ResumeAt.Valid {
			s := r.ResumeAt.Time.Format(time.RFC3339Nano)
			wf.ResumeAt = &s
		}
		records = append(records, wf)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("workflow.GetByStatus rows: %w", err)
	}
	return records, nil
}

// UpdateStatus sets status, exit_info, and duration atomically.
func UpdateStatus(ctx context.Context, db *sql.DB, id int64, status, exitInfo string, duration int64) error {
	_, err := db.ExecContext(ctx,
		`UPDATE work_flow_workflow SET status=?, exit_info=?, duration=?, last_updated=? WHERE id=?`,
		status, exitInfo, duration, time.Now(), id,
	)
	if err != nil {
		return fmt.Errorf("workflow.UpdateStatus id=%d: %w", id, err)
	}
	return nil
}

// UpdateChains replaces the chains JSON blob for a workflow.
func UpdateChains(ctx context.Context, db *sql.DB, id int64, chainsJSON string) error {
	_, err := db.ExecContext(ctx,
		`UPDATE work_flow_workflow SET chains=?, last_updated=? WHERE id=?`,
		chainsJSON, time.Now(), id,
	)
	if err != nil {
		return fmt.Errorf("workflow.UpdateChains id=%d: %w", id, err)
	}
	return nil
}

// GetDetail returns a fully-denormalized WorkflowDetail for the engine.
func GetDetail(ctx context.Context, db *sql.DB, workflowID int64) (*lf.WorkflowDetail, error) {
	wfResp, err := List(ctx, db, workflowID, "")
	if err != nil {
		return nil, fmt.Errorf("workflow.GetDetail workflow: %w", err)
	}
	if len(wfResp.Records) == 0 {
		return nil, fmt.Errorf("workflow.GetDetail: workflow %d not found", workflowID)
	}
	wf := wfResp.Records[0]

	evResp, err := event.List(ctx, db, wf.EventID, "")
	if err != nil {
		return nil, fmt.Errorf("workflow.GetDetail event: %w", err)
	}
	if len(evResp.Records) == 0 {
		return nil, fmt.Errorf("workflow.GetDetail: event %d not found", wf.EventID)
	}

	tplResp, err := ListTemplates(ctx, db, wf.FlowTemplateID, "")
	if err != nil {
		return nil, fmt.Errorf("workflow.GetDetail template: %w", err)
	}
	if len(tplResp.Records) == 0 {
		return nil, fmt.Errorf("workflow.GetDetail: template %d not found", wf.FlowTemplateID)
	}
	tpl := tplResp.Records[0]

	chainsRaw := wf.Chains
	if chainsRaw == "" {
		chainsRaw = "[]"
	}
	var chains []lf.ChainNode
	if err := json.Unmarshal([]byte(chainsRaw), &chains); err != nil {
		return nil, fmt.Errorf("workflow.GetDetail parse chains: %w", err)
	}

	var nodes map[string]lf.TemplateNode
	if tpl.Nodes != "" && tpl.Nodes != "{}" {
		if err := json.Unmarshal([]byte(tpl.Nodes), &nodes); err != nil {
			return nil, fmt.Errorf("workflow.GetDetail parse nodes: %w", err)
		}
	}
	if nodes == nil {
		nodes = map[string]lf.TemplateNode{}
	}

	var conns map[string]lf.TemplateConnection
	if tpl.Connections != "" && tpl.Connections != "{}" {
		if err := json.Unmarshal([]byte(tpl.Connections), &conns); err != nil {
			return nil, fmt.Errorf("workflow.GetDetail parse connections: %w", err)
		}
	}
	if conns == nil {
		conns = map[string]lf.TemplateConnection{}
	}

	return &lf.WorkflowDetail{
		Workflow:      wf,
		Template:      tpl,
		Event:         evResp.Records[0],
		Chains:        chains,
		TemplateNodes: nodes,
		TemplateConns: conns,
	}, nil
}

// RetryFromNode rewinds a workflow to a given chain node index and sets status RUNNING.
func RetryFromNode(ctx context.Context, db *sql.DB, workflowID int64, nodeIndex int) error {
	detail, err := GetDetail(ctx, db, workflowID)
	if err != nil {
		return fmt.Errorf("workflow.RetryFromNode: %w", err)
	}

	status := detail.Workflow.Status
	if status != lf.WorkflowStatusErrorPaused && status != lf.WorkflowStatusErrorTerminated {
		return fmt.Errorf("workflow.RetryFromNode: workflow %d is in status %q; only error_paused or error_terminated can be retried", workflowID, status)
	}

	chains := detail.Chains
	if nodeIndex < 0 || nodeIndex > len(chains) {
		return fmt.Errorf("workflow.RetryFromNode: node_index %d out of range [0, %d]", nodeIndex, len(chains))
	}

	truncated := chains[:nodeIndex]
	chainsJSON, err := json.Marshal(truncated)
	if err != nil {
		return fmt.Errorf("workflow.RetryFromNode: marshal chains: %w", err)
	}

	if err := UpdateChains(ctx, db, workflowID, string(chainsJSON)); err != nil {
		return fmt.Errorf("workflow.RetryFromNode: %w", err)
	}
	if err := UpdateStatus(ctx, db, workflowID, lf.WorkflowStatusRunning, "", 0); err != nil {
		return fmt.Errorf("workflow.RetryFromNode: %w", err)
	}
	return nil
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
