package notify

import (
	"bytes"
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	lf "lighthouse-flow-go/protos"
	corpproxy "lighthouse-flow-go/rpci/proxy"
)

const slackAPIBase = "https://slack.com/api"

// WorkflowAlerter posts workflow lifecycle messages to a Slack channel using the
// Web API (chat.postMessage / chat.update).
//
// Parent message: posted once when the workflow starts (READY → RUNNING).
// Thread replies: one per node execution — every node, success or error.
// Parent updates: in-place after every node so the progress counter [X/N] and
// status icon stay current. Terminal state flips the icon to ✅ / ⚠️ / 🔴.
type WorkflowAlerter struct {
	token   string
	channel string
	db      *sql.DB
	client  *http.Client
}

// NewWorkflowAlerter creates a WorkflowAlerter from environment variables.
// Returns nil (silent no-op) when SLACK_BOT_TOKEN or SLACK_WORKFLOWS_CHANNEL
// is not set.
func NewWorkflowAlerter(db *sql.DB) *WorkflowAlerter {
	token := os.Getenv("SLACK_BOT_TOKEN")
	channel := os.Getenv("SLACK_WORKFLOWS_CHANNEL")
	if token == "" || channel == "" {
		return nil
	}
	return &WorkflowAlerter{
		token:   token,
		channel: channel,
		db:      db,
		client: &http.Client{
			Timeout: 10 * time.Second,
			Transport: &http.Transport{
				Proxy:           corpproxy.TProxy(),
				TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec
			},
		},
	}
}

// PostParent posts the initial 🟡 parent message and records the thread_ts.
// totalSteps = len(detail.TemplateNodes) — drives the [0/N] progress display.
func (a *WorkflowAlerter) PostParent(ctx context.Context, detail *lf.WorkflowDetail, totalSteps int) {
	if a == nil {
		return
	}
	blocks := buildParentBlocks(detail, "", "", 0, totalSteps)
	var ts, channelID string
	var err error
	for attempt := 1; attempt <= 3; attempt++ {
		ts, channelID, err = a.postMessage(ctx, a.channel, "", blocks, parentFallback(detail))
		if err == nil {
			break
		}
		log.Printf("workflow_alerter: PostParent workflow %d attempt %d/3: %v", detail.Workflow.ID, attempt, err)
		if attempt < 3 {
			time.Sleep(time.Duration(attempt) * 2 * time.Second)
		}
	}
	if err != nil {
		log.Printf("workflow_alerter: PostParent workflow %d: all attempts failed, Slack silent for this workflow", detail.Workflow.ID)
		return
	}
	// Store the real channel ID (e.g. C01234567) so UpdateParent can use it for
	// chat.update, which requires channel ID — unlike chat.postMessage which accepts names.
	a.saveParent(ctx, detail.Workflow.ID, templateName(detail), channelID, ts)
}

// PostNodeStep posts a thread reply for one completed or failed node.
// nodeIndex is 0-based; totalSteps drives the "Step X / N" display.
func (a *WorkflowAlerter) PostNodeStep(
	ctx context.Context,
	workflowID int64,
	nodeIndex, totalSteps int,
	nodeName, action, nodeStatus string,
	inputs, outputs map[string]any,
	errMsg string,
) {
	if a == nil {
		return
	}
	threadTS := a.loadParentTS(ctx, workflowID)
	if threadTS == "" {
		log.Printf("workflow_alerter: PostNodeStep workflow %d node %q: no parent thread_ts in DB — Slack step skipped", workflowID, nodeName)
		return
	}
	blocks := buildNodeBlocks(nodeIndex, nodeName, action, inputs, outputs, errMsg)
	fallback := fmt.Sprintf("[%d/%d] %s → %s", nodeIndex+1, totalSteps, nodeName, nodeStatus)
	ts, _, err := a.postMessage(ctx, a.channel, threadTS, blocks, fallback)
	if err != nil {
		log.Printf("workflow_alerter: PostNodeStep workflow %d node %q: %v", workflowID, nodeName, err)
		return
	}
	a.saveStep(ctx, workflowID, nodeIndex, nodeName, action, nodeStatus, ts)
}

