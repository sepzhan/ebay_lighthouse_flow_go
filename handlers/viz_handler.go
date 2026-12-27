package handlers

import (
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strings"

	lf "lighthouse-flow-go/protos"
)

// handleWorkflowViz serves a self-contained HTML page with a Mermaid flowchart
// showing the workflow template structure and the current execution state.
// Accessed via: GET /v1/workflow/workflow/{id}/viz
func (h *HTTPHandler) handleWorkflowViz(w http.ResponseWriter, r *http.Request, workflowID int64) {
	detail, err := h.server.GetWorkflowDetail(r.Context(), workflowID)
	if err != nil {
		log.Printf("WorkflowViz GetWorkflowDetail %d: %v", workflowID, err)
		http.Error(w, "workflow not found", http.StatusNotFound)
		return
	}

	diagram := buildMermaidDiagram(detail)

	title := fmt.Sprintf("Workflow #%d — %s (%s)",
		workflowID, detail.Template.Name, detail.Workflow.Status)

	html := vizHTMLPrefix +
		"<h2 style='font-family:sans-serif;padding:16px 24px;margin:0;background:#1e1e2e;color:#cdd6f4'>" +
		htmlEscape(title) + "</h2>" +
		"<div style='padding:24px'><div class=\"mermaid\">\n" +
		diagram + "\n</div></div>" +
		vizHTMLSuffix

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write([]byte(html))
}

// buildMermaidDiagram generates a Mermaid flowchart TD string from a WorkflowDetail.
// Nodes are color-coded by their execution status in the chain.
func buildMermaidDiagram(detail *lf.WorkflowDetail) string {
	var b strings.Builder

	b.WriteString("flowchart TD\n")

	// Build a map of nodeName → last executed status (from chains).
	chainStatus := map[string]string{}
	for _, cn := range detail.Chains {
		chainStatus[cn.NodeName] = cn.Status
	}

	// All end-status sentinel names.
	endNodes := map[string]bool{
		"GOOD_END":     true,
		"BAD_END":      true,
		"CANCELED_END": true,
		"NOT_MATCH":    true,
		"ERROR_TERMINATED": true,
		"ERROR_PAUSED": true,
	}

	// Track which end nodes are actually referenced so we declare only those.
	referencedEnd := map[string]bool{}

	// ── node declarations ────────────────────────────────────────────────────

	for name, node := range detail.TemplateNodes {
		id := mermaidID(name)
		label := name + "\\n(" + node.Action + ")"
		cssClass := nodeClass(chainStatus[name])
		fmt.Fprintf(&b, "    %s[\"%s\"]:::%s\n", id, label, cssClass)
	}

	// ── edge declarations ────────────────────────────────────────────────────

	for fromName, conn := range detail.TemplateConns {
		fromID := mermaidID(fromName)
		for _, branch := range conn.ConditionBranches {
			toName := branch.Next
			toID := mermaidID(toName)

			// Collect end nodes for later declaration.
			if endNodes[toName] {
				referencedEnd[toName] = true
			}

			label := branch.Description
			if label == "" {
				label = conditionSnippet(branch.Condition)
			}
			if label != "" {
				fmt.Fprintf(&b, "    %s -->|\"%s\"| %s\n", fromID, htmlEscape(label), toID)
			} else {
				fmt.Fprintf(&b, "    %s --> %s\n", fromID, toID)
			}
		}
	}

	// ── end node declarations ────────────────────────────────────────────────

	b.WriteString("\n")
	for name := range referencedEnd {
		id := mermaidID(name)
		cssClass := endNodeClass(name)
		fmt.Fprintf(&b, "    %s([\"%s\"]):::%s\n", id, name, cssClass)
	}

	// ── class definitions ────────────────────────────────────────────────────

	b.WriteString(`
    classDef done fill:#28a745,color:#fff,stroke:#1e7e34
    classDef running fill:#ffc107,color:#000,stroke:#e0a800
    classDef error fill:#dc3545,color:#fff,stroke:#c82333
    classDef waiting fill:#fd7e14,color:#fff,stroke:#e96b02
    classDef pending fill:#6c757d,color:#fff,stroke:#545b62
    classDef goodEnd fill:#155724,color:#fff,stroke:#0f3a17
    classDef badEnd fill:#721c24,color:#fff,stroke:#4e1219
    classDef cancelEnd fill:#383d41,color:#fff,stroke:#27292b
`)

	return b.String()
}

// nodeClass returns the Mermaid CSS class for a node based on its chain status.
func nodeClass(status string) string {
	switch status {
	case lf.NodeStatusDone:
		return "done"
	case lf.NodeStatusRunning, lf.NodeStatusWaitingForApprove:
		return "running"
	case lf.NodeStatusOuterError, lf.NodeStatusInnerError:
		return "error"
	default:
		return "pending"
	}
}

// endNodeClass returns the Mermaid CSS class for an end status node.
func endNodeClass(name string) string {
	switch name {
	case "GOOD_END":
		return "goodEnd"
	case "BAD_END", "ERROR_TERMINATED":
		return "badEnd"
	default:
		return "cancelEnd"
	}
}

// mermaidID sanitizes a node name into a valid Mermaid node ID.
var nonAlphanumRe = regexp.MustCompile(`[^a-zA-Z0-9_]`)

func mermaidID(name string) string {
	return nonAlphanumRe.ReplaceAllString(name, "_")
}

// conditionSnippet returns a short human-readable label from a condition string.
// Strips {{...}} wrappers and truncates to 40 chars.
func conditionSnippet(condition string) string {
	if condition == "" {
		return ""
	}
	// Strip {{ and }}
	s := strings.ReplaceAll(condition, "{{", "")
	s = strings.ReplaceAll(s, "}}", "")
	s = strings.TrimSpace(s)
	if len(s) > 40 {
		s = s[:37] + "..."
	}
	return s
}

// htmlEscape escapes characters that would break Mermaid label strings.
func htmlEscape(s string) string {
	s = strings.ReplaceAll(s, `"`, `'`)
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}

// ── HTML template ─────────────────────────────────────────────────────────────

const vizHTMLPrefix = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Workflow Visualizer</title>
<style>
  body { margin: 0; background: #1e1e2e; color: #cdd6f4; font-family: sans-serif; }
  .mermaid { background: #fff; border-radius: 8px; padding: 24px; }
  h2 { font-size: 1.1rem; font-weight: 600; letter-spacing: 0.02em; }
</style>
</head>
<body>
`

const vizHTMLSuffix = `
<script src="https://cdn.jsdelivr.net/npm/mermaid@10/dist/mermaid.min.js"></script>
<script>mermaid.initialize({ startOnLoad: true, theme: 'default', flowchart: { curve: 'basis' } });</script>
</body>
</html>`
