package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"lighthouse-flow-go/rpci/engine/actions"
	"lighthouse-flow-go/rpci/engine/metrics"
	"lighthouse-flow-go/rpci/engine/notify"
	lf "lighthouse-flow-go/protos"
	"lighthouse-flow-go/rpci"
)

// ExecuteWorkflowTick runs one engine tick for a single workflow.
// It is safe to call concurrently across different workflows; each workflow
// is protected by a distributed lock acquired before this call.
//
// This mirrors Python engine.py → _handle_node() logic:
//  1. Determine current node (init first node if READY, retry same if OUTER_ERROR)
//  2. If next node is an end status → terminate workflow
//  3. Resolve inputs, call action
//  4. COLLECT returning nil → still waiting, no DB write
//  5. Success → save outputs, evaluate branches, advance chain
//  6. INNER_ERROR → ERROR_TERMINATED (permanent)
//  7. OUTER_ERROR → auto-retry up to MaxRetryCount, then ERROR_PAUSED
func ExecuteWorkflowTick(ctx context.Context, detail *lf.WorkflowDetail, server *rpci.Server, notifier *notify.Notifier, alerter *notify.WorkflowAlerter) error {
	wf := detail.Workflow
	startedAt := time.Now()

	// ── 1. Determine current node ────────────────────────────────────────────

	var currentNodeName string
	var isRetry bool

	if wf.Status == lf.WorkflowStatusReady {
		currentNodeName = detail.Template.FirstNodeName
		if currentNodeName == "" {
			return terminateError(ctx, server, notifier, alerter, detail, "template has no first_node_name")
		}
		// Init the first chain node.
		if err := initChainNode(ctx, server, detail, currentNodeName); err != nil {
			return err
		}
		// Re-fetch detail so chains is up-to-date.
		updated, err := server.GetWorkflowDetail(ctx, wf.ID)
		if err != nil {
			return err
		}
		detail = updated
		wf = detail.Workflow

		// Post the parent message now that the workflow is RUNNING.
		// This is called exactly once per workflow (only the first tick is READY).
		alerter.PostParent(ctx, detail, len(detail.TemplateNodes))
	}

	// For RUNNING workflows, examine the last chain node.
	if len(detail.Chains) == 0 {
		return terminateError(ctx, server, notifier, alerter, detail, "workflow RUNNING but chains is empty")
	}
	last := detail.Chains[len(detail.Chains)-1]

	switch last.Status {
	case lf.NodeStatusDone:
		currentNodeName = last.Next
	case lf.NodeStatusOuterError:
		if last.CurrentRetryCount >= lf.MaxRetryCount {
			errMsg := last.ErrorContexts[len(last.ErrorContexts)-1]["error"].(string)
			done := countDone(detail.Chains)
			alerter.UpdateParent(ctx, detail, lf.WorkflowStatusErrorPaused, errMsg, done, len(detail.TemplateNodes))
			return server.UpdateWorkflowStatus(ctx, wf.ID, lf.WorkflowStatusErrorPaused, errMsg, elapsed(startedAt))
		}
		currentNodeName = last.NodeName
		isRetry = true
	case lf.NodeStatusRunning, lf.NodeStatusWaitingForApprove:
		currentNodeName = last.NodeName
	case lf.NodeStatusInnerError:
		// Should not re-enter; just bail.
		return nil
	default:
		currentNodeName = last.NodeName
	}

	// ── 2. Check for end status ──────────────────────────────────────────────

	if lf.WorkflowEndStatuses[currentNodeName] {
		status := lf.NormalizeEndStatus(currentNodeName)
		done := countDone(detail.Chains)
		alerter.UpdateParent(ctx, detail, status, "", done, done)
		duration := elapsed(startedAt)
		return server.UpdateWorkflowStatus(ctx, wf.ID, status, "", duration)
	}

	// ── 3. Look up action ────────────────────────────────────────────────────

	tplNode, ok := detail.TemplateNodes[currentNodeName]
	if !ok {
		return terminateError(ctx, server, notifier, alerter, detail, fmt.Sprintf("node %q not found in template", currentNodeName))
	}
	actionName := tplNode.Action
	if lf.WorkflowEndStatuses[actionName] {
		status := lf.NormalizeEndStatus(actionName)
		done := countDone(detail.Chains)
		alerter.UpdateParent(ctx, detail, status, "", done, done)
		return server.UpdateWorkflowStatus(ctx, wf.ID, status, "", elapsed(startedAt))
	}

	actionFn, actionType, err := actions.GetAction(actionName)
	if err != nil {
		return terminateError(ctx, server, notifier, alerter, detail, err.Error())
	}

	// ── 4. Resolve inputs ────────────────────────────────────────────────────

	conn := detail.TemplateConns[currentNodeName]
	inputs, err := ResolveInputs(conn.InputExpressions, detail.Event, detail.Chains)
	if err != nil {
		return terminateError(ctx, server, notifier, alerter, detail, fmt.Sprintf("resolve inputs for %q: %v", currentNodeName, err))
	}

	// If retrying, inject retry count so the action can use it.
	if isRetry {
		inputs["_retry_count"] = last.CurrentRetryCount
	}

	// ── 5. Execute action ────────────────────────────────────────────────────

	outputs, actionErr := actionFn(ctx, inputs, detail)

	// COLLECT returning (nil, nil) means "still waiting" — do not post a thread
	// message on every poll tick; only post when the node actually completes.
	if actionType == actions.ActionTypeCollect && outputs == nil && actionErr == nil {
		metrics.CollectAttempts.WithLabelValues(actionName, "pending").Inc()
		return nil
	}

	// ── 6. Handle error ──────────────────────────────────────────────────────

	if actionErr != nil {
		return handleActionError(ctx, server, notifier, alerter, detail, currentNodeName, inputs, actionType, actionErr, isRetry, startedAt)
	}

	// ── 7. Success — advance chain ───────────────────────────────────────────

	if actionType == actions.ActionTypeCollect {
		metrics.CollectAttempts.WithLabelValues(actionName, "success").Inc()
	}
	return handleActionSuccess(ctx, server, notifier, alerter, detail, currentNodeName, inputs, outputs, startedAt)
}