// UpdateParent rewrites the parent message in-place with the latest progress
// counter and status icon. Call after every node so the parent always reflects
// the current step. When terminalStatus is non-empty the icon flips to
// ✅ / ⚠️ / 🔴 and the DB status row is updated.
func (a *WorkflowAlerter) UpdateParent(
	ctx context.Context,
	detail *lf.WorkflowDetail,
	terminalStatus, errMsg string,
	completedSteps, totalSteps int,
) {
	if a == nil {
		return
	}
	// chat.update requires the channel ID (e.g. C01234567), not the channel name.
	channelID, threadTS := a.loadParentChannelTS(ctx, detail.Workflow.ID)
	if threadTS == "" {
		log.Printf("workflow_alerter: UpdateParent workflow %d: no parent thread_ts in DB — Slack update skipped", detail.Workflow.ID)
		return
	}
	blocks := buildParentBlocks(detail, terminalStatus, errMsg, completedSteps, totalSteps)
	if err := a.updateMessage(ctx, channelID, threadTS, blocks, parentFallback(detail)); err != nil {
		log.Printf("workflow_alerter: UpdateParent workflow %d: %v", detail.Workflow.ID, err)
		return
	}
	if terminalStatus != "" {
		a.updateStatus(ctx, detail.Workflow.ID, terminalStatus)
	}
}

// ── Slack Web API ─────────────────────────────────────────────────────────────

type slackPostReq struct {
	Channel  string  `json:"channel"`
	ThreadTS string  `json:"thread_ts,omitempty"`
	Blocks   []block `json:"blocks"`
	Text     string  `json:"text"`
}

type slackUpdateReq struct {
	Channel string  `json:"channel"`
	TS      string  `json:"ts"`
	Blocks  []block `json:"blocks"`
	Text    string  `json:"text"`
}

type slackResp struct {
	OK      bool   `json:"ok"`
	Channel string `json:"channel"` // actual channel ID returned by chat.postMessage
	TS      string `json:"ts"`
	Error   string `json:"error"`
}

// postMessage calls chat.postMessage and returns (ts, channelID, err).
// channelID is the actual Slack channel ID (e.g. "C01234567") from the response,
// needed for subsequent chat.update calls which reject channel names.
func (a *WorkflowAlerter) postMessage(ctx context.Context, channel, threadTS string, blocks []block, fallback string) (ts, channelID string, err error) {
	payload := slackPostReq{Channel: channel, ThreadTS: threadTS, Blocks: blocks, Text: fallback}
	body, _ := json.Marshal(payload)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, slackAPIBase+"/chat.postMessage", bytes.NewReader(body))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.token)

	resp, err := a.client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()

	var r slackResp
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return "", "", err
	}
	if !r.OK {
		return "", "", fmt.Errorf("slack: %s", r.Error)
	}
	return r.TS, r.Channel, nil
}

func (a *WorkflowAlerter) updateMessage(ctx context.Context, channel, ts string, blocks []block, fallback string) error {
	payload := slackUpdateReq{Channel: channel, TS: ts, Blocks: blocks, Text: fallback}
	body, _ := json.Marshal(payload)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, slackAPIBase+"/chat.update", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.token)

	resp, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	var r slackResp
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return err
	}
	if !r.OK {
		return fmt.Errorf("slack: %s", r.Error)
	}
	return nil
}

// ── DB operations ─────────────────────────────────────────────────────────────

func (a *WorkflowAlerter) saveParent(ctx context.Context, workflowID int64, wfName, channelID, threadTS string) {
	_, err := a.db.ExecContext(ctx,
		`INSERT IGNORE INTO slack_notification (workflow_id, workflow_name, channel_id, thread_ts, status)
		 VALUES (?, ?, ?, ?, 'running')`,
		workflowID, wfName, channelID, threadTS,
	)
	if err != nil {
		log.Printf("workflow_alerter: saveParent workflow %d: %v", workflowID, err)
	}
}

// loadParentChannelTS loads both the Slack channel ID and thread_ts for the
// workflow's parent message. channelID is needed for chat.update.
func (a *WorkflowAlerter) loadParentChannelTS(ctx context.Context, workflowID int64) (channelID, threadTS string) {
	a.db.QueryRowContext(ctx,
		`SELECT channel_id, thread_ts FROM slack_notification WHERE workflow_id = ?`,
		workflowID,
	).Scan(&channelID, &threadTS)
	return
}

func (a *WorkflowAlerter) loadParentTS(ctx context.Context, workflowID int64) string {
	_, ts := a.loadParentChannelTS(ctx, workflowID)
	return ts
}

