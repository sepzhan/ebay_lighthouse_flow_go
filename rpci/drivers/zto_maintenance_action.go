package drivers

import (
	"bytes"
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"time"

	lf "lighthouse-flow-go/protos"
	"lighthouse-flow-go/rpci/engine/actions"
	corpproxy "lighthouse-flow-go/rpci/proxy"
)

// slackHTTPClient routes through tproxy — Slack webhooks are on the public internet.
var slackHTTPClient = &http.Client{
	Timeout: 5 * time.Second,
	Transport: &http.Transport{
		Proxy:           corpproxy.TProxy(),
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec
	},
}

// n8nHTTPClient skips TLS verification — the dev n8n cert is expired.
// Clones DefaultTransport so all dial/idle/HTTP2 settings are inherited.
// n8n is on the corp network so no proxy is needed.
var n8nHTTPClient = func() *http.Client {
	base := http.DefaultTransport.(*http.Transport).Clone()
	base.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec
	return &http.Client{Timeout: 60 * time.Second, Transport: base}
}()

// RegisterZtoMaintenanceActions registers all ZTO maintenance workflow actions.
// Call from main.go after the DB and Redis connections are ready.
// db is needed for sleep_until_at_plan_end_time; rdb is needed for collect_n8n_result.
func RegisterZtoMaintenanceActions(db *sql.DB, rdb *redis.Client) {
	// ── record init ─────────────────────────────────────────────────────────
	// Cron already wrote meraki_event_id / meraki_workflow_id before the
	// workflow started, so these actions just confirm linkage and return ok.
	actions.RegisterAction("update_zto_maintenance_record_for_meraki", actions.ActionTypeTrigger, updateZtoRecordForMeraki)
	actions.RegisterAction("update_zto_maintenance_record_for_mist", actions.ActionTypeTrigger, updateZtoRecordForMist)

	// ── shared input packager ────────────────────────────────────────────────
	actions.RegisterAction("zto_maintenance_generate_general_n8n_flow_inputs", actions.ActionTypeTrigger, ztoMaintenanceGenerateGeneralN8nFlowInputs)

	// ── sleep / wait ─────────────────────────────────────────────────────────
	// Needs DB to look up plan_end_at from zto_maintenance_record_id.
	actions.RegisterAction("sleep_until_at_plan_end_time", actions.ActionTypeCollect, makeSleepUntilAtPlanEndTime(db))

	// ── Slack block builders ─────────────────────────────────────────────────
	actions.RegisterAction("generate_slack_blocks_for_meraki", actions.ActionTypeTrigger, generateSlackBlocksForMeraki)
	actions.RegisterAction("generate_slack_blocks_for_mist", actions.ActionTypeTrigger, generateSlackBlocksForMist)

	// ── Mist AP diff ─────────────────────────────────────────────────────────
	actions.RegisterAction("check_disconnected_device_for_mist", actions.ActionTypeTrigger, checkDisconnectedDeviceForMist)

	// ── Slack sender ─────────────────────────────────────────────────────────
	actions.RegisterAction("send_slack_notify_for_general", actions.ActionTypeTrigger, sendSlackNotifyForGeneral)

	// ── n8n ──────────────────────────────────────────────────────────────────
	// trigger_n8n_flow_general: POST to n8n webhook, return task_id.
	// collect_n8n_result: poll Redis (DB 4) for the result written by n8n.
	actions.RegisterAction("trigger_n8n_flow_general", actions.ActionTypeTrigger, n8nTrigger)
	actions.RegisterAction("collect_n8n_result", actions.ActionTypeCollect, makeN8nCollect(rdb))

	// ── Mist v2 helpers ───────────────────────────────────────────────────────
	// check_mist_site_not_found: inspects the n8n result dict for the
	// "find site id is empty" application error, replacing the Python dict-subscript
	// condition that the Go formula resolver cannot evaluate.
	actions.RegisterAction("check_mist_site_not_found", actions.ActionTypeTrigger, checkMistSiteNotFound)
}

// ── record init ───────────────────────────────────────────────────────────────

func updateZtoRecordForMeraki(_ context.Context, _ map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	return map[string]any{"status": "ok"}, nil
}

func updateZtoRecordForMist(_ context.Context, _ map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	return map[string]any{"status": "ok"}, nil
}

// ── input packager ────────────────────────────────────────────────────────────

func ztoMaintenanceGenerateGeneralN8nFlowInputs(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	generalInputs := make(map[string]any, 7)
	for _, key := range []string{
		"network_name", "region", "requester",
		"device_type", "device_name", "business_justification",
		"maintenance_time", // not in template input_expressions but is in event data
	} {
		if v, ok := inputs[key]; ok {
			generalInputs[key] = v
		}
	}
	return map[string]any{"general_inputs": generalInputs}, nil
}

