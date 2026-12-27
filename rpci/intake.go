package rpci

// intake.go — business logic for processing incoming workflow events.
//
// Two callers, same function:
//   - lb-cert-renewal: RabbitMQ consumer → CreateOrAggregateEvent("cert_renew", msg)
//   - ZTO-maintenance:  cron goroutine   → CreateOrAggregateEvent("zto_maintenance_mist", data)
//
// In both cases the function creates a work_flow_event row and one READY
// work_flow_workflow row per related deployed+enabled WorkflowTemplate, all
// inside a single transaction.

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"regexp"
	"time"

	lf "lighthouse-flow-go/protos"
)

// eventDataRe matches {{$Event.data["key"]}} placeholders used in naming_template
// and identified_info_template fields of EventTemplate rows.
var eventDataRe = regexp.MustCompile(`\{\{\$Event\.data\["([^"]+)"\]\}\}`)

// CreateOrAggregateEvent is the single entry point for turning an incoming
// event message into a running workflow.
//
// Returns (eventID, workflowID, error).
// workflowID is 0 when the event was aggregated into an existing one.
//
// The dedup check, event insert, and workflow insert run inside one transaction:
// if the workflow insert fails the event row is rolled back too.
func (s *Server) CreateOrAggregateEvent(ctx context.Context, eventType string, rawData map[string]any) (eventID, workflowID int64, err error) {
	log.Printf("rpci: received event_type=%s data=%v", eventType, rawData)
	tpl, err := s.getDeployedEventTemplate(ctx, eventType)
	if err != nil {
		return 0, 0, fmt.Errorf("CreateOrAggregateEvent: %w", err)
	}

	name, err := renderEventNamingTemplate(tpl.NamingTemplate, rawData)
	if err != nil {
		return 0, 0, fmt.Errorf("CreateOrAggregateEvent: render name: %w", err)
	}
	identifiedInfo, err := renderEventNamingTemplate(tpl.IdentifiedInfoTemplate, rawData)
	if err != nil {
		return 0, 0, fmt.Errorf("CreateOrAggregateEvent: render identified_info: %w", err)
	}

	validatedDataJSON, err := json.Marshal(rawData)
	if err != nil {
		return 0, 0, fmt.Errorf("CreateOrAggregateEvent: marshal data: %w", err)
	}

	var newEventID, newWorkflowID int64
	txErr := s.withTx(ctx, func(tx *sql.Tx) error {
		existingID, err := findEventWithActiveWorkflows(ctx, tx, name, identifiedInfo)
		if err != nil {
			return fmt.Errorf("aggregate check: %w", err)
		}
		if existingID > 0 {
			log.Printf("rpci: event_type=%s aggregated into existing event id=%d", eventType, existingID)
			newEventID = existingID
			return nil
		}

		evID, err := insertEventTx(ctx, tx, &lf.CreateEventRequest{
			Name:           name,
			IdentifiedInfo: identifiedInfo,
			ValidatedData:  string(validatedDataJSON),
			EventType:      eventType,
		})
		if err != nil {
			return fmt.Errorf("create event: %w", err)
		}
		newEventID = evID

		wfID, err := triggerRelatedFlows(ctx, tx, tpl.RelatedFlowTemplates, evID)
		if err != nil {
			return fmt.Errorf("trigger flows: %w", err)
		}
		newWorkflowID = wfID
		return nil
	})
	if txErr != nil {
		return 0, 0, fmt.Errorf("CreateOrAggregateEvent: %w", txErr)
	}
	return newEventID, newWorkflowID, nil
}

// ── private helpers ────────────────────────────────────────────────────────

