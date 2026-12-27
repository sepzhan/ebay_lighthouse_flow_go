package workflow

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	lf "lighthouse-flow-go/protos"
)

// ListTemplates returns all workflow templates, filtered by id/status when provided.
func ListTemplates(ctx context.Context, db *sql.DB, id int64, status string) (*lf.ListWorkflowTemplatesResponse, error) {
	query := `
		SELECT id, name, nodes, stage_nodes_relations, connections,
		       first_node_name, invoke_by, status, version, is_enable,
		       hidden_inputs_and_outputs, created_at, last_updated
		FROM work_flow_workflowtemplate
		WHERE 1=1`
	args := []any{}

	if id > 0 {
		query += " AND id = ?"
		args = append(args, id)
	}
	if status != "" {
		query += " AND status = ?"
		args = append(args, status)
	}
	query += " ORDER BY id DESC"

	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("workflow.ListTemplates query: %w", err)
	}
	defer rows.Close()

	var records []*lf.WorkflowTemplate
	for rows.Next() {
		var r struct {
			ID                     int64
			Name                   string
			Nodes                  string
			StageNodesRelations    string
			Connections            string
			FirstNodeName          string
			InvokeBy               string
			Status                 string
			Version                int32
			IsEnable               bool
			HiddenInputsAndOutputs string
			CreatedAt              sql.NullTime
			LastUpdated            sql.NullTime
		}
		if err := rows.Scan(
			&r.ID, &r.Name, &r.Nodes, &r.StageNodesRelations, &r.Connections,
			&r.FirstNodeName, &r.InvokeBy, &r.Status, &r.Version, &r.IsEnable,
			&r.HiddenInputsAndOutputs, &r.CreatedAt, &r.LastUpdated,
		); err != nil {
			return nil, fmt.Errorf("workflow.ListTemplates scan: %w", err)
		}
		records = append(records, &lf.WorkflowTemplate{
			ID:                     r.ID,
			Name:                   r.Name,
			Nodes:                  r.Nodes,
			StageNodesRelations:    r.StageNodesRelations,
			Connections:            r.Connections,
			FirstNodeName:          r.FirstNodeName,
			InvokeBy:               r.InvokeBy,
			Status:                 r.Status,
			Version:                r.Version,
			IsEnable:               r.IsEnable,
			HiddenInputsAndOutputs: r.HiddenInputsAndOutputs,
			CreatedAt:              nullTime(r.CreatedAt),
			LastUpdated:            nullTime(r.LastUpdated),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("workflow.ListTemplates rows: %w", err)
	}

	return &lf.ListWorkflowTemplatesResponse{
		Count:   int32(len(records)),
		Records: records,
	}, nil
}

// CreateTemplate inserts a new workflow template and returns it.
func CreateTemplate(ctx context.Context, db *sql.DB, req *lf.CreateWorkflowTemplateRequest) (*lf.WorkflowTemplate, error) {
	now := time.Now()
	nodes := req.Nodes
	if nodes == "" {
		nodes = "{}"
	}
	stageNodesRelations := req.StageNodesRelations
	if stageNodesRelations == "" {
		stageNodesRelations = "[]"
	}
	connections := req.Connections
	if connections == "" {
		connections = "{}"
	}
	hiddenIO := req.HiddenInputsAndOutputs
	if hiddenIO == "" {
		hiddenIO = "[]"
	}

	result, err := db.ExecContext(ctx,
		`INSERT INTO work_flow_workflowtemplate
		 (name, nodes, stage_nodes_relations, connections, first_node_name,
		  invoke_by, status, version, is_enable, hidden_inputs_and_outputs,
		  created_at, last_updated)
		 VALUES (?, ?, ?, ?, ?, ?, 'saved', 1, 1, ?, ?, ?)`,
		req.Name, nodes, stageNodesRelations, connections,
		req.FirstNodeName, req.InvokeBy, hiddenIO, now, now,
	)
	if err != nil {
		return nil, fmt.Errorf("workflow.CreateTemplate insert: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("workflow.CreateTemplate last insert id: %w", err)
	}

	resp, err := ListTemplates(ctx, db, id, "")
	if err != nil || len(resp.Records) == 0 {
		return nil, fmt.Errorf("workflow.CreateTemplate fetch: %w", err)
	}
	return resp.Records[0], nil
}

// UpdateTemplate updates editable fields on an existing workflow template.
// Only non-empty string fields and non-nil pointer fields are applied.
func UpdateTemplate(ctx context.Context, db *sql.DB, id int64, req *lf.UpdateWorkflowTemplateRequest) (*lf.WorkflowTemplate, error) {
	setClauses := []string{"last_updated = ?"}
	args := []any{time.Now()}

	if req.Name != "" {
		setClauses = append(setClauses, "name = ?")
		args = append(args, req.Name)
	}
	if req.Nodes != "" {
		setClauses = append(setClauses, "nodes = ?")
		args = append(args, req.Nodes)
	}
	if req.StageNodesRelations != "" {
		setClauses = append(setClauses, "stage_nodes_relations = ?")
		args = append(args, req.StageNodesRelations)
	}
	if req.Connections != "" {
		setClauses = append(setClauses, "connections = ?")
		args = append(args, req.Connections)
	}
	if req.FirstNodeName != "" {
		setClauses = append(setClauses, "first_node_name = ?")
		args = append(args, req.FirstNodeName)
	}
	if req.InvokeBy != "" {
		setClauses = append(setClauses, "invoke_by = ?")
		args = append(args, req.InvokeBy)
	}
	if req.HiddenInputsAndOutputs != "" {
		setClauses = append(setClauses, "hidden_inputs_and_outputs = ?")
		args = append(args, req.HiddenInputsAndOutputs)
	}
	if req.Status != "" {
		setClauses = append(setClauses, "status = ?")
		args = append(args, req.Status)
	}
	if req.IsEnable != nil {
		setClauses = append(setClauses, "is_enable = ?")
		args = append(args, *req.IsEnable)
	}

	if len(setClauses) == 1 {
		return nil, fmt.Errorf("workflow.UpdateTemplate: no fields to update")
	}

	args = append(args, id)
	query := fmt.Sprintf("UPDATE work_flow_workflowtemplate SET %s WHERE id = ?",
		strings.Join(setClauses, ", "))

	res, err := db.ExecContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("workflow.UpdateTemplate: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, fmt.Errorf("workflow.UpdateTemplate: id %d not found", id)
	}

	resp, err := ListTemplates(ctx, db, id, "")
	if err != nil || len(resp.Records) == 0 {
		return nil, fmt.Errorf("workflow.UpdateTemplate fetch: %w", err)
	}
	return resp.Records[0], nil
}

// DeleteTemplate removes a workflow template by id.
func DeleteTemplate(ctx context.Context, db *sql.DB, id int64) error {
	res, err := db.ExecContext(ctx, `DELETE FROM work_flow_workflowtemplate WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("workflow.DeleteTemplate: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("workflow.DeleteTemplate: id %d not found", id)
	}
	return nil
}
