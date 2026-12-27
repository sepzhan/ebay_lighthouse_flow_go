package rpci

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	lf "lighthouse-flow-go/protos"
	"lighthouse-flow-go/rpci/store/event"
	"lighthouse-flow-go/rpci/store/node"
	"lighthouse-flow-go/rpci/store/workflow"
	"lighthouse-flow-go/rpci/store/zto"
)

// dbExec is satisfied by both *sql.DB and *sql.Tx.
// Pass it to any helper that must work inside or outside a transaction.
type dbExec interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// withTx runs fn inside a transaction, rolling back automatically on error.
func (s *Server) withTx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback() // no-op after Commit
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

type Server struct {
	db *sql.DB
}

func New(db *sql.DB) *Server {
	return &Server{db: db}
}

// ── db helpers (used by intake.go) ────────────────────────────────────────────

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

func buildPlaceholders(n int) string {
	if n == 0 {
		return ""
	}
	out := make([]byte, 0, n*2-1)
	for i := 0; i < n; i++ {
		if i > 0 {
			out = append(out, ',')
		}
		out = append(out, '?')
	}
	return string(out)
}

// ── event ──────────────────────────────────────────────────────────────────────

func (s *Server) ListEvents(ctx context.Context, id int64, eventType string) (*lf.ListEventsResponse, error) {
	return event.List(ctx, s.db, id, eventType)
}

func (s *Server) CreateEvent(ctx context.Context, req *lf.CreateEventRequest) (*lf.Event, error) {
	return event.Create(ctx, s.db, req)
}

func (s *Server) ListEventTemplates(ctx context.Context, id int64, status string) (*lf.ListEventTemplatesResponse, error) {
	return event.ListTemplates(ctx, s.db, id, status)
}

func (s *Server) CreateEventTemplate(ctx context.Context, req *lf.CreateEventTemplateRequest) (*lf.EventTemplate, error) {
	return event.CreateTemplate(ctx, s.db, req)
}

// ── workflow ───────────────────────────────────────────────────────────────────

func (s *Server) ListWorkflows(ctx context.Context, id int64, status string) (*lf.ListWorkflowsResponse, error) {
	return workflow.List(ctx, s.db, id, status)
}

func (s *Server) CreateWorkflow(ctx context.Context, req *lf.CreateWorkflowRequest) (*lf.Workflow, error) {
	return workflow.Create(ctx, s.db, req)
}

func (s *Server) GetWorkflowsByStatus(ctx context.Context, status string) ([]*lf.Workflow, error) {
	return workflow.GetByStatus(ctx, s.db, status)
}

func (s *Server) UpdateWorkflowStatus(ctx context.Context, id int64, status, exitInfo string, duration int64) error {
	return workflow.UpdateStatus(ctx, s.db, id, status, exitInfo, duration)
}

func (s *Server) UpdateWorkflowChains(ctx context.Context, id int64, chainsJSON string) error {
	return workflow.UpdateChains(ctx, s.db, id, chainsJSON)
}

func (s *Server) GetWorkflowDetail(ctx context.Context, workflowID int64) (*lf.WorkflowDetail, error) {
	return workflow.GetDetail(ctx, s.db, workflowID)
}

func (s *Server) RetryWorkflowFromNode(ctx context.Context, workflowID int64, nodeIndex int) error {
	return workflow.RetryFromNode(ctx, s.db, workflowID, nodeIndex)
}

func (s *Server) SetResumeAt(ctx context.Context, workflowID int64, resumeAt time.Time) error {
	return workflow.SetResumeAt(ctx, s.db, workflowID, resumeAt)
}

func (s *Server) ListWorkflowTemplates(ctx context.Context, id int64, status string) (*lf.ListWorkflowTemplatesResponse, error) {
	return workflow.ListTemplates(ctx, s.db, id, status)
}

func (s *Server) CreateWorkflowTemplate(ctx context.Context, req *lf.CreateWorkflowTemplateRequest) (*lf.WorkflowTemplate, error) {
	return workflow.CreateTemplate(ctx, s.db, req)
}

func (s *Server) UpdateWorkflowTemplate(ctx context.Context, id int64, req *lf.UpdateWorkflowTemplateRequest) (*lf.WorkflowTemplate, error) {
	return workflow.UpdateTemplate(ctx, s.db, id, req)
}

func (s *Server) DeleteWorkflowTemplate(ctx context.Context, id int64) error {
	return workflow.DeleteTemplate(ctx, s.db, id)
}

// ── node ───────────────────────────────────────────────────────────────────────

func (s *Server) ListNodes(ctx context.Context, id int64, action string) (*lf.ListNodesResponse, error) {
	return node.List(ctx, s.db, id, action)
}

func (s *Server) CreateNode(ctx context.Context, req *lf.CreateNodeRequest) (*lf.Node, error) {
	return node.Create(ctx, s.db, req)
}

func (s *Server) ListNodeOperations(ctx context.Context, id, workflowID int64, status string) (*lf.ListNodeOperationsResponse, error) {
	return node.ListOperations(ctx, s.db, id, workflowID, status)
}

func (s *Server) CreateNodeOperation(ctx context.Context, req *lf.CreateNodeOperationRequest) (*lf.NodeOperation, error) {
	return node.CreateOperation(ctx, s.db, req)
}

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

// ── zto ────────────────────────────────────────────────────────────────────────

func (s *Server) ListZtoMaintenanceRecords(ctx context.Context, id int64) (*lf.ListZtoMaintenanceRecordsResponse, error) {
	return zto.List(ctx, s.db, id)
}

func (s *Server) CreateZtoMaintenanceRecord(ctx context.Context, req *lf.CreateZtoMaintenanceRecordRequest) (*lf.ZtoMaintenanceRecord, error) {
	return zto.Create(ctx, s.db, req)
}

func (s *Server) UpdateZtoMaintenanceRecord(ctx context.Context, id int64, req *lf.UpdateZtoMaintenanceRecordRequest) (*lf.ZtoMaintenanceRecord, error) {
	return zto.Update(ctx, s.db, id, req)
}

func (s *Server) SetZtoMaintenanceWorkflowAndEvent(ctx context.Context, recordID, workflowID, eventID int64, isMist bool) error {
	return zto.SetWorkflowAndEvent(ctx, s.db, recordID, workflowID, eventID, isMist)
}

func (s *Server) GetDueZtoMaintenanceRecords(ctx context.Context) ([]DueMaintenancePlan, error) {
	plans, err := zto.GetDueRecords(ctx, s.db)
	if err != nil {
		return nil, err
	}
	// Convert zto.DueMaintenancePlan → rpci.DueMaintenancePlan
	out := make([]DueMaintenancePlan, len(plans))
	for i, p := range plans {
		out[i] = DueMaintenancePlan{
			ID:                    p.ID,
			NetworkName:           p.NetworkName,
			Region:                p.Region,
			PlanStartAt:           p.PlanStartAt,
			PlanEndAt:             p.PlanEndAt,
			DeviceType:            p.DeviceType,
			DeviceName:            p.DeviceName,
			Requester:             p.Requester,
			BusinessJustification: p.BusinessJustification,
		}
	}
	return out, nil
}