// getDeployedEventTemplate fetches the single DEPLOYED EventTemplate for eventType.
// Runs on s.db outside the transaction — it is a pure lookup with no write dependency.
func (s *Server) getDeployedEventTemplate(ctx context.Context, eventType string) (*lf.EventTemplate, error) {
	var r struct {
		ID                     int64
		Name                   string
		DataSchema             string
		RelatedFlowTemplates   string
		NamingTemplate         string
		IdentifiedInfoTemplate string
	}
	err := s.db.QueryRowContext(ctx, `
		SELECT id, name, data_schema, related_flow_templates, naming_template, identified_info_template
		FROM work_flow_eventtemplate
		WHERE name = ? AND status = 'deployed'
		LIMIT 1`, eventType).Scan(
		&r.ID, &r.Name, &r.DataSchema, &r.RelatedFlowTemplates,
		&r.NamingTemplate, &r.IdentifiedInfoTemplate,
	)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("no DEPLOYED event template for event_type=%q", eventType)
	}
	if err != nil {
		return nil, fmt.Errorf("getDeployedEventTemplate: %w", err)
	}
	return &lf.EventTemplate{
		ID:                     r.ID,
		Name:                   r.Name,
		DataSchema:             r.DataSchema,
		RelatedFlowTemplates:   r.RelatedFlowTemplates,
		NamingTemplate:         r.NamingTemplate,
		IdentifiedInfoTemplate: r.IdentifiedInfoTemplate,
	}, nil
}

// renderEventNamingTemplate replaces {{$Event.data["key"]}} placeholders with
// values from data. Mirrors Python's EventTemplate.render_template.
func renderEventNamingTemplate(tmpl string, data map[string]any) (string, error) {
	var renderErr error
	result := eventDataRe.ReplaceAllStringFunc(tmpl, func(match string) string {
		sub := eventDataRe.FindStringSubmatch(match)
		key := sub[1]
		val, ok := data[key]
		if !ok {
			renderErr = fmt.Errorf("template key %q not found in event data", key)
			return match
		}
		return fmt.Sprintf("%v", val)
	})
	if renderErr != nil {
		return "", renderErr
	}
	return result, nil
}

// findEventWithActiveWorkflows returns the ID of an existing Event with the
// given name+identifiedInfo that still has at least one non-terminal workflow.
// Returns 0 if none found. Must be called inside a transaction (db is a *sql.Tx).
//
// The first query uses FOR UPDATE so that:
//   - If a matching event row exists, it is locked (prevents concurrent status changes).
//   - If no row exists, MySQL acquires a gap lock on idx_event_name_info, preventing
//     any concurrent transaction from inserting a row with the same (name, identifiedInfo)
//     until our transaction commits. This closes the phantom-read window that would allow
//     two pods to both see "no existing event" and both create duplicate events.
func findEventWithActiveWorkflows(ctx context.Context, db dbExec, name, identifiedInfo string) (int64, error) {
	// Step 1: lock the event row (or its index gap if it doesn't exist yet).
	var eventID int64
	err := db.QueryRowContext(ctx, `
		SELECT id FROM work_flow_event
		WHERE name = ? AND identified_info = ?
		LIMIT 1 FOR UPDATE`, name, identifiedInfo).Scan(&eventID)
	if err == sql.ErrNoRows {
		return 0, nil // gap lock held — concurrent insert with same key will block until our tx commits
	}
	if err != nil {
		return 0, fmt.Errorf("findEventWithActiveWorkflows lock: %w", err)
	}

	// Step 2: event row exists — check whether it has a non-terminal workflow.
	var wfID int64
	err = db.QueryRowContext(ctx, `
		SELECT id FROM work_flow_workflow
		WHERE event_id = ?
		  AND status NOT IN ('good_end','bad_end','canceled_end','error_terminated','not_match')
		LIMIT 1`, eventID).Scan(&wfID)
	if err == sql.ErrNoRows {
		return 0, nil // event exists but all workflows are terminal — new operation allowed
	}
	if err != nil {
		return 0, fmt.Errorf("findEventWithActiveWorkflows workflow check: %w", err)
	}
	return eventID, nil
}