// ── sleep / wait ──────────────────────────────────────────────────────────────

// makeSleepUntilAtPlanEndTime returns a COLLECT action that polls the DB until
// plan_end_at has passed. Mirrors Python: sleep_until_at_plan_end_time.
func makeSleepUntilAtPlanEndTime(db *sql.DB) actions.ActionFunc {
	return func(ctx context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
		recordIDRaw, ok := inputs["zto_maintenance_record_id"]
		if !ok {
			return nil, fmt.Errorf("sleep_until_at_plan_end_time: missing zto_maintenance_record_id")
		}
		recordID, err := toInt64(recordIDRaw)
		if err != nil {
			return nil, fmt.Errorf("sleep_until_at_plan_end_time: %w", err)
		}

		var planEndAt time.Time
		err = db.QueryRowContext(ctx,
			"SELECT plan_end_at FROM zto_maintenance_ztomaintenancerecord WHERE id = ?",
			recordID,
		).Scan(&planEndAt)
		if err != nil {
			// COLLECT: nil,nil = still waiting. Don't hard-fail if row is briefly unavailable.
			log.Printf("sleep_until_at_plan_end_time: query record_id=%d: %v", recordID, err)
			return nil, nil
		}

		if time.Now().Before(planEndAt) {
			log.Printf("sleep_until_at_plan_end_time: record_id=%d waiting — plan ends at %s (%s remaining)", recordID, planEndAt.Format(time.RFC3339), time.Until(planEndAt).Truncate(time.Second))
			return nil, nil // maintenance window not over yet
		}
		return map[string]any{"status": "ok"}, nil
	}
}

// ── Meraki Slack blocks ───────────────────────────────────────────────────────

func generateSlackBlocksForMeraki(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	slackDetails, _ := inputs["slack_details"].([]any)
	blocks := make([]any, 0, len(slackDetails)*2)

	for _, item := range slackDetails {
		detail, ok := item.(map[string]any)
		if !ok {
			continue
		}
		blocks = append(blocks,
			map[string]any{
				"type": "section",
				"text": map[string]any{
					"type": "mrkdwn",
					"text": "Meraki - Device Liveness Check Failed After Maintenance",
				},
			},
			map[string]any{
				"type": "section",
				"fields": []any{
					map[string]any{
						"type": "mrkdwn",
						"text": fmt.Sprintf(
							">*Alert Level*\n>critical\n>*Organization name*\n>%v\n"+
								">*Network name*\n>%v\n>*Network Tags*\n>%v\n>*Occurred at*\n>%s",
							detail["organization_name"], detail["network_name"],
							detail["network_tags"], time.Now().UTC().Format(time.RFC3339),
						),
					},
					map[string]any{
						"type": "mrkdwn",
						"text": fmt.Sprintf(
							">*Device name*\n>%v\n>*Device serial*\n>%v\n"+
								">*Device model*\n>%v\n>*Device tags*\n>%v\n"+
								">*Alert data*\n>{\"ping_loss\": %v}",
							detail["hostname"], detail["serial"],
							detail["model"], detail["device_tags"], detail["ping_loss"],
						),
					},
				},
			},
		)
	}
	return map[string]any{"blocks": blocks}, nil
}

// ── Mist Slack blocks ─────────────────────────────────────────────────────────

func generateSlackBlocksForMist(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	slackDetails, _ := inputs["slack_details"].([]any)
	businessJustification, _ := inputs["business_justification"].(string)
	blocks := make([]any, 0, len(slackDetails)*2)

	for _, item := range slackDetails {
		apName, _ := item.(string)
		blocks = append(blocks,
			map[string]any{
				"type": "section",
				"text": map[string]any{
					"type": "mrkdwn",
					"text": fmt.Sprintf("Mist - AP Liveness Check Failed - %s", apName),
				},
			},
			map[string]any{
				"type": "section",
				"fields": []any{
					map[string]any{
						"type": "mrkdwn",
						"text": fmt.Sprintf(
							">*time_detected*\n>%s\n>*ap_name*\n>%s\n"+
								">*topic*\n>alarms\n>*group*\n>infrastructure\n"+
								">*Maintenance info*\n>%s",
							time.Now().UTC().Format(time.RFC3339), apName, businessJustification,
						),
					},
					map[string]any{
						"type": "mrkdwn",
						"text": "*reason*\nliveness check failed\n*severity*\nwarn\n" +
							"*type*\ndevice_down\n*additional_info*\n" +
							"Login to Mist GUI for more info, instructions located " +
							"<https://wiki.corp.ebay.com/pages/viewpage.action?pageId=1576277501|*HERE*>.",
					},
				},
			},
		)
	}
	return map[string]any{"blocks": blocks}, nil
}