// ── internal helpers ─────────────────────────────────────────────────────────

func initChainNode(ctx context.Context, server *rpci.Server, detail *lf.WorkflowDetail, nodeName string) error {
	node := lf.ChainNode{
		NodeIndex:     len(detail.Chains),
		NodeName:      nodeName,
		Status:        lf.NodeStatusRunning,
		StartAt:       time.Now().Format(time.RFC3339Nano),
		Inputs:        map[string]any{},
		Outputs:       map[string]any{},
		ErrorContexts: []map[string]any{},
	}
	chains := append(detail.Chains, node)
	chainsJSON, _ := json.Marshal(chains)
	if err := server.UpdateWorkflowChains(ctx, detail.Workflow.ID, string(chainsJSON)); err != nil {
		return err
	}
	return server.UpdateWorkflowStatus(ctx, detail.Workflow.ID, lf.WorkflowStatusRunning, "", 0)
}

func handleActionSuccess(
	ctx context.Context,
	server *rpci.Server,
	notifier *notify.Notifier,
	alerter *notify.WorkflowAlerter,
	detail *lf.WorkflowDetail,
	nodeName string,
	inputs map[string]any,
	outputs map[string]any,
	startedAt time.Time,
) error {
	now := time.Now().Format(time.RFC3339Nano)
	chains := detail.Chains
	// After RetryFromNode the current node may have been truncated from the chain.
	// Append it so branch evaluation and output lookup can find it by name.
	if len(chains) == 0 || chains[len(chains)-1].NodeName != nodeName {
		chains = append(chains, lf.ChainNode{
			NodeIndex:     len(chains),
			NodeName:      nodeName,
			Status:        lf.NodeStatusRunning,
			StartAt:       startedAt.Format(time.RFC3339Nano),
			Inputs:        map[string]any{},
			Outputs:       map[string]any{},
			ErrorContexts: []map[string]any{},
		})
	}
	last := &chains[len(chains)-1]
	last.Status = lf.NodeStatusDone
	last.Inputs = inputs
	last.Outputs = outputs
	last.EndAt = now

	// Observe node execution duration for the successful action.
	actionName := detail.TemplateNodes[nodeName].Action
	metrics.NodeExecDuration.WithLabelValues(actionName, "done").Observe(time.Since(startedAt).Seconds())

	// Step counts for Slack progress display.
	total := len(detail.TemplateNodes)
	done := countDone(chains)

	// Post thread reply for this completed node.
	alerter.PostNodeStep(ctx, detail.Workflow.ID, last.NodeIndex, total, nodeName, actionName, "done", inputs, outputs, "")

	// Evaluate condition branches to find next node.
	conn := detail.TemplateConns[nodeName]
	nextNode, description, err := evaluateBranches(conn.ConditionBranches, detail.Event, chains)
	if err != nil {
		return terminateError(ctx, server, notifier, alerter, detail, fmt.Sprintf("branch evaluation for %q: %v", nodeName, err))
	}
	last.Next = nextNode
	last.Description = description

	// If next is an end status, update parent to terminal and terminate.
	// At completion done==actual steps run; pass done,done so header shows [8/8] not [8/10].
	if lf.WorkflowEndStatuses[nextNode] {
		status := lf.NormalizeEndStatus(nextNode)
		chainsJSON, _ := json.Marshal(chains)
		if err := server.UpdateWorkflowChains(ctx, detail.Workflow.ID, string(chainsJSON)); err != nil {
			return err
		}
		metrics.WorkflowsProcessed.WithLabelValues(status, detail.Template.Name).Inc()
		alerter.UpdateParent(ctx, detail, status, "", done, done)
		return server.UpdateWorkflowStatus(ctx, detail.Workflow.ID, status, "", elapsed(startedAt))
	}

	// Non-terminal: update parent with current progress so [X/N] advances live.
	alerter.UpdateParent(ctx, detail, "", "", done, total)

	// Append next node to chain.
	nextChainNode := lf.ChainNode{
		NodeIndex:     len(chains),
		NodeName:      nextNode,
		Status:        lf.NodeStatusRunning,
		StartAt:       now,
		Inputs:        map[string]any{},
		Outputs:       map[string]any{},
		ErrorContexts: []map[string]any{},
	}
	chains = append(chains, nextChainNode)

	chainsJSON, _ := json.Marshal(chains)
	return server.UpdateWorkflowChains(ctx, detail.Workflow.ID, string(chainsJSON))
}