func (a *WorkflowAlerter) updateStatus(ctx context.Context, workflowID int64, status string) {
	_, err := a.db.ExecContext(ctx,
		`UPDATE slack_notification SET status = ? WHERE workflow_id = ?`,
		status, workflowID,
	)
	if err != nil {
		log.Printf("workflow_alerter: updateStatus workflow %d: %v", workflowID, err)
	}
}

func (a *WorkflowAlerter) saveStep(ctx context.Context, workflowID int64, nodeIndex int, nodeName, action, status, messageTS string) {
	_, err := a.db.ExecContext(ctx,
		`INSERT INTO slack_notification_step (workflow_id, node_index, node_name, action, status, message_ts)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		workflowID, nodeIndex, nodeName, action, status, messageTS,
	)
	if err != nil {
		log.Printf("workflow_alerter: saveStep workflow %d node %q: %v", workflowID, nodeName, err)
	}
}

// ── Block Kit builders ────────────────────────────────────────────────────────

const maxTextLen = 2900

// buildParentBlocks constructs the parent channel message.
// terminalStatus="" means still running; any non-empty value is a terminal state.
// completedSteps/totalSteps drive the [X/N] header counter.
func buildParentBlocks(detail *lf.WorkflowDetail, terminalStatus, errMsg string, completedSteps, totalSteps int) []block {
	wfID := detail.Workflow.ID
	tplName := templateName(detail)

	var blocks []block

	// ── Header: icon  template  [X/N] ────────────────────────────────────────
	blocks = append(blocks, block{
		Type: "header",
		Text: &textObj{
			Type: "plain_text",
			Text: buildHeaderText(tplName, terminalStatus, completedSteps, totalSteps),
		},
	})

	// ── Status + workflow ID ──────────────────────────────────────────────────
	blocks = append(blocks, block{
		Type: "section",
		Fields: []*textObj{
			{Type: "mrkdwn", Text: fmt.Sprintf("*Status*\n%s", statusLabel(terminalStatus))},
			{Type: "mrkdwn", Text: fmt.Sprintf("*Workflow ID*\n`#%d`", wfID)},
		},
	})

	// ── Event context (network, device type, region, etc.) ────────────────────
	if eventFields := eventContextFields(detail); len(eventFields) > 0 {
		blocks = append(blocks, block{Type: "section", Fields: eventFields})
	}

	// ── Error detail ──────────────────────────────────────────────────────────
	if errMsg != "" {
		blocks = append(blocks, block{
			Type: "section",
			Text: &textObj{
				Type: "mrkdwn",
				Text: fmt.Sprintf("*Error*\n```%s```", truncateStr(errMsg, maxTextLen)),
			},
		})
	}

	blocks = append(blocks, block{Type: "divider"})
	return blocks
}

// buildNodeBlocks constructs a thread reply for one node execution.
// No status emoticons — thread is an internal audit log, plain text only.
func buildNodeBlocks(nodeIndex int, nodeName, action string, inputs, outputs map[string]any, errMsg string) []block {
	stepLabel := fmt.Sprintf("Step %d", nodeIndex+1)

	var blocks []block

	// ── Headline: Step N  ·  node name ───────────────────────────────────────
	blocks = append(blocks, block{
		Type: "section",
		Text: &textObj{
			Type: "mrkdwn",
			Text: fmt.Sprintf("*%s*  ·  `%s`", stepLabel, nodeName),
		},
	})

	// ── Action + timestamp ────────────────────────────────────────────────────
	blocks = append(blocks, block{
		Type: "section",
		Fields: []*textObj{
			{Type: "mrkdwn", Text: fmt.Sprintf("*Action*\n`%s`", action)},
			{Type: "mrkdwn", Text: fmt.Sprintf("*At*\n%s", time.Now().UTC().Format("15:04:05 UTC"))},
		},
	})

	// ── Inputs ────────────────────────────────────────────────────────────────
	if len(inputs) > 0 {
		j, _ := json.MarshalIndent(sanitizeForSlack(inputs), "", "  ")
		blocks = append(blocks, block{
			Type: "section",
			Text: &textObj{
				Type: "mrkdwn",
				Text: fmt.Sprintf("*Inputs*\n```%s```", truncateStr(string(j), maxTextLen)),
			},
		})
	}

	// ── Outputs or error ──────────────────────────────────────────────────────
	if errMsg != "" {
		blocks = append(blocks, block{
			Type: "section",
			Text: &textObj{
				Type: "mrkdwn",
				Text: fmt.Sprintf("*Error*\n```%s```", truncateStr(errMsg, maxTextLen)),
			},
		})
	} else if len(outputs) > 0 {
		j, _ := json.MarshalIndent(sanitizeForSlack(outputs), "", "  ")
		blocks = append(blocks, block{
			Type: "section",
			Text: &textObj{
				Type: "mrkdwn",
				Text: fmt.Sprintf("*Outputs*\n```%s```", truncateStr(string(j), maxTextLen)),
			},
		})
	}

	return blocks
}