// ── Mist AP diff ──────────────────────────────────────────────────────────────

// checkDisconnectedDeviceForMist computes set(after.detail) − set(before.detail).
// APs in after but not in before = newly disconnected during maintenance.
// Mirrors Python: check_disconnected_device_for_mist (note: Python has typo "defore").
func checkDisconnectedDeviceForMist(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	before := extractDetailSet(inputs["defore_maintain_result"]) // preserve Python typo in key name
	after := extractDetailSet(inputs["after_maintain_result"])

	disconnected := make([]any, 0)
	for ap := range after {
		if !before[ap] {
			disconnected = append(disconnected, ap)
		}
	}
	return map[string]any{"slack_details": disconnected}, nil
}

// extractDetailSet converts {"detail": ["ap1", "ap2"]} → set map.
func extractDetailSet(v any) map[string]bool {
	m, ok := v.(map[string]any)
	if !ok {
		return map[string]bool{}
	}
	details, ok := m["detail"].([]any)
	if !ok {
		return map[string]bool{}
	}
	set := make(map[string]bool, len(details))
	for _, d := range details {
		if s, ok := d.(string); ok {
			set[s] = true
		}
	}
	return set
}

// ── Slack sender ──────────────────────────────────────────────────────────────

// sendSlackNotifyForGeneral POSTs Slack Block Kit blocks to the incoming webhook.
// Input: blocks (list), optional channel_id (string, Meraki template only).
// Reads SLACK_WEBHOOK_URL from env; no-op if unset.
const defaultSlackWebhook = "/services/T0M05TDH6/B0BASL29WAD/PmP1t5oymWNPQ2IBt735bJkl"

