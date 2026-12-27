package node

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	lf "lighthouse-flow-go/protos"
)

// List returns all nodes, filtered by id/action when provided.
func List(ctx context.Context, db *sql.DB, id int64, action string) (*lf.ListNodesResponse, error) {
	query := `
		SELECT id, action, input_schema, output_schema, created_at, last_updated
		FROM work_flow_node
		WHERE 1=1`
	args := []any{}

	if id > 0 {
		query += " AND id = ?"
		args = append(args, id)
	}
	if action != "" {
		query += " AND action = ?"
		args = append(args, action)
	}
	query += " ORDER BY id DESC"

	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("node.List query: %w", err)
	}
	defer rows.Close()

	var records []*lf.Node
	for rows.Next() {
		var r struct {
			ID           int64
			Action       string
			InputSchema  string
			OutputSchema string
			CreatedAt    sql.NullTime
			LastUpdated  sql.NullTime
		}
		if err := rows.Scan(
			&r.ID, &r.Action, &r.InputSchema, &r.OutputSchema,
			&r.CreatedAt, &r.LastUpdated,
		); err != nil {
			return nil, fmt.Errorf("node.List scan: %w", err)
		}
		records = append(records, &lf.Node{
			ID:           r.ID,
			Action:       r.Action,
			InputSchema:  r.InputSchema,
			OutputSchema: r.OutputSchema,
			CreatedAt:    nullTime(r.CreatedAt),
			LastUpdated:  nullTime(r.LastUpdated),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("node.List rows: %w", err)
	}

	return &lf.ListNodesResponse{
		Count:   int32(len(records)),
		Records: records,
	}, nil
}

// Create inserts a new node and returns it.
func Create(ctx context.Context, db *sql.DB, req *lf.CreateNodeRequest) (*lf.Node, error) {
	now := time.Now()
	result, err := db.ExecContext(ctx,
		`INSERT INTO work_flow_node (action, input_schema, output_schema, created_at, last_updated)
		 VALUES (?, ?, ?, ?, ?)`,
		req.Action, req.InputSchema, req.OutputSchema, now, now,
	)
	if err != nil {
		return nil, fmt.Errorf("node.Create insert: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("node.Create last insert id: %w", err)
	}

	resp, err := List(ctx, db, id, "")
	if err != nil || len(resp.Records) == 0 {
		return nil, fmt.Errorf("node.Create fetch: %w", err)
	}
	return resp.Records[0], nil
}

func nullTime(nt sql.NullTime) string {
	if nt.Valid {
		return nt.Time.Format(time.RFC3339Nano)
	}
	return ""
}
