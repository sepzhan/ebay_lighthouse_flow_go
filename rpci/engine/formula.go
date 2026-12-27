package engine

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	lf "lighthouse-flow-go/protos"
)

// templateRe matches a single {{...}} expression.
var templateRe = regexp.MustCompile(`^\s*\{\{(.+?)\}\}\s*$`)

// ResolveExpression evaluates one {{...}} template string against runtime data.
//
// Supported forms:
//
//	{{$Event.data["key"]}}               → event.ValidatedData JSON, key lookup
//	{{$Node["node_name"].output.key}}    → last chain node with that name, Outputs["key"]
//	{{$Node["node_name"][N].output.key}} → chain node at index N with that name
func ResolveExpression(tmpl string, event *lf.Event, chains []lf.ChainNode) (any, error) {
	m := templateRe.FindStringSubmatch(tmpl)
	if m == nil {
		// Not a template — treat as a plain string literal.
		return strings.TrimSpace(tmpl), nil
	}
	expr := strings.TrimSpace(m[1])

	if strings.HasPrefix(expr, "$Event.data[") {
		return resolveEventData(expr, event)
	}
	if strings.HasPrefix(expr, "$Node[") {
		return resolveNodeOutput(expr, chains)
	}
	return nil, fmt.Errorf("formula: unsupported expression %q", expr)
}

// ResolveInputs resolves all input expressions for a node into a concrete map.
func ResolveInputs(exprs map[string]string, event *lf.Event, chains []lf.ChainNode) (map[string]any, error) {
	out := make(map[string]any, len(exprs))
	for param, tmpl := range exprs {
		val, err := ResolveExpression(tmpl, event, chains)
		if err != nil {
			return nil, fmt.Errorf("formula: resolve input %q: %w", param, err)
		}
		out[param] = val
	}
	return out, nil
}

// EvaluateCondition evaluates a condition branch expression.
//
// Supported forms:
//
//	""                                  → always true (unconditional branch)
//	{{expr}}                            → truthy check
//	{{expr}} == "string"                → string equality
//	{{expr}} != "string"                → string inequality
//	not {{expr}}                        → negated truthy check
//	<clause> and <clause> [and ...]     → all clauses must be true
//
// Note: " and " splitting is done on spaces, so node names with underscores
// (e.g. collect_n8n_..._and_...) are safe. RHS string values must not contain
// the literal substring " and ".
func EvaluateCondition(condition string, event *lf.Event, chains []lf.ChainNode) (bool, error) {
	condition = strings.TrimSpace(condition)
	if condition == "" {
		return true, nil
	}

	// Split on " and " to support multi-clause conditions.
	for _, clause := range strings.Split(condition, " and ") {
		ok, err := evaluateClause(strings.TrimSpace(clause), event, chains)
		if err != nil {
			return false, err
		}
		if !ok {
			return false, nil
		}
	}
	return true, nil
}

// evaluateClause evaluates one clause (no " and ").
// Handles optional "not " prefix plus ==, !=, or truthy checks.
func evaluateClause(clause string, event *lf.Event, chains []lf.ChainNode) (bool, error) {
	negated := false
	if strings.HasPrefix(clause, "not ") {
		negated = true
		clause = strings.TrimSpace(strings.TrimPrefix(clause, "not "))
	}

	var result bool
	if lhs, rhs, ok := strings.Cut(clause, " == "); ok {
		rhs = strings.Trim(strings.TrimSpace(rhs), `"`)
		val, err := ResolveExpression(strings.TrimSpace(lhs), event, chains)
		if err != nil {
			return false, err
		}
		result = toComparableString(val) == rhs
	} else if lhs, rhs, ok := strings.Cut(clause, " != "); ok {
		rhs = strings.Trim(strings.TrimSpace(rhs), `"`)
		val, err := ResolveExpression(strings.TrimSpace(lhs), event, chains)
		if err != nil {
			return false, err
		}
		result = toComparableString(val) != rhs
	} else {
		val, err := ResolveExpression(clause, event, chains)
		if err != nil {
			return false, err
		}
		result = isTruthy(val)
	}

	if negated {
		return !result, nil
	}
	return result, nil
}

// ── helpers ─────────────────────────────────────────────────────────────────

// resolveEventData handles $Event.data["key"] expressions.
func resolveEventData(expr string, event *lf.Event) (any, error) {
	key, err := extractBracketKey(expr, `$Event.data`)
	if err != nil {
		return nil, fmt.Errorf("formula: %w", err)
	}

	raw := event.ValidatedData
	if raw == "" {
		raw = "{}"
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		return nil, fmt.Errorf("formula: parse event.validated_data: %w", err)
	}

	val, ok := data[key]
	if !ok {
		return nil, fmt.Errorf("formula: event.data[%q] not found", key)
	}
	return val, nil
}