// insertEventTx inserts a work_flow_event row using db (tx or pool) and returns the new ID.
func insertEventTx(ctx context.Context, db dbExec, req *lf.CreateEventRequest) (int64, error) {
	now := time.Now()
	result, err := db.ExecContext(ctx,
		`INSERT INTO work_flow_event (name, identified_info, validated_data, event_type, created_at, last_updated)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		req.Name, req.IdentifiedInfo, req.ValidatedData, req.EventType, now, now,
	)
	if err != nil {
		return 0, fmt.Errorf("insertEventTx: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("insertEventTx last insert id: %w", err)
	}
	return id, nil
}

// triggerRelatedFlows creates one READY Workflow for each WorkflowTemplate name
// listed in relatedFlowTemplatesJSON that is DEPLOYED and enabled.
// Returns the ID of the first workflow created (0 if none). db can be a *sql.Tx or *sql.DB.
func triggerRelatedFlows(ctx context.Context, db dbExec, relatedFlowTemplatesJSON string, eventID int64) (int64, error) {
	var names []string
	if relatedFlowTemplatesJSON != "" && relatedFlowTemplatesJSON != "[]" {
		if err := json.Unmarshal([]byte(relatedFlowTemplatesJSON), &names); err != nil {
			return 0, fmt.Errorf("triggerRelatedFlows: parse related_flow_templates: %w", err)
		}
	}
	if len(names) == 0 {
		log.Printf("rpci: event id=%d has no related flow templates — no workflow created", eventID)
		return 0, nil
	}
	var firstWorkflowID int64
	for _, name := range names {
		tplID, err := getDeployedEnabledWorkflowTemplateID(ctx, db, name)
		if err != nil {
			log.Printf("rpci: skip flow template %q: %v", name, err)
			continue
		}
		wfID, err := insertWorkflowTx(ctx, db, &lf.CreateWorkflowRequest{
			EventID:        eventID,
			FlowTemplateID: tplID,
		})
		if err != nil {
			return firstWorkflowID, fmt.Errorf("triggerRelatedFlows: create workflow for template %q: %w", name, err)
		}
		log.Printf("rpci: created workflow id=%d for event id=%d template=%q", wfID, eventID, name)
		if firstWorkflowID == 0 {
			firstWorkflowID = wfID
		}
	}
	return firstWorkflowID, nil
}

// getDeployedEnabledWorkflowTemplateID returns the ID of the DEPLOYED+enabled
// WorkflowTemplate with the given name. db can be a *sql.Tx or *sql.DB.
func getDeployedEnabledWorkflowTemplateID(ctx context.Context, db dbExec, name string) (int64, error) {
	var id int64
	err := db.QueryRowContext(ctx, `
		SELECT id FROM work_flow_workflowtemplate
		WHERE name = ? AND status = 'deployed' AND is_enable = 1
		LIMIT 1`, name).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, fmt.Errorf("no DEPLOYED+enabled workflow template named %q", name)
	}
	if err != nil {
		return 0, fmt.Errorf("getDeployedEnabledWorkflowTemplateID: %w", err)
	}
	return id, nil
}

// insertWorkflowTx inserts a work_flow_workflow row in READY status using db (tx or pool)
// and returns the new ID.
func insertWorkflowTx(ctx context.Context, db dbExec, req *lf.CreateWorkflowRequest) (int64, error) {
	now := time.Now()
	result, err := db.ExecContext(ctx,
		`INSERT INTO work_flow_workflow (status, chains, stop, event_id, flow_template_id, duration, exit_info, created_at, last_updated)
		 VALUES (?, ?, 0, ?, ?, 0, '', ?, ?)`,
		lf.WorkflowStatusReady, "[]", req.EventID, req.FlowTemplateID, now, now,
	)
	if err != nil {
		return 0, fmt.Errorf("insertWorkflowTx: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("insertWorkflowTx last insert id: %w", err)
	}
	return id, nil
}