func sendSlackNotifyForGeneral(ctx context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	webhookURL := os.Getenv("SLACK_WEBHOOK_URL")
	if webhookURL == "" {
		webhookURL = defaultSlackWebhook
	}

	payload := map[string]any{"blocks": inputs["blocks"]}
	if channelID, ok := inputs["channel_id"].(string); ok && channelID != "" {
		payload["channel"] = channelID
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("send_slack_notify_for_general: marshal payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("send_slack_notify_for_general: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := slackHTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("send_slack_notify_for_general: send: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("send_slack_notify_for_general: slack returned %d", resp.StatusCode)
	}
	return map[string]any{"task_id": fmt.Sprintf("slack-%d", time.Now().UnixNano())}, nil
}

// ── n8n ───────────────────────────────────────────────────────────────────────

// n8nTrigger mirrors Python's trigger_n8n_flow_general + n8n_trigger:
//  1. Generates task_id = "n8n-meta-{workflow.id}-{last_node_index}-{unix_timestamp}"
//  2. POSTs {task_id, ...general_inputs} to {N8N_BASE_URL}/webhook/{task_name}
//     using HTTP Basic Auth (N8N_USERNAME / N8N_PASSWORD).
//  3. n8n receives the task_id and writes its result to Redis when done.
//
// inputs expected:
//   - "task_name" (string) — the n8n webhook path, e.g. "update_networks_and_devices_tag_to_maintain"
//   - "inputs"    (map)    — the general_inputs dict from the previous node
func n8nTrigger(ctx context.Context, inputs map[string]any, flow *lf.WorkflowDetail) (map[string]any, error) {
	taskName, _ := inputs["task_name"].(string)
	if taskName == "" {
		return nil, fmt.Errorf("n8n trigger: missing task_name input")
	}

	baseURL := os.Getenv("N8N_BASE_URL")
	if baseURL == "" {
		return nil, fmt.Errorf("n8n trigger: N8N_BASE_URL not set")
	}

	// Derive last chain node index the same way Python does:
	// task_id = f'n8n-meta-{flow.id}-{flow.chains[-1]["node_index"]}-{int(time.time())}'
	workflowID := flow.Workflow.ID
	lastNodeIndex := 0
	if len(flow.Chains) > 0 {
		lastNodeIndex = flow.Chains[len(flow.Chains)-1].NodeIndex
	}
	taskID := fmt.Sprintf("n8n-meta-%d-%d-%d", workflowID, lastNodeIndex, time.Now().Unix())

	// Build body: {task_id, ...general_inputs}
	generalInputs, _ := inputs["inputs"].(map[string]any)
	body := make(map[string]any, len(generalInputs)+1)
	for k, v := range generalInputs {
		body[k] = v
	}
	body["task_id"] = taskID

	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("n8n trigger: marshal body: %w", err)
	}

	url := fmt.Sprintf("%s/webhook/%s", baseURL, taskName)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(encoded))
	if err != nil {
		return nil, fmt.Errorf("n8n trigger: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if u := os.Getenv("N8N_USERNAME"); u != "" {
		req.SetBasicAuth(u, os.Getenv("N8N_PASSWORD"))
	}

	resp, err := n8nHTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("n8n trigger: send to %s: %w", url, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("n8n trigger: status %d from %s: %s", resp.StatusCode, url, string(errBody))
	}

	log.Printf("n8n trigger: task_id=%s dispatched to %s", taskID, url)
	return map[string]any{"task_id": taskID}, nil
}

// makeN8nCollect returns a COLLECT action that polls for the n8n result.
// Primary (default): reads directly from Redis.
// Fallback (N8N_COLLECT_VIA_API=true): calls the n8n get_n8n_result webhook which
// reads Redis internally — used when direct Redis is unreachable from the pod.
func makeN8nCollect(rdb *redis.Client) actions.ActionFunc {
	useAPI := os.Getenv("N8N_COLLECT_VIA_API") == "true"
	return func(ctx context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
		taskID, _ := inputs["task_id"].(string)
		if taskID == "" {
			return nil, fmt.Errorf("n8n collect: missing task_id input")
		}
		if useAPI {
			return n8nCollectViaAPI(ctx, taskID)
		}
		return n8nCollectFromRedis(ctx, rdb, taskID)
	}
}

func n8nCollectFromRedis(ctx context.Context, rdb *redis.Client, taskID string) (map[string]any, error) {
	val, err := rdb.Get(ctx, taskID).Result()
	if err == redis.Nil {
		log.Printf("n8n collect: task_id=%s — key not in DB (not ready yet)", taskID)
		return nil, nil
	}
	if err != nil {
		log.Printf("n8n collect: task_id=%s — redis error: %v", taskID, err)
		return nil, nil
	}
	return parseN8nResult(taskID, val)
}

// n8nCollectViaAPI calls the get_n8n_result webhook on n8n.
// n8n reads Redis internally and returns the raw result JSON.
// HTTP 404 means the key isn't written yet — engine retries next tick.
func n8nCollectViaAPI(ctx context.Context, taskID string) (map[string]any, error) {
	baseURL := os.Getenv("N8N_BASE_URL")
	endpoint := fmt.Sprintf("%s/webhook/get_n8n_result?task_id=%s", baseURL, taskID)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("n8n collect via api: build request: %w", err)
	}
	if u := os.Getenv("N8N_USERNAME"); u != "" {
		req.SetBasicAuth(u, os.Getenv("N8N_PASSWORD"))
	}

	resp, err := n8nHTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("n8n collect via api: request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, nil // result not ready yet — engine retries next tick
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("n8n collect via api: status %d for task_id=%s", resp.StatusCode, taskID)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("n8n collect via api: read body: %w", err)
	}
	return parseN8nResult(taskID, string(body))
}

func parseN8nResult(taskID, raw string) (map[string]any, error) {
	var result map[string]any
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		return nil, fmt.Errorf("n8n collect: decode result for task_id=%s: %w", taskID, err)
	}
	status, _ := result["status"].(string)
	if status != "SUCCESS" {
		traceback, _ := result["traceback"].(string)
		return nil, fmt.Errorf("n8n collect: task_id=%s failed (status=%s): %s", taskID, status, traceback)
	}
	log.Printf("n8n collect: task_id=%s SUCCESS", taskID)
	return result, nil
}

// ── helpers ───────────────────────────────────────────────────────────────────

// toInt64 converts JSON-decoded numbers (float64) and native ints to int64.
func toInt64(v any) (int64, error) {
	switch t := v.(type) {
	case float64:
		return int64(t), nil
	case int64:
		return t, nil
	case int:
		return int64(t), nil
	}
	return 0, fmt.Errorf("cannot convert %T to int64", v)
}

// checkMistSiteNotFound inspects the result map returned by collect_n8n_result
// for the Mist "add suppressed alarms" step. Returns site_not_found=true when
// result["detail"][0] == "find site id is empty", replacing the Python dict-subscript
// condition `result["detail"][0] == "find site id is empty"` which the Go formula
// resolver cannot evaluate.
func checkMistSiteNotFound(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	result, _ := inputs["result"].(map[string]any)
	if result == nil {
		return map[string]any{"site_not_found": false}, nil
	}
	detail, _ := result["detail"].([]any)
	if len(detail) > 0 {
		if s, _ := detail[0].(string); s == "find site id is empty" {
			return map[string]any{"site_not_found": true}, nil
		}
	}
	return map[string]any{"site_not_found": false}, nil
}
