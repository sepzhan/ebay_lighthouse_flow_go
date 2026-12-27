package actions

import (
	"context"
	"fmt"

	lf "lighthouse-flow-go/protos"
)

func init() {
	RegisterAction("noop", ActionTypeTrigger, noopAction)
	RegisterAction("wait_for_approve_or_reject", ActionTypeTrigger, waitForApproveOrReject)
}

// noopAction immediately returns success — used for testing engine flow end-to-end.
func noopAction(_ context.Context, _ map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	return map[string]any{"status": "ok"}, nil
}

// waitForApproveOrReject pauses the workflow at this node.
// The engine executor handles the WAITING_FOR_APPROVE node status; this action
// checks whether a NodeOperation has been submitted and returns the result if so.
// Returns nil to signal "still waiting" when no operation exists yet.
func waitForApproveOrReject(ctx context.Context, inputs map[string]any, flow *lf.WorkflowDetail) (map[string]any, error) {
	nodeIndex, ok := inputs["node_index"]
	if !ok {
		return nil, fmt.Errorf("wait_for_approve_or_reject: missing node_index input")
	}

	idx, ok := nodeIndex.(float64)
	if !ok {
		return nil, fmt.Errorf("wait_for_approve_or_reject: node_index must be a number")
	}

	// Check the last chain node — if its status is WAITING_FOR_APPROVE we need to
	// look for a NodeOperation. That lookup is done in the executor which has DB access;
	// here we just signal "still waiting" so the executor knows to check.
	_ = int(idx)
	return nil, nil
}
