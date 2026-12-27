package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"

	"lighthouse-flow-go/rpci/config"
	lf "lighthouse-flow-go/protos"
	"lighthouse-flow-go/rpci"
	"lighthouse-flow-go/rpci/drivers"
)

type HTTPHandler struct {
	server *rpci.Server
}

func NewHTTPHandler(server *rpci.Server) *HTTPHandler {
	return &HTTPHandler{server: server}
}

// ── helpers ────────────────────────────────────────────────────────────────

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Default().Error("writeJSON encode", "err", err)
	}
}

func writeCreated(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Default().Error("writeCreated encode", "err", err)
	}
}

func parseIDFromPath(path, prefix string) (int64, error) {
	path = strings.TrimSuffix(strings.TrimSpace(path), "/")
	if !strings.HasPrefix(path, prefix+"/") {
		return 0, nil
	}
	seg := strings.TrimPrefix(path, prefix+"/")
	if seg == "" {
		return 0, nil
	}
	return strconv.ParseInt(seg, 10, 64)
}

// ── event ──────────────────────────────────────────────────────────────────

func (h *HTTPHandler) EventHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	log := LoggerFromCtx(ctx)
	const prefix = "/v1/workflow/event"

	switch r.Method {
	case http.MethodGet:
		id, err := parseIDFromPath(r.URL.Path, prefix)
		if err != nil {
			http.Error(w, "invalid id", http.StatusBadRequest)
			return
		}
		if id == 0 {
			if qs := r.URL.Query().Get("id"); qs != "" {
				id, _ = strconv.ParseInt(qs, 10, 64)
			}
		}
		eventType := r.URL.Query().Get("event_type")
		resp, err := h.server.ListEvents(ctx, id, eventType)
		if err != nil {
			log.Error("ListEvents", "err", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if id > 0 && resp.Count == 0 {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		writeJSON(w, resp)

	case http.MethodPost:
		var req lf.CreateEventRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		event, err := h.server.CreateEvent(ctx, &req)
		if err != nil {
			log.Error("CreateEvent", "err", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeCreated(w, event)

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// ── event_template ─────────────────────────────────────────────────────────

func (h *HTTPHandler) EventTemplateHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	log := LoggerFromCtx(ctx)
	const prefix = "/v1/workflow/event-template"

	switch r.Method {
	case http.MethodGet:
		id, err := parseIDFromPath(r.URL.Path, prefix)
		if err != nil {
			http.Error(w, "invalid id", http.StatusBadRequest)
			return
		}
		if id == 0 {
			if qs := r.URL.Query().Get("id"); qs != "" {
				id, _ = strconv.ParseInt(qs, 10, 64)
			}
		}
		status := r.URL.Query().Get("status")
		resp, err := h.server.ListEventTemplates(ctx, id, status)
		if err != nil {
			log.Error("ListEventTemplates", "err", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if id > 0 && resp.Count == 0 {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		writeJSON(w, resp)

	case http.MethodPost:
		var req lf.CreateEventTemplateRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		et, err := h.server.CreateEventTemplate(ctx, &req)
		if err != nil {
			log.Error("CreateEventTemplate", "err", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeCreated(w, et)

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// ── workflow ───────────────────────────────────────────────────────────────

func (h *HTTPHandler) WorkflowHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	log := LoggerFromCtx(ctx)
	const prefix = "/v1/workflow/workflow"

	switch r.Method {
	case http.MethodGet:
		if vizPath, ok := strings.CutSuffix(r.URL.Path, "/viz"); ok {
			id, err := parseIDFromPath(vizPath, prefix)
			if err != nil || id == 0 {
				http.Error(w, "invalid workflow id for viz", http.StatusBadRequest)
				return
			}
			h.handleWorkflowViz(w, r, id)
			return
		}

		id, err := parseIDFromPath(r.URL.Path, prefix)
		if err != nil {
			http.Error(w, "invalid id", http.StatusBadRequest)
			return
		}
		if id == 0 {
			if qs := r.URL.Query().Get("id"); qs != "" {
				id, _ = strconv.ParseInt(qs, 10, 64)
			}
		}
		status := r.URL.Query().Get("status")
		resp, err := h.server.ListWorkflows(ctx, id, status)
		if err != nil {
			log.Error("ListWorkflows", "err", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if id > 0 && resp.Count == 0 {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		writeJSON(w, resp)

	case http.MethodPost:
		if retryPath, ok := strings.CutSuffix(r.URL.Path, "/retry"); ok {
			id, err := parseIDFromPath(retryPath, prefix)
			if err != nil || id == 0 {
				http.Error(w, "invalid workflow id for retry", http.StatusBadRequest)
				return
			}
			h.handleWorkflowRetry(w, r, id)
			return
		}

		var req lf.CreateWorkflowRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		wf, err := h.server.CreateWorkflow(ctx, &req)
		if err != nil {
			log.Error("CreateWorkflow", "err", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeCreated(w, wf)

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (h *HTTPHandler) handleWorkflowRetry(w http.ResponseWriter, r *http.Request, workflowID int64) {
	ctx := r.Context()
	log := LoggerFromCtx(ctx)

	var body struct {
		NodeIndex int `json:"node_index"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	if err := h.server.RetryWorkflowFromNode(ctx, workflowID, body.NodeIndex); err != nil {
		log.Error("RetryWorkflowFromNode", "workflow_id", workflowID, "err", err)
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	resp, err := h.server.ListWorkflows(ctx, workflowID, "")
	if err != nil || resp.Count == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, resp.Records[0])
}

// ── workflow_template ──────────────────────────────────────────────────────

func (h *HTTPHandler) WorkflowTemplateHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	log := LoggerFromCtx(ctx)
	const prefix = "/v1/workflow/workflow-template"

	id, err := parseIDFromPath(r.URL.Path, prefix)
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}

	switch r.Method {
	case http.MethodGet:
		if id == 0 {
			if qs := r.URL.Query().Get("id"); qs != "" {
				id, _ = strconv.ParseInt(qs, 10, 64)
			}
		}
		status := r.URL.Query().Get("status")
		resp, err := h.server.ListWorkflowTemplates(ctx, id, status)
		if err != nil {
			log.Error("ListWorkflowTemplates", "err", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if id > 0 && resp.Count == 0 {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		writeJSON(w, resp)

	case http.MethodPost:
		var req lf.CreateWorkflowTemplateRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		wt, err := h.server.CreateWorkflowTemplate(ctx, &req)
		if err != nil {
			log.Error("CreateWorkflowTemplate", "err", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeCreated(w, wt)

	case http.MethodPatch:
		if id == 0 {
			http.Error(w, "id required for PATCH", http.StatusBadRequest)
			return
		}
		var req lf.UpdateWorkflowTemplateRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		wt, err := h.server.UpdateWorkflowTemplate(ctx, id, &req)
		if err != nil {
			log.Error("UpdateWorkflowTemplate", "id", id, "err", err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, wt)

	case http.MethodDelete:
		if id == 0 {
			http.Error(w, "id required for DELETE", http.StatusBadRequest)
			return
		}
		if err := h.server.DeleteWorkflowTemplate(ctx, id); err != nil {
			log.Error("DeleteWorkflowTemplate", "id", id, "err", err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// ── node ───────────────────────────────────────────────────────────────────

func (h *HTTPHandler) NodeHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	log := LoggerFromCtx(ctx)
	const prefix = "/v1/workflow/node"

	switch r.Method {
	case http.MethodGet:
		id, err := parseIDFromPath(r.URL.Path, prefix)
		if err != nil {
			http.Error(w, "invalid id", http.StatusBadRequest)
			return
		}
		if id == 0 {
			if qs := r.URL.Query().Get("id"); qs != "" {
				id, _ = strconv.ParseInt(qs, 10, 64)
			}
		}
		action := r.URL.Query().Get("action")
		resp, err := h.server.ListNodes(ctx, id, action)
		if err != nil {
			log.Error("ListNodes", "err", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if id > 0 && resp.Count == 0 {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		writeJSON(w, resp)

	case http.MethodPost:
		var req lf.CreateNodeRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		node, err := h.server.CreateNode(ctx, &req)
		if err != nil {
			log.Error("CreateNode", "err", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeCreated(w, node)

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// ── node_operation ─────────────────────────────────────────────────────────

func (h *HTTPHandler) NodeOperationHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	log := LoggerFromCtx(ctx)
	const prefix = "/v1/workflow/node-operation"

	switch r.Method {
	case http.MethodGet:
		id, err := parseIDFromPath(r.URL.Path, prefix)
		if err != nil {
			http.Error(w, "invalid id", http.StatusBadRequest)
			return
		}
		if id == 0 {
			if qs := r.URL.Query().Get("id"); qs != "" {
				id, _ = strconv.ParseInt(qs, 10, 64)
			}
		}
		var workflowID int64
		if qs := r.URL.Query().Get("workflow_id"); qs != "" {
			workflowID, _ = strconv.ParseInt(qs, 10, 64)
		}
		status := r.URL.Query().Get("status")
		resp, err := h.server.ListNodeOperations(ctx, id, workflowID, status)
		if err != nil {
			log.Error("ListNodeOperations", "err", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if id > 0 && resp.Count == 0 {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		writeJSON(w, resp)

	case http.MethodPost:
		var req lf.CreateNodeOperationRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		op, err := h.server.CreateNodeOperation(ctx, &req)
		if err != nil {
			log.Error("CreateNodeOperation", "err", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeCreated(w, op)

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// ── zto_maintenance_record ─────────────────────────────────────────────────

func (h *HTTPHandler) ZtoMaintenanceRecordHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	log := LoggerFromCtx(ctx)
	const prefix = "/v1/workflow/zto-maintenance-record"

	id, err := parseIDFromPath(r.URL.Path, prefix)
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}

	switch r.Method {
	case http.MethodGet:
		if id == 0 {
			if qs := r.URL.Query().Get("id"); qs != "" {
				id, _ = strconv.ParseInt(qs, 10, 64)
			}
		}
		resp, err := h.server.ListZtoMaintenanceRecords(ctx, id)
		if err != nil {
			log.Error("ListZtoMaintenanceRecords", "err", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if id > 0 && resp.Count == 0 {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		writeJSON(w, resp)

	case http.MethodPost:
		var req lf.CreateZtoMaintenanceRecordRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			log.Error("decode request body", "err", err)
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		log.Info("CreateZtoMaintenanceRecord request",
			"network_name", req.NetworkName,
			"region", req.Region,
			"device_type", req.DeviceType,
			"plan_start_at", req.PlanStartAt,
			"plan_end_at", req.PlanEndAt,
			"requester", req.Requester,
		)
		if err := validateZtoMaintenanceRecordRequest(ctx, &req); err != nil {
			var apiErr *drivers.ErrAPIUnavailable
			if errors.As(err, &apiErr) {
				log.Error("validation failed: vendor API unavailable", "err", err,
					"network_name", req.NetworkName,
					"device_type", req.DeviceType,
				)
				http.Error(w, err.Error(), http.StatusInternalServerError)
			} else {
				log.Error("validation failed: bad request", "err", err,
					"network_name", req.NetworkName,
					"device_type", req.DeviceType,
				)
				http.Error(w, err.Error(), http.StatusBadRequest)
			}
			return
		}
		record, err := h.server.CreateZtoMaintenanceRecord(ctx, &req)
		if err != nil {
			log.Error("CreateZtoMaintenanceRecord db write failed", "err", err,
				"network_name", req.NetworkName,
				"device_type", req.DeviceType,
			)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		log.Info("created ZTO record", "id", record.ID)
		writeCreated(w, record)

	case http.MethodPatch:
		if id == 0 {
			http.Error(w, "id required for PATCH", http.StatusBadRequest)
			return
		}
		var req lf.UpdateZtoMaintenanceRecordRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			log.Error("decode request body", "err", err)
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		record, err := h.server.UpdateZtoMaintenanceRecord(ctx, id, &req)
		if err != nil {
			log.Error("UpdateZtoMaintenanceRecord", "id", id, "err", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, record)

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// ── zto_maintenance_record validation ─────────────────────────────────────

var validDeviceTypes = map[string]bool{
	config.DeviceTypeMX:           true,
	config.DeviceTypeAP:           true,
	config.DeviceTypeSwitchWithAP: true,
	config.DeviceTypeWholeNetwork: true,
}

func validateZtoMaintenanceRecordRequest(ctx context.Context, req *lf.CreateZtoMaintenanceRecordRequest) error {
	if req.DeviceType == "" {
		return fmt.Errorf("device_type is required")
	}
	if !validDeviceTypes[req.DeviceType] {
		return fmt.Errorf("invalid device_type %q: must be one of: %s, %s, %s, %s",
			req.DeviceType,
			config.DeviceTypeMX,
			config.DeviceTypeAP,
			config.DeviceTypeSwitchWithAP,
			config.DeviceTypeWholeNetwork,
		)
	}
	if len(req.NetworkName) == 0 && req.Region == "" {
		return fmt.Errorf("network_name or region must be provided")
	}
	if req.NetworkName == nil {
		req.NetworkName = []string{}
	}
	if req.PlanStartAt == "" {
		return fmt.Errorf("plan_start_at is required")
	}
	if req.PlanEndAt == "" {
		return fmt.Errorf("plan_end_at is required")
	}
	requester := req.Requester
	if requester == "" {
		requester = req.OrgName
	}
	if requester == "" {
		return fmt.Errorf("requester (or orgName) is required")
	}

	if os.Getenv("ENABLE_PREFLIGHT_VALIDATION") != "true" {
		return nil
	}

	needsMeraki := req.DeviceType == config.DeviceTypeMX ||
		req.DeviceType == config.DeviceTypeSwitchWithAP ||
		req.DeviceType == config.DeviceTypeWholeNetwork
	needsMist := req.DeviceType == config.DeviceTypeAP ||
		req.DeviceType == config.DeviceTypeSwitchWithAP ||
		req.DeviceType == config.DeviceTypeWholeNetwork

	if needsMeraki && needsMist {
		return drivers.ValidateMixedNetworks(ctx, req.NetworkName, req.Region)
	}
	if needsMeraki {
		return drivers.ValidateMerakiNetworks(ctx, req.NetworkName, req.Region)
	}
	if needsMist {
		return drivers.ValidateMistSites(ctx, req.NetworkName)
	}
	return nil
}
