package event

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	lf "lighthouse-flow-go/protos"
)

// ListTemplates returns all event templates, filtered by id/status when provided.
func ListTemplates(ctx context.Context, db *sql.DB, id int64, status string) (*lf.ListEventTemplatesResponse, error) {
	query := `
		SELECT id, name, data_schema, related_flow_templates, description,
		       status, naming_template, identified_info_template, created_at, last_updated
		FROM work_flow_eventtemplate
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
		return nil, fmt.Errorf("event.ListTemplates query: %w", err)
	}
	defer rows.Close()

	var records []*lf.EventTemplate
	for rows.Next() {
		var r struct {
			ID                     int64
			Name                   string
			DataSchema             string
			RelatedFlowTemplates   string
			Description            string
			Status                 string
			NamingTemplate         string
			IdentifiedInfoTemplate string
			CreatedAt              sql.NullTime
			LastUpdated            sql.NullTime
		}
		if err := rows.Scan(
			&r.ID, &r.Name, &r.DataSchema, &r.RelatedFlowTemplates, &r.Description,
			&r.Status, &r.NamingTemplate, &r.IdentifiedInfoTemplate,
			&r.CreatedAt, &r.LastUpdated,
		); err != nil {
			return nil, fmt.Errorf("event.ListTemplates scan: %w", err)
		}
		records = append(records, &lf.EventTemplate{
			ID:                     r.ID,
			Name:                   r.Name,
			DataSchema:             r.DataSchema,
			RelatedFlowTemplates:   r.RelatedFlowTemplates,
			Description:            r.Description,
			Status:                 r.Status,
			NamingTemplate:         r.NamingTemplate,
			IdentifiedInfoTemplate: r.IdentifiedInfoTemplate,
			CreatedAt:              nullTime(r.CreatedAt),
			LastUpdated:            nullTime(r.LastUpdated),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("event.ListTemplates rows: %w", err)
	}

	return &lf.ListEventTemplatesResponse{
		Count:   int32(len(records)),
		Records: records,
	}, nil
}

// CreateTemplate inserts a new event template row and returns it.
func CreateTemplate(ctx context.Context, db *sql.DB, req *lf.CreateEventTemplateRequest) (*lf.EventTemplate, error) {
	now := time.Now()
	namingTemplate := req.NamingTemplate
	if namingTemplate == "" {
		namingTemplate = req.Name
	}
	dataSchema := req.DataSchema
	if dataSchema == "" {
		dataSchema = "{}"
	}
	relatedFlowTemplates := req.RelatedFlowTemplates
	if relatedFlowTemplates == "" {
		relatedFlowTemplates = "[]"
	}

	result, err := db.ExecContext(ctx,
		`INSERT INTO work_flow_eventtemplate
		 (name, data_schema, related_flow_templates, description, status,
		  naming_template, identified_info_template, created_at, last_updated)
		 VALUES (?, ?, ?, ?, 'saved', ?, ?, ?, ?)`,
		req.Name, dataSchema, relatedFlowTemplates, req.Description,
		namingTemplate, req.IdentifiedInfoTemplate, now, now,
	)
	if err != nil {
		return nil, fmt.Errorf("event.CreateTemplate insert: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("event.CreateTemplate last insert id: %w", err)
	}

	resp, err := ListTemplates(ctx, db, id, "")
	if err != nil || len(resp.Records) == 0 {
		return nil, fmt.Errorf("event.CreateTemplate fetch: %w", err)
	}
	return resp.Records[0], nil
}