func handleActionError(
	ctx context.Context,
	server *rpci.Server,
	notifier *notify.Notifier,
	alerter *notify.WorkflowAlerter,
	detail *lf.WorkflowDetail,
	nodeName string,
	inputs map[string]any,
	actionType actions.ActionType,
	actionErr error,
	_ bool, // isRetry — reserved for future use
	startedAt time.Time,
) error {
	wfID := detail.Workflow.ID
	log.Printf("engine: workflow %d node %q action error: %v", wfID, nodeName, actionErr)

	actionName := detail.TemplateNodes[nodeName].Action
	metrics.NodeExecDuration.WithLabelValues(nodeName, "outer_error").Observe(time.Since(startedAt).Seconds())

	chains := detail.Chains
	// After RetryFromNode the current node may have been truncated from the chain.
	// Append it so the error is recorded against the correct node.
	if len(chains) == 0 || chains[len(chains)-1].NodeName != nodeName {
		chains = append(chains, lf.ChainNode{
			NodeIndex:     len(chains),
			NodeName:      nodeName,
			Status:        lf.NodeStatusRunning,
			StartAt:       startedAt.Format(time.RFC3339Nano),
			Inputs:        map[string]any{},
			Outputs:       map[string]any{},
			ErrorContexts: []map[string]any{},
		})
	}
	last := &chains[len(chains)-1]
	last.Inputs = inputs

	total := len(detail.TemplateNodes)
	done := countDone(chains)

	errCtx := map[string]any{
		"error":       actionErr.Error(),
		"node_name":   nodeName,
		"failed_at":   time.Now().Format(time.RFC3339Nano),
		"retry_count": last.CurrentRetryCount,
	}

	// COLLECT action errors go directly to ERROR_PAUSED (no auto-retry).
	if actionType == actions.ActionTypeCollect {
		metrics.CollectAttempts.WithLabelValues(actionName, "error").Inc()
		last.Status = lf.NodeStatusOuterError
		last.ErrorContexts = append(last.ErrorContexts, errCtx)
		chainsJSON, _ := json.Marshal(chains)
		if err := server.UpdateWorkflowChains(ctx, wfID, string(chainsJSON)); err != nil {
			return err
		}
		metrics.WorkflowsProcessed.WithLabelValues(lf.WorkflowStatusErrorPaused, detail.Template.Name).Inc()
		alerter.PostNodeStep(ctx, wfID, last.NodeIndex, total, nodeName, actionName, "error", inputs, nil, actionErr.Error())
		if alertErr := notifier.SendAlert(ctx, notify.AlertPayload{
			Title:        "Workflow ERROR_PAUSED",
			Level:        notify.AlertError,
			WorkflowID:   wfID,
			NodeName:     nodeName,
			TemplateName: detail.Template.Name,
			ErrorMessage: actionErr.Error(),
			ExtraFields:  eventExtraFields(detail, inputs),
		}); alertErr != nil {
			log.Printf("engine: SendAlert workflow %d: %v", wfID, alertErr)
		}
		alerter.UpdateParent(ctx, detail, lf.WorkflowStatusErrorPaused, actionErr.Error(), done, total)
		return server.UpdateWorkflowStatus(ctx, wfID, lf.WorkflowStatusErrorPaused, actionErr.Error(), elapsed(startedAt))
	}

	// TRIGGER action: OUTER_ERROR with auto-retry.
	last.Status = lf.NodeStatusOuterError
	last.CurrentRetryCount++
	last.ErrorContexts = append(last.ErrorContexts, errCtx)

	chainsJSON, _ := json.Marshal(chains)
	if err := server.UpdateWorkflowChains(ctx, wfID, string(chainsJSON)); err != nil {
		return err
	}

	if last.CurrentRetryCount >= lf.MaxRetryCount {
		metrics.WorkflowsProcessed.WithLabelValues(lf.WorkflowStatusErrorPaused, detail.Template.Name).Inc()
		alerter.PostNodeStep(ctx, wfID, last.NodeIndex, total, nodeName, actionName, "error", inputs, nil, actionErr.Error())
		if alertErr := notifier.SendAlert(ctx, notify.AlertPayload{
			Title:        "Workflow ERROR_PAUSED",
			Level:        notify.AlertError,
			WorkflowID:   wfID,
			NodeName:     nodeName,
			TemplateName: detail.Template.Name,
			ErrorMessage: actionErr.Error(),
			ExtraFields:  eventExtraFields(detail, inputs),
		}); alertErr != nil {
			log.Printf("engine: SendAlert workflow %d: %v", wfID, alertErr)
		}
		alerter.UpdateParent(ctx, detail, lf.WorkflowStatusErrorPaused, actionErr.Error(), done, total)
		return server.UpdateWorkflowStatus(ctx, wfID, lf.WorkflowStatusErrorPaused, actionErr.Error(), elapsed(startedAt))
	}

	// Still within retry budget — post error step + warn alert, no parent update yet.
	alerter.PostNodeStep(ctx, wfID, last.NodeIndex, total, nodeName, actionName, "error", inputs, nil, actionErr.Error())
	if alertErr := notifier.SendAlert(ctx, notify.AlertPayload{
		Title:        fmt.Sprintf("Workflow OUTER_ERROR retry %d/%d", last.CurrentRetryCount, lf.MaxRetryCount),
		Level:        notify.AlertWarn,
		WorkflowID:   wfID,
		NodeName:     nodeName,
		TemplateName: detail.Template.Name,
		ErrorMessage: actionErr.Error(),
		ExtraFields:  eventExtraFields(detail, inputs),
	}); alertErr != nil {
		log.Printf("engine: SendAlert workflow %d: %v", wfID, alertErr)
	}
	return nil
}