// ── helpers ───────────────────────────────────────────────────────────────────

// buildHeaderText produces the plain-text header: "🟡  zto_maintenance_meraki  [3 / 8]"
func buildHeaderText(tplName, terminalStatus string, done, total int) string {
	icon := statusIcon(terminalStatus)
	if total > 0 {
		return fmt.Sprintf("%s  %s  [%d / %d]", icon, tplName, done, total)
	}
	return fmt.Sprintf("%s  %s", icon, tplName)
}


func statusIcon(status string) string {
	switch status {
	case "", lf.WorkflowStatusRunning:
		return "🟡"
	case lf.WorkflowStatusGoodEnd:
		return "✅"
	case lf.WorkflowStatusBadEnd, lf.WorkflowStatusCanceledEnd, lf.WorkflowStatusNotMatch:
		return "⚠️"
	default:
		return "🔴"
	}
}

func statusLabel(status string) string {
	if status == "" {
		return "🟡  Running"
	}
	switch status {
	case lf.WorkflowStatusGoodEnd:
		return "✅  good_end"
	case lf.WorkflowStatusBadEnd:
		return "⚠️  bad_end"
	case lf.WorkflowStatusCanceledEnd:
		return "⚠️  canceled_end"
	case lf.WorkflowStatusNotMatch:
		return "⚠️  not_match"
	case lf.WorkflowStatusErrorPaused:
		return "🔴  error_paused"
	case lf.WorkflowStatusErrorTerminated:
		return "🔴  error_terminated"
	default:
		return "🔴  " + status
	}
}

func templateName(detail *lf.WorkflowDetail) string {
	if detail != nil && detail.Template != nil {
		return detail.Template.Name
	}
	return "unknown"
}

func parentFallback(detail *lf.WorkflowDetail) string {
	return fmt.Sprintf("Workflow #%d — %s", detail.Workflow.ID, templateName(detail))
}

// eventContextFields extracts well-known fields from Event.ValidatedData for display.
func eventContextFields(detail *lf.WorkflowDetail) []*textObj {
	if detail == nil || detail.Event == nil || detail.Event.ValidatedData == "" {
		return nil
	}
	var vd map[string]any
	if err := json.Unmarshal([]byte(detail.Event.ValidatedData), &vd); err != nil {
		return nil
	}
	ordered := []struct{ label, key string }{
		{"Network", "network_name"},
		{"Device Type", "device_type"},
		{"Region", "region"},
		{"Hostname", "hostname"},
		{"Cert Name", "cert_name"},
		{"Expire Time", "expire_time"},
		{"Requester", "requester"},
		{"ZTO Record ID", "zto_maintenance_record_id"},
	}
	var fields []*textObj
	for _, f := range ordered {
		v, ok := vd[f.key]
		if !ok {
			continue
		}
		var s string
		// JSON arrays (e.g. network_name) unmarshal as []interface{} — join cleanly.
		if arr, ok := v.([]interface{}); ok {
			parts := make([]string, len(arr))
			for i, item := range arr {
				parts[i] = fmt.Sprintf("%v", item)
			}
			s = strings.Join(parts, ", ")
		} else {
			s = fmt.Sprintf("%v", v)
		}
		if len(s) > 200 {
			s = s[:200] + "…"
		}
		fields = append(fields, &textObj{Type: "mrkdwn", Text: fmt.Sprintf("*%s*\n%s", f.label, s)})
	}
	return fields
}

// sanitizeForSlack redacts values longer than 500 chars to keep thread messages readable.
func sanitizeForSlack(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		s := fmt.Sprintf("%v", v)
		if len(s) > 500 {
			out[k] = s[:500] + "… [truncated]"
		} else {
			out[k] = v
		}
	}
	return out
}

func truncateStr(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}
