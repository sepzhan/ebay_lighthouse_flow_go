package event

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	lf "lighthouse-flow-go/protos"
)

// List returns all events, filtered by id/eventType when provided.
func List(ctx context.Context, db *sql.DB, id int64, eventType string) (*lf.ListEventsResponse, error) {
	query := `
		SELECT id, name, identified_info, validated_data, event_type, created_at, last_updated
		FROM work_flow_event
		WHERE 1=1`
	args := []any{}

	if id > 0 {
		query += " AND id = ?"
		args = append(args, id)
	}
	if eventType != "" {
		query += " AND event_type = ?"
		args = append(args, eventType)
	}
	query += " ORDER BY id DESC"

	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("event.List query: %w", err)
	}
	defer rows.Close()

	var records []*lf.Event
	for rows.Next() {
		var r struct {
			ID             int64
			Name           string
			IdentifiedInfo string
			ValidatedData  string
			EventType      string
			CreatedAt      sql.NullTime
			LastUpdated    sql.NullTime
		}
		if err := rows.Scan(&r.ID, &r.Name, &r.IdentifiedInfo, &r.ValidatedData,
			&r.EventType, &r.CreatedAt, &r.LastUpdated); err != nil {
			return nil, fmt.Errorf("event.List scan: %w", err)
		}
		records = append(records, &lf.Event{
			ID:             r.ID,
			Name:           r.Name,
			IdentifiedInfo: r.IdentifiedInfo,
			ValidatedData:  r.ValidatedData,
			EventType:      r.EventType,
			CreatedAt:      nullTime(r.CreatedAt),
			LastUpdated:    nullTime(r.LastUpdated),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("event.List rows: %w", err)
	}

	return &lf.ListEventsResponse{
		Count:   int32(len(records)),
		Records: records,
	}, nil
}

// Create inserts a new event row and returns it.
func Create(ctx context.Context, db *sql.DB, req *lf.CreateEventRequest) (*lf.Event, error) {
	now := time.Now()
	result, err := db.ExecContext(ctx,
		`INSERT INTO work_flow_event (name, identified_info, validated_data, event_type, created_at, last_updated)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		req.Name, req.IdentifiedInfo, req.ValidatedData, req.EventType, now, now,
	)
	if err != nil {
		return nil, fmt.Errorf("event.Create insert: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("event.Create last insert id: %w", err)
	}

	resp, err := List(ctx, db, id, "")
	if err != nil || len(resp.Records) == 0 {
		return nil, fmt.Errorf("event.Create fetch: %w", err)
	}
	return resp.Records[0], nil
}

func nullTime(nt sql.NullTime) string {
	if nt.Valid {
		return nt.Time.Format(time.RFC3339Nano)
	}
	return ""
}