// evaluateBranches finds the first condition branch that evaluates to true.
func evaluateBranches(branches []lf.ConditionBranch, event *lf.Event, chains []lf.ChainNode) (nextNode, description string, err error) {
	for _, b := range branches {
		matched, err := EvaluateCondition(b.Condition, event, chains)
		if err != nil {
			return "", "", err
		}
		if matched {
			return b.Next, b.Description, nil
		}
	}
	return lf.WorkflowStatusNotMatch, "", nil
}

// terminateError marks a workflow ERROR_TERMINATED, updates the parent Slack
// message, and logs the reason.
func terminateError(ctx context.Context, server *rpci.Server, notifier *notify.Notifier, alerter *notify.WorkflowAlerter, detail *lf.WorkflowDetail, reason string) error {
	wfID := detail.Workflow.ID
	log.Printf("engine: workflow %d ERROR_TERMINATED: %s", wfID, reason)
	metrics.WorkflowsProcessed.WithLabelValues(lf.WorkflowStatusErrorTerminated, detail.Template.Name).Inc()
	if alertErr := notifier.SendAlert(ctx, notify.AlertPayload{
		Title:        "Workflow ERROR_TERMINATED",
		Level:        notify.AlertError,
		WorkflowID:   wfID,
		TemplateName: detail.Template.Name,
		ErrorMessage: reason,
	}); alertErr != nil {
		log.Printf("engine: SendAlert workflow %d: %v", wfID, alertErr)
	}
	done := countDone(detail.Chains)
	alerter.UpdateParent(ctx, detail, lf.WorkflowStatusErrorTerminated, reason, done, done)
	return server.UpdateWorkflowStatus(ctx, wfID, lf.WorkflowStatusErrorTerminated, reason, 0)
}

