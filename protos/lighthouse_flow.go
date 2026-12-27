package lighthouseflow

// ── engine: workflow status constants ──────────────────────────────────────

const (
	WorkflowStatusReady           = "ready"
	WorkflowStatusRunning         = "running"
	WorkflowStatusGoodEnd         = "good_end"
	WorkflowStatusBadEnd          = "bad_end"
	WorkflowStatusCanceledEnd     = "canceled_end"
	WorkflowStatusErrorTerminated = "error_terminated"
	WorkflowStatusErrorPaused     = "error_paused"
	WorkflowStatusNotMatch        = "not_match"

	MaxRetryCount = 3
)

// WorkflowEndStatuses — next node resolving to one of these terminates the workflow.
var WorkflowEndStatuses = map[string]bool{
	WorkflowStatusGoodEnd:     true,
	WorkflowStatusBadEnd:      true,
	WorkflowStatusCanceledEnd: true,
	"GOOD_END":                true,
	"BAD_END":                 true,
	"CANCELED_END":            true,
}

// normalizeEndStatus converts legacy uppercase end-status names (from Python-era DB
// templates) to the canonical lowercase constants used by the Go engine.
var normalizeEndStatus = map[string]string{
	"GOOD_END":     WorkflowStatusGoodEnd,
	"BAD_END":      WorkflowStatusBadEnd,
	"CANCELED_END": WorkflowStatusCanceledEnd,
}

// NormalizeEndStatus returns the canonical lowercase status string.
// If s is already canonical or not an end status, it is returned unchanged.
func NormalizeEndStatus(s string) string {
	if norm, ok := normalizeEndStatus[s]; ok {
		return norm
	}
	return s
}

// ── engine: node status constants ──────────────────────────────────────────

const (
	NodeStatusRunning           = "running"
	NodeStatusDone              = "done"
	NodeStatusOuterError        = "outer_error"
	NodeStatusInnerError        = "inner_error"
	NodeStatusWaitingForApprove = "waiting_for_approve"
)

// ── engine: chain / template types ─────────────────────────────────────────

// ChainNode is one executed node entry stored as an element of workflow.chains JSON array.
type ChainNode struct {
	NodeIndex         int              `json:"node_index"`
	NodeName          string           `json:"node_name"`
	Inputs            map[string]any   `json:"inputs"`
	Outputs           map[string]any   `json:"outputs"`
	Next              string           `json:"next"`
	Status            string           `json:"status"`
	StartAt           string           `json:"start_at"`
	EndAt             string           `json:"end_at"`
	CurrentRetryCount int              `json:"current_retry_count"`
	ErrorContexts     []map[string]any `json:"error_contexts"`
	Description       string           `json:"description"`
}

// ConditionBranch is a directed edge in the workflow DAG.
type ConditionBranch struct {
	Condition   string `json:"condition"`
	Next        string `json:"next"`
	Description string `json:"description"`
}

// TemplateConnection holds resolved input expressions and branching rules for one node.
type TemplateConnection struct {
	InputExpressions  map[string]string `json:"input_expressions"`
	ConditionBranches []ConditionBranch `json:"condition_branches"`
}

// TemplateNode is one entry from WorkflowTemplate.Nodes JSON map.
type TemplateNode struct {
	Action       string         `json:"action"`
	InputSchema  map[string]any `json:"input_schema"`
	OutputSchema map[string]any `json:"output_schema"`
}

// WorkflowDetail is the fully-denormalized view the engine operates on.
// Built by rpci.GetWorkflowDetail — joins workflow + template + event and parses JSON.
type WorkflowDetail struct {
	Workflow      *Workflow
	Template      *WorkflowTemplate
	Event         *Event
	Chains        []ChainNode
	TemplateNodes map[string]TemplateNode
	TemplateConns map[string]TemplateConnection
}

// ── event ──────────────────────────────────────────────────────────────────

type ListEventsRequest struct {
	ID        int64  `json:"id"`
	EventType string `json:"event_type"`
}

type ListEventsResponse struct {
	Count   int32    `json:"count"`
	Records []*Event `json:"records"`
}

type GetEventRequest struct {
	ID int64 `json:"id"`
}

type CreateEventRequest struct {
	Name           string `json:"name"`
	IdentifiedInfo string `json:"identified_info"`
	ValidatedData  string `json:"validated_data"` // JSON text
	EventType      string `json:"event_type"`
}

