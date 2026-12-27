package main

import "database/sql"

// DB row types used for scanning nullable columns from MySQL.
// One row struct per entity — mirrors the DB table columns exactly.

type eventRow struct {
	ID             int64
	Name           string
	IdentifiedInfo string
	ValidatedData  string
	EventType      string
	CreatedAt      sql.NullTime
	LastUpdated    sql.NullTime
}

type eventTemplateRow struct {
	ID                     int64
	Name                   string
	DataSchema             string
	RelatedFlowTemplates   string
	Description            string
	Status                 string
	NamingTemplate         string
	IdentifiedInfoTemplate string
	CreatedAt              sql.NullTime
	LastUpdated            sql.NullTime
}

type workflowRow struct {
	ID             int64
	Chains         string
	Status         string
	Stop           string
	FlowTemplateID int64
	EventID        int64
	Duration       sql.NullInt64
	ExitInfo       string
	CreatedAt      sql.NullTime
	LastUpdated    sql.NullTime
	EventType      sql.NullString // joined from work_flow_event
}

type workflowTemplateRow struct {
	ID                     int64
	Name                   string
	Nodes                  string
	StageNodesRelations    string
	Connections            string
	FirstNodeName          string
	InvokeBy               string
	Status                 string
	Version                int32
	IsEnable               bool
	HiddenInputsAndOutputs string
	CreatedAt              sql.NullTime
	LastUpdated            sql.NullTime
}

type nodeRow struct {
	ID           int64
	Action       string
	InputSchema  string
	OutputSchema string
	CreatedAt    sql.NullTime
	LastUpdated  sql.NullTime
}

type nodeOperationRow struct {
	ID            int64
	WorkflowID    int64
	NodeIndex     int32
	Operation     string
	Operator      string
	Status        string
	CreatedAt     sql.NullTime
	ExecutedAt    sql.NullTime
	ExecutionInfo sql.NullString
}
