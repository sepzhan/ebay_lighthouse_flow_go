package node

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	lf "lighthouse-flow-go/protos"
)

// ListOperations returns node operations, filtered by id/workflowID/status when provided.
func ListOperations(ctx context.Context, db *sql.DB, id, workflowID int64, status string) (*lf.ListNodeOperationsResponse, error) {
	query := `
		SELECT id, workflow_id, node_index, operation, operator, status,
		       created_at, executed_at, execution_info
		FROM work_flow_nodeoperation
		WHERE 1=1`
	args := []any{}

	if id > 0 {
		query += " AND id = ?"
		args = append(args, id)
	}
	if workflowID > 0 {
		query += " AND workflow_id = ?"
		args = append(args, workflowID)
	}
	if status != "" {
		query += " AND status = ?"
		args = append(args, status)
	}
	query += " ORDER BY id DESC"

	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("node.ListOperations query: %w", err)
	}
	defer rows.Close()

	var records []*lf.NodeOperation
	for rows.Next() {
		var r struct {
			ID            int64
			WorkflowID    int64
			NodeIndex     int32
			Operation     string
			Operator      string
			Status        string
			CreatedAt     sql.NullTime
			ExecutedAt    sql.NullTime
			ExecutionInfo sql.NullString
		}
		if err := rows.Scan(
			&r.ID, &r.WorkflowID, &r.NodeIndex, &r.Operation, &r.Operator, &r.Status,
			&r.CreatedAt, &r.ExecutedAt, &r.ExecutionInfo,
		); err != nil {
			return nil, fmt.Errorf("node.ListOperations scan: %w", err)
		}
		records = append(records, &lf.NodeOperation{
			ID:            r.ID,
			WorkflowID:    r.WorkflowID,
			NodeIndex:     r.NodeIndex,
			Operation:     r.Operation,
			Operator:      r.Operator,
			Status:        r.Status,
			CreatedAt:     nullTime(r.CreatedAt),
			ExecutedAt:    nullTime(r.ExecutedAt),
			ExecutionInfo: nullString(r.ExecutionInfo),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("node.ListOperations rows: %w", err)
	}

	return &lf.ListNodeOperationsResponse{
		Count:   int32(len(records)),
		Records: records,
	}, nil
}

// CreateOperation inserts a new node operation and returns it.
func CreateOperation(ctx context.Context, db *sql.DB, req *lf.CreateNodeOperationRequest) (*lf.NodeOperation, error) {
	now := time.Now()
	result, err := db.ExecContext(ctx,
		`INSERT INTO work_flow_nodeoperation
		 (workflow_id, node_index, operation, operator, status, created_at)
		 VALUES (?, ?, ?, ?, 'pending', ?)`,
		req.WorkflowID, req.NodeIndex, req.Operation, req.Operator, now,
	)
	if err != nil {
		return nil, fmt.Errorf("node.CreateOperation insert: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("node.CreateOperation last insert id: %w", err)
	}

	resp, err := ListOperations(ctx, db, id, 0, "")
	if err != nil || len(resp.Records) == 0 {
		return nil, fmt.Errorf("node.CreateOperation fetch: %w", err)
	}
	return resp.Records[0], nil
}

func nullString(ns sql.NullString) string {
	if ns.Valid {
		return ns.String
	}
	return ""
}
