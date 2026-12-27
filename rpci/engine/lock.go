package engine

import (
	"context"
	"database/sql"
	"fmt"
)

// TryLock attempts a non-blocking MySQL advisory lock on key "wf_engine_{workflowID}".
// Returns (acquired, release, error). If acquired is false, another instance holds the lock
// and the caller should skip this workflow without calling release.
//
// MySQL GET_LOCK with timeout=0 means: try once, return immediately.
// The lock is automatically released if the DB connection drops.
//
// IMPORTANT: GET_LOCK/RELEASE_LOCK are session-scoped in MySQL — both calls must run on
// the exact same connection. We use db.Conn() to pin a dedicated connection for the
// lifetime of the lock so that release() is guaranteed to work even when called from a
// different goroutine (e.g. the worker pool) than the one that acquired the lock.
func TryLock(ctx context.Context, db *sql.DB, workflowID int64) (bool, func(), error) {
	key := fmt.Sprintf("wf_engine_%d", workflowID)

	// Acquire a dedicated connection that is removed from the pool until conn.Close().
	// This ensures GET_LOCK and RELEASE_LOCK always run on the same MySQL session.
	conn, err := db.Conn(ctx)
	if err != nil {
		return false, nil, fmt.Errorf("TryLock Conn id=%d: %w", workflowID, err)
	}

	var result sql.NullInt64
	if err := conn.QueryRowContext(ctx, "SELECT GET_LOCK(?, 0)", key).Scan(&result); err != nil {
		conn.Close() //nolint:errcheck
		return false, nil, fmt.Errorf("TryLock GET_LOCK id=%d: %w", workflowID, err)
	}

	if !result.Valid || result.Int64 != 1 {
		conn.Close() //nolint:errcheck
		return false, nil, nil
	}

	release := func() {
		conn.ExecContext(context.Background(), "SELECT RELEASE_LOCK(?)", key) //nolint:errcheck
		conn.Close()                                                           //nolint:errcheck
	}
	return true, release, nil
}
