package drivers

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"lighthouse-flow-go/rpci/engine/actions"
	lf "lighthouse-flow-go/protos"
)

// RegisterLocalTaskActions registers suspend_for_minutes actions.
// Call from main.go after the DB connection is ready.
func RegisterLocalTaskActions(db *sql.DB) {
	actions.RegisterAction("suspend_for_minutes__start", actions.ActionTypeTrigger, makeSuspendStart(db))
	actions.RegisterAction("suspend_for_minutes__end", actions.ActionTypeCollect, makeSuspendEnd(db))
}

// suspend_for_minutes__start sets resume_at on the workflow to NOW() + N minutes,
// which causes the engine to skip the workflow until that time arrives.
func makeSuspendStart(db *sql.DB) actions.ActionFunc {
	return func(ctx context.Context, inputs map[string]any, detail *lf.WorkflowDetail) (map[string]any, error) {
		minutes, err := toInt(inputs["minutes"])
		if err != nil {
			return nil, fmt.Errorf("suspend_for_minutes__start: invalid minutes: %w", err)
		}

		resumeAt := time.Now().Add(time.Duration(minutes) * time.Minute)
		_, err = db.ExecContext(ctx,
			`UPDATE work_flow_workflow SET resume_at=?, last_updated=? WHERE id=?`,
			resumeAt, time.Now(), detail.Workflow.ID,
		)
		if err != nil {
			return nil, fmt.Errorf("suspend_for_minutes__start: set resume_at: %w", err)
		}
		// "done" is a sentinel task_id that collect_result_by_task_id and
		// check_if_task_done_with_succeed recognise without hitting any external service.
		// Required because nodes like suspend_for_20_minutes__start and
		// start_to_wait_10_minutes have condition branches that check task_id != None.
		return map[string]any{"task_id": "done", "status": "ok"}, nil
	}
}

// suspend_for_minutes__end is a COLLECT action that returns success once resume_at
// has passed. In practice the engine filter (resume_at IS NULL OR resume_at <= NOW())
// ensures this action is only called when it's already time; the DB check is defensive.
func makeSuspendEnd(db *sql.DB) actions.ActionFunc {
	return func(ctx context.Context, _ map[string]any, detail *lf.WorkflowDetail) (map[string]any, error) {
		var resumeAt sql.NullTime
		err := db.QueryRowContext(ctx,
			`SELECT resume_at FROM work_flow_workflow WHERE id=?`,
			detail.Workflow.ID,
		).Scan(&resumeAt)
		if err != nil {
			return nil, fmt.Errorf("suspend_for_minutes__end: query resume_at: %w", err)
		}

		if resumeAt.Valid && resumeAt.Time.After(time.Now()) {
			return nil, nil // still suspended
		}
		return map[string]any{"status": "SUCCESS"}, nil
	}
}

// toInt converts an any (float64 from JSON or int variants) to int.
func toInt(v any) (int, error) {
	switch n := v.(type) {
	case int:
		return n, nil
	case int64:
		return int(n), nil
	case float64:
		return int(n), nil
	case nil:
		return 0, fmt.Errorf("missing value")
	default:
		return 0, fmt.Errorf("unexpected type %T", v)
	}
}
