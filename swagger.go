package main

import "net/http"

func swaggerHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html")
	w.Write([]byte(swaggerHTML))
}

const swaggerHTML = `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">
  <title>Lighthouse Flow API</title>
  <link rel="stylesheet" type="text/css" href="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/swagger-ui.css">
</head>
<body>
<div id="swagger-ui"></div>
<script src="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/swagger-ui-bundle.js"></script>
<script>
const spec = {
  "openapi": "3.0.0",
  "info": {
    "title": "Lighthouse Flow API",
    "version": "1.0.0",
    "description": "Go service exposing read/write APIs for the lighthouse_flow workflow engine: Event, EventTemplate, Workflow, WorkflowTemplate, Node, NodeOperation."
  },
  "servers": [{ "url": "http://localhost:8081", "description": "Local dev server" }],
  "tags": [
    { "name": "Event",             "description": "work_flow_event table" },
    { "name": "EventTemplate",     "description": "work_flow_eventtemplate table" },
    { "name": "Workflow",          "description": "work_flow_workflow table (read-only)" },
    { "name": "WorkflowTemplate",  "description": "work_flow_workflowtemplate table" },
    { "name": "Node",              "description": "work_flow_node table" },
    { "name": "NodeOperation",     "description": "work_flow_nodeoperation table" }
  ],
  "paths": {

    "/v1/workflow/event": {
      "get": {
        "tags": ["Event"],
        "summary": "List events",
        "operationId": "listEvents",
        "parameters": [
          { "name": "id",         "in": "query", "schema": { "type": "integer", "format": "int64" }, "description": "Filter by event id" },
          { "name": "event_type", "in": "query", "schema": { "type": "string" },                     "description": "Filter by event_type" }
        ],
        "responses": {
          "200": { "description": "OK", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/ListEventsResponse" } } } },
          "500": { "description": "Internal server error" }
        }
      },
      "post": {
        "tags": ["Event"],
        "summary": "Create event",
        "operationId": "createEvent",
        "requestBody": { "required": true, "content": { "application/json": { "schema": { "$ref": "#/components/schemas/CreateEventRequest" } } } },
        "responses": {
          "201": { "description": "Created", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Event" } } } },
          "400": { "description": "Bad request" },
          "500": { "description": "Internal server error" }
        }
      }
    },
    "/v1/workflow/event/{id}": {
      "get": {
        "tags": ["Event"],
        "summary": "Get event by ID",
        "operationId": "getEvent",
        "parameters": [
          { "name": "id", "in": "path", "required": true, "schema": { "type": "integer", "format": "int64" } }
        ],
        "responses": {
          "200": { "description": "OK", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/ListEventsResponse" } } } },
          "404": { "description": "Not found" },
          "500": { "description": "Internal server error" }
        }
      }
    },

    "/v1/workflow/event-template": {
      "get": {
        "tags": ["EventTemplate"],
        "summary": "List event templates",
        "operationId": "listEventTemplates",
        "parameters": [
          { "name": "id",     "in": "query", "schema": { "type": "integer", "format": "int64" }, "description": "Filter by id" },
          { "name": "status", "in": "query", "schema": { "type": "string", "enum": ["saved","submitted","deployed","terminate","objected"] }, "description": "Filter by status" }
        ],
        "responses": {
          "200": { "description": "OK", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/ListEventTemplatesResponse" } } } },
          "500": { "description": "Internal server error" }
        }
      },
      "post": {
        "tags": ["EventTemplate"],
        "summary": "Create event template",
        "operationId": "createEventTemplate",
        "requestBody": { "required": true, "content": { "application/json": { "schema": { "$ref": "#/components/schemas/CreateEventTemplateRequest" } } } },
        "responses": {
          "201": { "description": "Created", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/EventTemplate" } } } },
          "400": { "description": "Bad request" },
          "500": { "description": "Internal server error" }
        }
      }
    },
    "/v1/workflow/event-template/{id}": {
      "get": {
        "tags": ["EventTemplate"],
        "summary": "Get event template by ID",
        "operationId": "getEventTemplate",
        "parameters": [
          { "name": "id", "in": "path", "required": true, "schema": { "type": "integer", "format": "int64" } }
        ],
        "responses": {
          "200": { "description": "OK", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/ListEventTemplatesResponse" } } } },
          "404": { "description": "Not found" },
          "500": { "description": "Internal server error" }
        }
      }
    },

    "/v1/workflow/workflow": {
      "get": {
        "tags": ["Workflow"],
        "summary": "List workflows",
        "operationId": "listWorkflows",
        "parameters": [
          { "name": "id",     "in": "query", "schema": { "type": "integer", "format": "int64" }, "description": "Filter by id" },
          { "name": "status", "in": "query", "schema": { "type": "string", "enum": ["ready","running","good_end","bad_end","canceled_end","not_match","timeout","error_terminated","error_paused"] }, "description": "Filter by status" }
        ],
        "responses": {
          "200": { "description": "OK", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/ListWorkflowsResponse" } } } },
          "500": { "description": "Internal server error" }
        }
      }
    },
    "/v1/workflow/workflow/{id}": {
      "get": {
        "tags": ["Workflow"],
        "summary": "Get workflow by ID",
        "operationId": "getWorkflow",
        "parameters": [
          { "name": "id", "in": "path", "required": true, "schema": { "type": "integer", "format": "int64" } }
        ],
        "responses": {
          "200": { "description": "OK", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/ListWorkflowsResponse" } } } },
          "404": { "description": "Not found" },
          "500": { "description": "Internal server error" }
        }
      }
    },

    "/v1/workflow/workflow-template": {
      "get": {
        "tags": ["WorkflowTemplate"],
        "summary": "List workflow templates",
        "operationId": "listWorkflowTemplates",
        "parameters": [
          { "name": "id",     "in": "query", "schema": { "type": "integer", "format": "int64" }, "description": "Filter by id" },
          { "name": "status", "in": "query", "schema": { "type": "string", "enum": ["saved","tested","submitted","deployed","terminate","objected"] }, "description": "Filter by status" }
        ],
        "responses": {
          "200": { "description": "OK", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/ListWorkflowTemplatesResponse" } } } },
          "500": { "description": "Internal server error" }
        }
      },
      "post": {
        "tags": ["WorkflowTemplate"],
        "summary": "Create workflow template",
        "operationId": "createWorkflowTemplate",
        "requestBody": { "required": true, "content": { "application/json": { "schema": { "$ref": "#/components/schemas/CreateWorkflowTemplateRequest" } } } },
        "responses": {
          "201": { "description": "Created", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/WorkflowTemplate" } } } },
          "400": { "description": "Bad request" },
          "500": { "description": "Internal server error" }
        }
      }
    },
    "/v1/workflow/workflow-template/{id}": {
      "get": {
        "tags": ["WorkflowTemplate"],
        "summary": "Get workflow template by ID",
        "operationId": "getWorkflowTemplate",
        "parameters": [
          { "name": "id", "in": "path", "required": true, "schema": { "type": "integer", "format": "int64" } }
        ],
        "responses": {
          "200": { "description": "OK", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/ListWorkflowTemplatesResponse" } } } },
          "404": { "description": "Not found" },
          "500": { "description": "Internal server error" }
        }
      }
    },

    "/v1/workflow/node": {
      "get": {
        "tags": ["Node"],
        "summary": "List nodes",
        "operationId": "listNodes",
        "parameters": [
          { "name": "id",     "in": "query", "schema": { "type": "integer", "format": "int64" }, "description": "Filter by id" },
          { "name": "action", "in": "query", "schema": { "type": "string" },                     "description": "Filter by action name" }
        ],
        "responses": {
          "200": { "description": "OK", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/ListNodesResponse" } } } },
          "500": { "description": "Internal server error" }
        }
      },
      "post": {
        "tags": ["Node"],
        "summary": "Create node",
        "operationId": "createNode",
        "requestBody": { "required": true, "content": { "application/json": { "schema": { "$ref": "#/components/schemas/CreateNodeRequest" } } } },
        "responses": {
          "201": { "description": "Created", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Node" } } } },
          "400": { "description": "Bad request" },
          "500": { "description": "Internal server error" }
        }
      }
    },
    "/v1/workflow/node/{id}": {
      "get": {
        "tags": ["Node"],
        "summary": "Get node by ID",
        "operationId": "getNode",
        "parameters": [
          { "name": "id", "in": "path", "required": true, "schema": { "type": "integer", "format": "int64" } }
        ],
        "responses": {
          "200": { "description": "OK", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/ListNodesResponse" } } } },
          "404": { "description": "Not found" },
          "500": { "description": "Internal server error" }
        }
      }
    },

    "/v1/workflow/node-operation": {
      "get": {
        "tags": ["NodeOperation"],
        "summary": "List node operations",
        "operationId": "listNodeOperations",
        "parameters": [
          { "name": "id",          "in": "query", "schema": { "type": "integer", "format": "int64" }, "description": "Filter by id" },
          { "name": "workflow_id", "in": "query", "schema": { "type": "integer", "format": "int64" }, "description": "Filter by workflow id" },
          { "name": "status",      "in": "query", "schema": { "type": "string", "enum": ["pending","executed","failed"] }, "description": "Filter by status" }
        ],
        "responses": {
          "200": { "description": "OK", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/ListNodeOperationsResponse" } } } },
          "500": { "description": "Internal server error" }
        }
      },
      "post": {
        "tags": ["NodeOperation"],
        "summary": "Create node operation (approve / reject / skip)",
        "operationId": "createNodeOperation",
        "requestBody": { "required": true, "content": { "application/json": { "schema": { "$ref": "#/components/schemas/CreateNodeOperationRequest" } } } },
        "responses": {
          "201": { "description": "Created", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/NodeOperation" } } } },
          "400": { "description": "Bad request" },
          "500": { "description": "Internal server error" }
        }
      }
    },
    "/v1/workflow/node-operation/{id}": {
      "get": {
        "tags": ["NodeOperation"],
        "summary": "Get node operation by ID",
        "operationId": "getNodeOperation",
        "parameters": [
          { "name": "id", "in": "path", "required": true, "schema": { "type": "integer", "format": "int64" } }
        ],
        "responses": {
          "200": { "description": "OK", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/ListNodeOperationsResponse" } } } },
          "404": { "description": "Not found" },
          "500": { "description": "Internal server error" }
        }
      }
    },

    "/health": {
      "get": {
        "tags": ["Health"],
        "summary": "Health check",
        "operationId": "healthCheck",
        "responses": { "200": { "description": "Service is healthy" } }
      }
    }
  },

  "components": {
    "schemas": {

      "Event": {
        "type": "object",
        "properties": {
          "id":              { "type": "integer", "format": "int64" },
          "name":            { "type": "string" },
          "identified_info": { "type": "string" },
          "validated_data":  { "type": "string", "description": "JSON text — arbitrary key/value data validated against the EventTemplate's data_schema" },
          "event_type":      { "type": "string" },
          "created_at":      { "type": "string", "format": "date-time" },
          "last_updated":    { "type": "string", "format": "date-time" }
        }
      },
      "ListEventsResponse": {
        "type": "object",
        "properties": {
          "count":   { "type": "integer" },
          "records": { "type": "array", "items": { "$ref": "#/components/schemas/Event" } }
        }
      },
      "CreateEventRequest": {
        "type": "object",
        "required": ["name", "identified_info", "event_type"],
        "properties": {
          "name":            { "type": "string" },
          "identified_info": { "type": "string" },
          "validated_data":  { "type": "string", "description": "JSON text" },
          "event_type":      { "type": "string" }
        }
      },

      "EventTemplate": {
        "type": "object",
        "properties": {
          "id":                       { "type": "integer", "format": "int64" },
          "name":                     { "type": "string" },
          "data_schema":              { "type": "string", "description": "JSON text — schema definition for event validated_data" },
          "related_flow_templates":   { "type": "string", "description": "JSON text — list of WorkflowTemplate names to trigger" },
          "description":              { "type": "string" },
          "status":                   { "type": "string", "enum": ["saved","submitted","deployed","terminate","objected"] },
          "naming_template":          { "type": "string", "description": "Template string using {{$Event.data[\"field\"]}} syntax" },
          "identified_info_template": { "type": "string" },
          "created_at":               { "type": "string", "format": "date-time" },
          "last_updated":             { "type": "string", "format": "date-time" }
        }
      },
      "ListEventTemplatesResponse": {
        "type": "object",
        "properties": {
          "count":   { "type": "integer" },
          "records": { "type": "array", "items": { "$ref": "#/components/schemas/EventTemplate" } }
        }
      },
      "CreateEventTemplateRequest": {
        "type": "object",
        "required": ["name", "data_schema", "description", "identified_info_template"],
        "properties": {
          "name":                     { "type": "string" },
          "data_schema":              { "type": "string", "description": "JSON text" },
          "related_flow_templates":   { "type": "string", "description": "JSON text — list of template names" },
          "description":              { "type": "string" },
          "naming_template":          { "type": "string", "description": "Defaults to name if omitted" },
          "identified_info_template": { "type": "string" }
        }
      },

      "Workflow": {
        "type": "object",
        "properties": {
          "id":               { "type": "integer", "format": "int64" },
          "chains":           { "type": "string", "description": "JSON text — ordered list of ChainNode execution records" },
          "status":           { "type": "string", "enum": ["ready","running","good_end","bad_end","canceled_end","not_match","timeout","error_terminated","error_paused"] },
          "stop":             { "type": "string", "enum": ["not stop","temporary","permanently"] },
          "flow_template_id": { "type": "integer", "format": "int64" },
          "event_id":         { "type": "integer", "format": "int64" },
          "duration":         { "type": "integer", "format": "int64", "description": "Execution duration in seconds" },
          "exit_info":        { "type": "string" },
          "created_at":       { "type": "string", "format": "date-time" },
          "last_updated":     { "type": "string", "format": "date-time" },
          "event_type":       { "type": "string", "description": "Joined from work_flow_event" }
        }
      },
      "ListWorkflowsResponse": {
        "type": "object",
        "properties": {
          "count":   { "type": "integer" },
          "records": { "type": "array", "items": { "$ref": "#/components/schemas/Workflow" } }
        }
      },

      "WorkflowTemplate": {
        "type": "object",
        "properties": {
          "id":                       { "type": "integer", "format": "int64" },
          "name":                     { "type": "string" },
          "nodes":                    { "type": "string", "description": "JSON text — map of node_name → NodeStructure (action, input_schema, output_schema, x_axis, y_axis)" },
          "stage_nodes_relations":    { "type": "string", "description": "JSON text — list of {stage_name, related_nodes[]}" },
          "connections":              { "type": "string", "description": "JSON text — map of node_name → ConnectionNode (input_expressions, condition_branches)" },
          "first_node_name":          { "type": "string" },
          "invoke_by":                { "type": "string", "enum": ["outer","inner"] },
          "status":                   { "type": "string", "enum": ["saved","tested","submitted","deployed","terminate","objected"] },
          "version":                  { "type": "integer", "format": "int32" },
          "is_enable":                { "type": "boolean" },
          "hidden_inputs_and_outputs":{ "type": "string", "description": "JSON text — list of field names to redact in the UI" },
          "created_at":               { "type": "string", "format": "date-time" },
          "last_updated":             { "type": "string", "format": "date-time" }
        }
      },
      "ListWorkflowTemplatesResponse": {
        "type": "object",
        "properties": {
          "count":   { "type": "integer" },
          "records": { "type": "array", "items": { "$ref": "#/components/schemas/WorkflowTemplate" } }
        }
      },
      "CreateWorkflowTemplateRequest": {
        "type": "object",
        "required": ["name", "nodes", "connections", "first_node_name"],
        "properties": {
          "name":                     { "type": "string" },
          "nodes":                    { "type": "string", "description": "JSON text" },
          "stage_nodes_relations":    { "type": "string", "description": "JSON text" },
          "connections":              { "type": "string", "description": "JSON text" },
          "first_node_name":          { "type": "string" },
          "invoke_by":                { "type": "string", "enum": ["outer","inner"], "default": "outer" },
          "hidden_inputs_and_outputs":{ "type": "string", "description": "JSON text — defaults to []" }
        }
      },

      "Node": {
        "type": "object",
        "properties": {
          "id":            { "type": "integer", "format": "int64" },
          "action":        { "type": "string", "description": "Unique action name — must match a registered driver function" },
          "input_schema":  { "type": "string", "description": "JSON text — SchemaStructure {properties, required_params}" },
          "output_schema": { "type": "string", "description": "JSON text — SchemaStructure {properties, required_params}" },
          "created_at":    { "type": "string", "format": "date-time" },
          "last_updated":  { "type": "string", "format": "date-time" }
        }
      },
      "ListNodesResponse": {
        "type": "object",
        "properties": {
          "count":   { "type": "integer" },
          "records": { "type": "array", "items": { "$ref": "#/components/schemas/Node" } }
        }
      },
      "CreateNodeRequest": {
        "type": "object",
        "required": ["action"],
        "properties": {
          "action":        { "type": "string" },
          "input_schema":  { "type": "string", "description": "JSON text — defaults to []" },
          "output_schema": { "type": "string", "description": "JSON text — defaults to []" }
        }
      },

      "NodeOperation": {
        "type": "object",
        "properties": {
          "id":             { "type": "integer", "format": "int64" },
          "workflow_id":    { "type": "integer", "format": "int64" },
          "node_index":     { "type": "integer", "format": "int32", "description": "Index of the chain node this operation targets" },
          "operation":      { "type": "string", "enum": ["approve","reject","skip"] },
          "operator":       { "type": "string", "description": "Username / ID of the person performing the operation" },
          "status":         { "type": "string", "enum": ["pending","executed","failed"] },
          "created_at":     { "type": "string", "format": "date-time" },
          "executed_at":    { "type": "string", "format": "date-time" },
          "execution_info": { "type": "string" }
        }
      },
      "ListNodeOperationsResponse": {
        "type": "object",
        "properties": {
          "count":   { "type": "integer" },
          "records": { "type": "array", "items": { "$ref": "#/components/schemas/NodeOperation" } }
        }
      },
      "CreateNodeOperationRequest": {
        "type": "object",
        "required": ["workflow_id", "node_index", "operation", "operator"],
        "properties": {
          "workflow_id": { "type": "integer", "format": "int64" },
          "node_index":  { "type": "integer", "format": "int32" },
          "operation":   { "type": "string", "enum": ["approve","reject","skip"] },
          "operator":    { "type": "string" }
        }
      }

    }
  }
};

SwaggerUIBundle({
  spec: spec,
  dom_id: '#swagger-ui',
  deepLinking: true,
  presets: [SwaggerUIBundle.presets.apis, SwaggerUIBundle.SwaggerUIStandalonePreset],
  layout: "BaseLayout"
});
</script>
</body>
</html>`