type Event struct {
	ID             int64  `json:"id"`
	Name           string `json:"name"`
	IdentifiedInfo string `json:"identified_info"`
	ValidatedData  string `json:"validated_data"` // JSON text
	EventType      string `json:"event_type"`
	CreatedAt      string `json:"created_at"`
	LastUpdated    string `json:"last_updated"`
}

// ── event_template ─────────────────────────────────────────────────────────

type ListEventTemplatesRequest struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
}

type ListEventTemplatesResponse struct {
	Count   int32            `json:"count"`
	Records []*EventTemplate `json:"records"`
}

type GetEventTemplateRequest struct {
	ID int64 `json:"id"`
}

type CreateEventTemplateRequest struct {
	Name                   string `json:"name"`
	DataSchema             string `json:"data_schema"`             // JSON text
	RelatedFlowTemplates   string `json:"related_flow_templates"`  // JSON text
	Description            string `json:"description"`
	NamingTemplate         string `json:"naming_template"`
	IdentifiedInfoTemplate string `json:"identified_info_template"`
}

type EventTemplate struct {
	ID                     int64  `json:"id"`
	Name                   string `json:"name"`
	DataSchema             string `json:"data_schema"`             // JSON text
	RelatedFlowTemplates   string `json:"related_flow_templates"`  // JSON text
	Description            string `json:"description"`
	Status                 string `json:"status"`
	NamingTemplate         string `json:"naming_template"`
	IdentifiedInfoTemplate string `json:"identified_info_template"`
	CreatedAt              string `json:"created_at"`
	LastUpdated            string `json:"last_updated"`
}

// ── workflow ───────────────────────────────────────────────────────────────

type ListWorkflowsRequest struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
}

type ListWorkflowsResponse struct {
	Count   int32       `json:"count"`
	Records []*Workflow `json:"records"`
}

type GetWorkflowRequest struct {
	ID int64 `json:"id"`
}

type CreateWorkflowRequest struct {
	EventID        int64 `json:"event_id"`
	FlowTemplateID int64 `json:"flow_template_id"`
}

type Workflow struct {
	ID             int64   `json:"id"`
	Chains         string  `json:"chains"`           // JSON text
	Status         string  `json:"status"`
	Stop           string  `json:"stop"`
	FlowTemplateID int64   `json:"flow_template_id"`
	EventID        int64   `json:"event_id"`
	Duration       int64   `json:"duration"`
	ExitInfo       string  `json:"exit_info"`
	CreatedAt      string  `json:"created_at"`
	LastUpdated    string  `json:"last_updated"`
	EventType      string  `json:"event_type"`  // joined from work_flow_event
	ResumeAt       *string `json:"resume_at"`   // NULL = not suspended; set by suspend_for_minutes
}

// ── workflow_template ──────────────────────────────────────────────────────

type ListWorkflowTemplatesRequest struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
}

type ListWorkflowTemplatesResponse struct {
	Count   int32               `json:"count"`
	Records []*WorkflowTemplate `json:"records"`
}

type GetWorkflowTemplateRequest struct {
	ID int64 `json:"id"`
}

type CreateWorkflowTemplateRequest struct {
	Name                   string `json:"name"`
	Nodes                  string `json:"nodes"`                    // JSON text
	StageNodesRelations    string `json:"stage_nodes_relations"`    // JSON text
	Connections            string `json:"connections"`              // JSON text
	FirstNodeName          string `json:"first_node_name"`
	InvokeBy               string `json:"invoke_by"`
	HiddenInputsAndOutputs string `json:"hidden_inputs_and_outputs"` // JSON text
}

type UpdateWorkflowTemplateRequest struct {
	Name                   string `json:"name"`
	Nodes                  string `json:"nodes"`
	StageNodesRelations    string `json:"stage_nodes_relations"`
	Connections            string `json:"connections"`
	FirstNodeName          string `json:"first_node_name"`
	InvokeBy               string `json:"invoke_by"`
	HiddenInputsAndOutputs string `json:"hidden_inputs_and_outputs"`
	Status                 string `json:"status"`
	IsEnable               *bool  `json:"is_enable"`
}

type WorkflowTemplate struct {
	ID                     int64  `json:"id"`
	Name                   string `json:"name"`
	Nodes                  string `json:"nodes"`                    // JSON text
	StageNodesRelations    string `json:"stage_nodes_relations"`    // JSON text
	Connections            string `json:"connections"`              // JSON text
	FirstNodeName          string `json:"first_node_name"`
	InvokeBy               string `json:"invoke_by"`
	Status                 string `json:"status"`
	Version                int32  `json:"version"`
	IsEnable               bool   `json:"is_enable"`
	HiddenInputsAndOutputs string `json:"hidden_inputs_and_outputs"` // JSON text
	CreatedAt              string `json:"created_at"`
	LastUpdated            string `json:"last_updated"`
}

