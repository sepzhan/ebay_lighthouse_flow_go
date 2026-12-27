package notify

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"time"

	corpproxy "lighthouse-flow-go/rpci/proxy"
)

// AlertLevel indicates the severity of a Slack alert.
type AlertLevel string

const (
	AlertInfo  AlertLevel = "info"
	AlertWarn  AlertLevel = "warn"
	AlertError AlertLevel = "error"
)

// AlertPayload carries all context for a workflow alert Block Kit message.
// Fields beyond Title/Level/WorkflowID are optional — include whatever is
// available at the call site.
type AlertPayload struct {
	Title        string
	Level        AlertLevel
	WorkflowID   int64
	NodeName     string // action node that failed
	TemplateName string // workflow template name
	ErrorMessage string // error text or termination reason

	// ExtraFields are rendered in a second section as *Label*\nValue pairs.
	// Use for event-specific context: ZTO network/device/region, cert hostname, etc.
	ExtraFields [][2]string
}

const defaultWebhookURL = "/services/T0M05TDH6/B0BASL29WAD/PmP1t5oymWNPQ2IBt735bJkl"

// Notifier sends Slack alerts via an incoming webhook URL.
type Notifier struct {
	webhookURL string
	httpClient *http.Client
}

// New creates a Notifier. Reads SLACK_WEBHOOK_URL from env; falls back to
// the hardcoded default if empty.
func New() *Notifier {
	webhookURL := os.Getenv("SLACK_WEBHOOK_URL")
	if webhookURL == "" {
		webhookURL = defaultWebhookURL
	}
	return &Notifier{
		webhookURL: webhookURL,
		httpClient: &http.Client{
			Timeout: 5 * time.Second,
			Transport: &http.Transport{
				Proxy:           corpproxy.TProxy(),
				TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec
			},
		},
	}
}

// SendAlert posts a Block Kit Slack message for a workflow event.
// Safe to call when SLACK_WEBHOOK_URL is not configured — no-op in that case.
//
// Intended call sites:
//   - executor: ERROR_TERMINATED (permanent failure)
//   - executor: ERROR_PAUSED (retries exhausted or collect failed)
func (n *Notifier) SendAlert(ctx context.Context, p AlertPayload) error {
	if n.webhookURL == "" {
		return nil
	}

	body, err := json.Marshal(buildBlockKit(p))
	if err != nil {
		return fmt.Errorf("notify: marshal: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.webhookURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("notify: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := n.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("notify: send: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("notify: slack returned %d", resp.StatusCode)
	}
	return nil
}

// ── Block Kit builder ─────────────────────────────────────────────────────────

func buildBlockKit(p AlertPayload) blockKitPayload {
	var blocks []block

	// 1. Header with emoji + title
	blocks = append(blocks, block{
		Type: "header",
		Text: &textObj{Type: "plain_text", Text: fmt.Sprintf("%s %s", emojiForLevel(p.Level), p.Title)},
	})

	// 2. Core fields: workflow ID, failed node (if set), template (if set), timestamp
	core := []*textObj{
		{Type: "mrkdwn", Text: fmt.Sprintf("*Workflow ID*\n%d", p.WorkflowID)},
	}
	if p.NodeName != "" {
		core = append(core, &textObj{Type: "mrkdwn", Text: fmt.Sprintf("*Failed Node*\n`%s`", p.NodeName)})
	}
	if p.TemplateName != "" {
		core = append(core, &textObj{Type: "mrkdwn", Text: fmt.Sprintf("*Template*\n%s", p.TemplateName)})
	}
	core = append(core, &textObj{
		Type: "mrkdwn",
		Text: fmt.Sprintf("*Occurred At*\n%s", time.Now().UTC().Format(time.RFC3339)),
	})
	blocks = append(blocks, block{Type: "section", Fields: core})

	// 3. Extra context (ZTO network/region/device, cert hostname, task_id, etc.)
	if len(p.ExtraFields) > 0 {
		extra := make([]*textObj, 0, len(p.ExtraFields))
		for _, kv := range p.ExtraFields {
			extra = append(extra, &textObj{Type: "mrkdwn", Text: fmt.Sprintf("*%s*\n%s", kv[0], kv[1])})
		}
		blocks = append(blocks, block{Type: "section", Fields: extra})
	}

	// 4. Error / reason text
	if p.ErrorMessage != "" {
		blocks = append(blocks, block{
			Type: "section",
			Text: &textObj{Type: "mrkdwn", Text: fmt.Sprintf("*Error:*\n```%s```", truncate(p.ErrorMessage, 2000))},
		})
	}

	blocks = append(blocks, block{Type: "divider"})
	return blockKitPayload{Blocks: blocks}
}

func emojiForLevel(level AlertLevel) string {
	switch level {
	case AlertError:
		return "🚨"
	case AlertWarn:
		return "⚠️"
	default:
		return "ℹ️"
	}
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}

// ── Slack payload types ───────────────────────────────────────────────────────

type blockKitPayload struct {
	Blocks []block `json:"blocks"`
}

type block struct {
	Type   string     `json:"type"`
	Text   *textObj   `json:"text,omitempty"`
	Fields []*textObj `json:"fields,omitempty"`
}

type textObj struct {
	Type string `json:"type"`
	Text string `json:"text"`
}