func elapsed(since time.Time) int64 {
	return int64(time.Since(since).Seconds())
}

// countDone returns the number of chain nodes with status "done".
func countDone(chains []lf.ChainNode) int {
	n := 0
	for _, c := range chains {
		if c.Status == lf.NodeStatusDone {
			n++
		}
	}
	return n
}

// eventExtraFields extracts key-value pairs from a workflow's event ValidatedData
// for inclusion in Slack alert Block Kit messages.
func eventExtraFields(detail *lf.WorkflowDetail, inputs map[string]any) [][2]string {
	if detail == nil || detail.Event == nil || detail.Event.ValidatedData == "" {
		return nil
	}
	var vd map[string]any
	if err := json.Unmarshal([]byte(detail.Event.ValidatedData), &vd); err != nil {
		return nil
	}

	ordered := []struct{ label, key string }{
		{"ZTO Record ID", "zto_maintenance_record_id"},
		{"Network", "network_name"},
		{"Device Type", "device_type"},
		{"Region", "region"},
		{"Hostname", "hostname"},
		{"Cert Name", "cert_name"},
		{"Expire Time", "expire_time"},
		{"Requester", "requester"},
	}

	var fields [][2]string
	for _, f := range ordered {
		v, ok := vd[f.key]
		if !ok {
			continue
		}
		s := fmt.Sprintf("%v", v)
		if len(s) > 200 {
			continue
		}
		fields = append(fields, [2]string{f.label, s})
	}

	if tid, ok := inputs["task_id"]; ok && tid != nil {
		if s := fmt.Sprintf("%v", tid); len(s) <= 200 {
			fields = append(fields, [2]string{"task_id", s})
		}
	}

	return fields
}