// ── node ───────────────────────────────────────────────────────────────────

type ListNodesRequest struct {
	ID     int64  `json:"id"`
	Action string `json:"action"`
}

type ListNodesResponse struct {
	Count   int32   `json:"count"`
	Records []*Node `json:"records"`
}

type GetNodeRequest struct {
	ID int64 `json:"id"`
}

type CreateNodeRequest struct {
	Action       string `json:"action"`
	InputSchema  string `json:"input_schema"`  // JSON text
	OutputSchema string `json:"output_schema"` // JSON text
}

type Node struct {
	ID           int64  `json:"id"`
	Action       string `json:"action"`
	InputSchema  string `json:"input_schema"`  // JSON text
	OutputSchema string `json:"output_schema"` // JSON text
	CreatedAt    string `json:"created_at"`
	LastUpdated  string `json:"last_updated"`
}

// ── node_operation ─────────────────────────────────────────────────────────

type ListNodeOperationsRequest struct {
	ID         int64  `json:"id"`
	WorkflowID int64  `json:"workflow_id"`
	Status     string `json:"status"`
}

type ListNodeOperationsResponse struct {
	Count   int32            `json:"count"`
	Records []*NodeOperation `json:"records"`
}

type GetNodeOperationRequest struct {
	ID int64 `json:"id"`
}

type CreateNodeOperationRequest struct {
	WorkflowID int64  `json:"workflow_id"`
	NodeIndex  int32  `json:"node_index"`
	Operation  string `json:"operation"` // approve | reject | skip
	Operator   string `json:"operator"`
}

type NodeOperation struct {
	ID            int64  `json:"id"`
	WorkflowID    int64  `json:"workflow_id"`
	NodeIndex     int32  `json:"node_index"`
	Operation     string `json:"operation"`
	Operator      string `json:"operator"`
	Status        string `json:"status"`
	CreatedAt     string `json:"created_at"`
	ExecutedAt    string `json:"executed_at"`
	ExecutionInfo string `json:"execution_info"`
}

// ── zto_maintenance_record ─────────────────────────────────────────────────

// ZtoMaintenanceRecord mirrors zto_maintenance_ztomaintenancerecord.
// network_name and device_name are stored as JSON arrays in MySQL; the Go API
// exposes them as JSON text strings (same pattern as chains/nodes/connections).
// FK columns (mist_event_id etc.) are 0 when NULL.
type ZtoMaintenanceRecord struct {
	ID                    int64  `json:"id"`
	NetworkName           string `json:"network_name"`            // JSON array, e.g. ["net-001"]
	Region                string `json:"region"`
	PlanStartAt           string `json:"plan_start_at"`
	PlanEndAt             string `json:"plan_end_at"`
	DeviceType            string `json:"device_type"`             // MX | AP | Switch (with AP) | Whole Network
	DeviceName            string `json:"device_name"`             // JSON array
	Requester             string `json:"requester"`
	BusinessJustification string `json:"business_justification"`
	IsCanceled            bool   `json:"is_canceled"`
	MistEventID           int64  `json:"mist_event_id"`           // 0 = NULL
	MistWorkflowID        int64  `json:"mist_workflow_id"`        // 0 = NULL
	MerakiEventID         int64  `json:"meraki_event_id"`         // 0 = NULL
	MerakiWorkflowID      int64  `json:"meraki_workflow_id"`      // 0 = NULL
	CreatedAt             string `json:"created_at"`
	LastUpdated           string `json:"last_updated"`
}

type CreateZtoMaintenanceRecordRequest struct {
	NetworkName           []string `json:"network_name"`
	Region                string   `json:"region"`
	PlanStartAt           string   `json:"plan_start_at"`           // RFC3339
	PlanEndAt             string   `json:"plan_end_at"`             // RFC3339
	DeviceType            string   `json:"device_type"`
	DeviceName            []string `json:"device_name"`
	Requester             string   `json:"requester"`
	OrgName               string   `json:"orgName"`                 // alias for requester when requester is absent
	BusinessJustification string   `json:"business_justification"`
}

type UpdateZtoMaintenanceRecordRequest struct {
	IsCanceled *bool `json:"is_canceled"`
}

type ListZtoMaintenanceRecordsResponse struct {
	Count   int32                   `json:"count"`
	Records []*ZtoMaintenanceRecord `json:"records"`
}