// resolveNodeOutput handles $Node["name"].output.key and $Node["name"][N].output.key.
func resolveNodeOutput(expr string, chains []lf.ChainNode) (any, error) {
	// Parse node name.
	nodeName, rest, err := parseNodeName(expr)
	if err != nil {
		return nil, fmt.Errorf("formula: %w", err)
	}

	// Optional index: [N]
	var specificIndex *int
	if strings.HasPrefix(rest, "[") {
		end := strings.Index(rest, "]")
		if end < 0 {
			return nil, fmt.Errorf("formula: unclosed [ in %q", expr)
		}
		n, err := strconv.Atoi(rest[1:end])
		if err != nil {
			return nil, fmt.Errorf("formula: invalid index in %q", expr)
		}
		specificIndex = &n
		rest = rest[end+1:]
	}

	// Expect .output.key
	if !strings.HasPrefix(rest, ".output.") {
		return nil, fmt.Errorf("formula: expected .output.<key> after node ref in %q", expr)
	}
	outputKey := strings.TrimPrefix(rest, ".output.")

	// Find the chain node.
	node, err := findChainNode(chains, nodeName, specificIndex)
	if err != nil {
		return nil, err
	}
	if node.Outputs == nil {
		return nil, fmt.Errorf("formula: node %q has no outputs yet", nodeName)
	}
	val, ok := node.Outputs[outputKey]
	if !ok {
		return nil, fmt.Errorf("formula: node %q output[%q] not found", nodeName, outputKey)
	}
	return val, nil
}

// parseNodeName extracts the quoted name from $Node["name"]...
// Returns (name, rest-of-expression, error).
func parseNodeName(expr string) (string, string, error) {
	// expr looks like: $Node["foo"].output.bar
	const prefix = `$Node["`
	if !strings.HasPrefix(expr, prefix) {
		return "", "", fmt.Errorf("expected $Node[\"...\"] in %q", expr)
	}
	rest := expr[len(prefix):]
	name, after, ok := strings.Cut(rest, `"`)
	if !ok {
		return "", "", fmt.Errorf("unclosed string in $Node[...] in %q", expr)
	}
	// after starts with ]
	if !strings.HasPrefix(after, "]") {
		return "", "", fmt.Errorf("expected ] after node name in %q", expr)
	}
	return name, after[1:], nil // skip the ]
}

// findChainNode returns the last (or index-specific) chain node matching nodeName.
func findChainNode(chains []lf.ChainNode, nodeName string, index *int) (*lf.ChainNode, error) {
	if index != nil {
		for i := range chains {
			if chains[i].NodeName == nodeName && chains[i].NodeIndex == *index {
				return &chains[i], nil
			}
		}
		return nil, fmt.Errorf("formula: node %q[%d] not found in chain", nodeName, *index)
	}
	// Last occurrence.
	for i := len(chains) - 1; i >= 0; i-- {
		if chains[i].NodeName == nodeName {
			return &chains[i], nil
		}
	}
	return nil, fmt.Errorf("formula: node %q not found in chain", nodeName)
}

// extractBracketKey parses prefix["key"] and returns key.
func extractBracketKey(expr, prefix string) (string, error) {
	rest := strings.TrimPrefix(expr, prefix)
	if !strings.HasPrefix(rest, `["`) {
		return "", fmt.Errorf("expected [\"key\"] after %s in %q", prefix, expr)
	}
	rest = rest[2:]
	key, _, ok := strings.Cut(rest, `"`)
	if !ok {
		return "", fmt.Errorf("unclosed [\"...\" in %q", expr)
	}
	return key, nil
}

// toComparableString converts a value to a string for equality/inequality comparisons.
// Uses Python-style capitalization for booleans and "None" for nil so that workflow
// template conditions like `== True`, `== False`, and `!= None` work correctly.
func toComparableString(v any) string {
	switch t := v.(type) {
	case bool:
		if t {
			return "True"
		}
		return "False"
	case nil:
		return "None"
	default:
		return fmt.Sprintf("%v", t)
	}
}

// isTruthy mirrors Python truthiness: nil, false, "", 0, 0.0 are falsy.
func isTruthy(v any) bool {
	if v == nil {
		return false
	}
	switch t := v.(type) {
	case bool:
		return t
	case string:
		return t != ""
	case float64:
		return t != 0
	case int:
		return t != 0
	case int64:
		return t != 0
	case []any:
		return len(t) > 0
	case map[string]any:
		return len(t) > 0
	}
	return true
}
