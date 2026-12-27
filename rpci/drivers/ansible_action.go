package drivers

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"lighthouse-flow-go/rpci/engine/actions"
	lf "lighthouse-flow-go/protos"
)

// gnsAnsibleClient skips TLS verification — matches Python's verify=False on all
// GNS Ansible calls.
var gnsAnsibleClient = &http.Client{
	Timeout: 30 * time.Second,
	Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec
	},
}

// certRenewBase returns the base URL for the cert-renew endpoints.
// Matches Python: f"{settings.GNS_ANSIBLE_URL}/gns_ansible/api/v1/load-balancer/cert-renew"
func certRenewBase() string {
	return os.Getenv("GNS_ANSIBLE_URL") + "/gns_ansible/api/v1/load-balancer/cert-renew"
}

// RegisterAnsibleActions registers all GNS Ansible trigger/collect pairs.
// Call from main.go at startup — no external dependencies beyond env vars.
func RegisterAnsibleActions() {
	actions.RegisterAction("retrieve_serial_number__trigger", actions.ActionTypeTrigger, retrieveSerialNumberTrigger)
	actions.RegisterAction("retrieve_serial_number__collect", actions.ActionTypeCollect, retrieveSerialNumberCollect)

	actions.RegisterAction("retrieve_cert_info__trigger", actions.ActionTypeTrigger, retrieveCertInfoTrigger)
	actions.RegisterAction("retrieve_cert_info__collect", actions.ActionTypeCollect, retrieveCertInfoCollect)

	actions.RegisterAction("generate_csr_and_pk__trigger", actions.ActionTypeTrigger, generateCsrAndPkTrigger)
	actions.RegisterAction("generate_csr_and_pk__collect", actions.ActionTypeCollect, generateCsrAndPkCollect)

	actions.RegisterAction("import_pk__trigger", actions.ActionTypeTrigger, importPkTrigger)
	actions.RegisterAction("import_pk__collect", actions.ActionTypeCollect, importPkCollect)

	actions.RegisterAction("import_cert__trigger", actions.ActionTypeTrigger, importCertTrigger)
	actions.RegisterAction("import_cert__collect", actions.ActionTypeCollect, importCertCollect)

	actions.RegisterAction("save_config__trigger", actions.ActionTypeTrigger, saveConfigTrigger)
	actions.RegisterAction("save_config__collect", actions.ActionTypeCollect, saveConfigCollect)

	actions.RegisterAction("check_if_cert_in_use__trigger", actions.ActionTypeTrigger, checkIfCertInUseTrigger)
	actions.RegisterAction("check_if_cert_in_use__collect", actions.ActionTypeCollect, checkIfCertInUseCollect)

	actions.RegisterAction("retrieve_infos_for_activation_cert__trigger", actions.ActionTypeTrigger, retrieveInfosForActivationCertTrigger)
	actions.RegisterAction("retrieve_infos_for_activation_cert__collect", actions.ActionTypeCollect, retrieveInfosForActivationCertCollect)

	actions.RegisterAction("activation_cert__trigger", actions.ActionTypeTrigger, activationCertTrigger)
	actions.RegisterAction("activation_cert__collect", actions.ActionTypeCollect, activationCertCollect)
}

// ── shared helpers ────────────────────────────────────────────────────────────

// ansiblePost POSTs JSON to the given GNS Ansible endpoint and returns the task_id.
// All trigger actions follow this same pattern.
func ansiblePost(endpoint string, payload map[string]any) (string, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("ansiblePost marshal: %w", err)
	}

	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("ansiblePost build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := gnsAnsibleClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("ansiblePost request: %w", err)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("ansiblePost status %d: %s", resp.StatusCode, respBody)
	}

	var result struct {
		TaskID string `json:"task_id"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return "", fmt.Errorf("ansiblePost parse: %w", err)
	}
	return result.TaskID, nil
}

// collectAnsibleResult polls GET /gns_ansible/api/v1/task/result/{task_id}/.
//
// Returns:
//
//	(outerResult, nil) — task succeeded; outerResult is {"error":…,"result":…}
//	(nil, nil)         — task still pending (PENDING/RECEIVED/STARTED/RETRY)
//	(nil, error)       — HTTP error or task FAILURE
//
// Matches Python's collect_result_by_task_id in ansible_driver.py.
func collectAnsibleResult(taskID string) (map[string]any, error) {
	url := os.Getenv("GNS_ANSIBLE_URL") + "/gns_ansible/api/v1/task/result/" + taskID + "/"

	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("collectAnsibleResult build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := gnsAnsibleClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("collectAnsibleResult request: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("collectAnsibleResult status %d: %s", resp.StatusCode, body)
	}

	var data struct {
		State  string         `json:"state"`
		Result map[string]any `json:"result"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, fmt.Errorf("collectAnsibleResult parse: %w", err)
	}

	// Celery UNREADY_STATES: PENDING, RECEIVED, STARTED, RETRY
	switch data.State {
	case "PENDING", "RECEIVED", "STARTED", "RETRY":
		return nil, nil // still running
	case "FAILURE":
		return nil, fmt.Errorf("collectAnsibleResult: task %s FAILED: %v", taskID, data.Result)
	case "SUCCESS":
		return data.Result, nil // {"error":…, "result":…, "executed_commands":…}
	default:
		return nil, nil // unknown state — treat as pending
	}
}

// checkAnsibleError checks the "error" key in the outer result dict.
// Matches Python: assert result["error"] is None, f"{result['error']}"
func checkAnsibleError(outer map[string]any, action string) error {
	if errVal := outer["error"]; errVal != nil {
		return fmt.Errorf("%s: ansible task error: %v", action, errVal)
	}
	return nil
}

// innerResult extracts outer["result"] as a map.
func innerResult(outer map[string]any, action string) (map[string]any, error) {
	raw, ok := outer["result"]
	if !ok {
		return nil, fmt.Errorf("%s: missing 'result' in ansible response", action)
	}
	inner, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s: 'result' is not a map (got %T)", action, raw)
	}
	return inner, nil
}

// ── retrieve_serial_number ────────────────────────────────────────────────────

func retrieveSerialNumberTrigger(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	taskID, err := ansiblePost(certRenewBase()+"/retrieve_serial_number/", map[string]any{
		"hostname":   inputs["hostname"],
		"cert_name":  inputs["cert_name"],
		"partition":  inputs["partition"],
	})
	if err != nil {
		return nil, fmt.Errorf("retrieve_serial_number__trigger: %w", err)
	}
	return map[string]any{"task_id": taskID}, nil
}

func retrieveSerialNumberCollect(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	taskID, _ := inputs["task_id"].(string)
	outer, err := collectAnsibleResult(taskID)
	if err != nil || outer == nil {
		return nil, err
	}
	if err := checkAnsibleError(outer, "retrieve_serial_number__collect"); err != nil {
		return nil, err
	}
	inner, err := innerResult(outer, "retrieve_serial_number__collect")
	if err != nil {
		return nil, err
	}
	return map[string]any{"serial_number": inner["serial_number"]}, nil
}

// ── retrieve_cert_info ────────────────────────────────────────────────────────

func retrieveCertInfoTrigger(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	taskID, err := ansiblePost(certRenewBase()+"/retrieve_cert_info/", map[string]any{
		"hostname":   inputs["hostname"],
		"cert_name":  inputs["cert_name"],
		"partition":  inputs["partition"],
	})
	if err != nil {
		return nil, fmt.Errorf("retrieve_cert_info__trigger: %w", err)
	}
	return map[string]any{"task_id": taskID}, nil
}

// retrieve_cert_info__collect returns the cert_info dict with success=true added.
// Python: cert_infos = result["result"]["cert_info"]; cert_infos["success"] = True
func retrieveCertInfoCollect(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	taskID, _ := inputs["task_id"].(string)
	outer, err := collectAnsibleResult(taskID)
	if err != nil || outer == nil {
		return nil, err
	}
	if err := checkAnsibleError(outer, "retrieve_cert_info__collect"); err != nil {
		return nil, err
	}
	inner, err := innerResult(outer, "retrieve_cert_info__collect")
	if err != nil {
		return nil, err
	}
	certInfos, ok := inner["cert_info"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("retrieve_cert_info__collect: missing cert_info in result")
	}
	certInfos["success"] = true
	return certInfos, nil
}

// ── generate_csr_and_pk ───────────────────────────────────────────────────────

func generateCsrAndPkTrigger(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	emailAddress, _ := inputs["email_address"].(string)
	if emailAddress == "" {
		emailAddress = os.Getenv("CERT_DEFAULT_EMAIL_ADDRESS")
	}

	taskID, err := ansiblePost(certRenewBase()+"/generate_csr_and_pk/", map[string]any{
		"hostname":                 inputs["hostname"],
		"cert_name":                inputs["cert_name"],
		"common_name":              inputs["common_name"],
		"country":                  inputs["country"],
		"subject_alternative_name": inputs["subject_alternative_name"],
		"organization":             inputs["organization"],
		"city":                     inputs["city"],
		"ou":                       inputs["ou"],
		"state":                    inputs["state"],
		"email_address":            emailAddress,
	})
	if err != nil {
		return nil, fmt.Errorf("generate_csr_and_pk__trigger: %w", err)
	}
	return map[string]any{"task_id": taskID}, nil
}

// generate_csr_and_pk__collect returns the inner result dict with success=true added.
// Python: csr_content = result["result"]; csr_content["success"] = True
func generateCsrAndPkCollect(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	taskID, _ := inputs["task_id"].(string)
	outer, err := collectAnsibleResult(taskID)
	if err != nil || outer == nil {
		return nil, err
	}
	if err := checkAnsibleError(outer, "generate_csr_and_pk__collect"); err != nil {
		return nil, err
	}
	inner, err := innerResult(outer, "generate_csr_and_pk__collect")
	if err != nil {
		return nil, err
	}
	inner["success"] = true
	return inner, nil
}

// ── import_pk ─────────────────────────────────────────────────────────────────

func importPkTrigger(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	taskID, err := ansiblePost(certRenewBase()+"/import_private_key/", map[string]any{
		"src_host":  inputs["src_host"],
		"key_name":  inputs["key_name"],
		"dest_host": inputs["dest_host"],
	})
	if err != nil {
		return nil, fmt.Errorf("import_pk__trigger: %w", err)
	}
	return map[string]any{"task_id": taskID}, nil
}

func importPkCollect(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	taskID, _ := inputs["task_id"].(string)
	outer, err := collectAnsibleResult(taskID)
	if err != nil || outer == nil {
		return nil, err
	}
	if err := checkAnsibleError(outer, "import_pk__collect"); err != nil {
		return nil, err
	}
	return innerResult(outer, "import_pk__collect")
}

// ── import_cert ───────────────────────────────────────────────────────────────

func importCertTrigger(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	taskID, err := ansiblePost(certRenewBase()+"/import_cert/", map[string]any{
		"hostname":      inputs["hostname"],
		"cert_content":  inputs["cert_content"],
		"new_cert_name": inputs["new_cert_name"],
	})
	if err != nil {
		return nil, fmt.Errorf("import_cert__trigger: %w", err)
	}
	return map[string]any{"task_id": taskID}, nil
}

func importCertCollect(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	taskID, _ := inputs["task_id"].(string)
	outer, err := collectAnsibleResult(taskID)
	if err != nil || outer == nil {
		return nil, err
	}
	if err := checkAnsibleError(outer, "import_cert__collect"); err != nil {
		return nil, err
	}
	return innerResult(outer, "import_cert__collect")
}

// ── save_config ───────────────────────────────────────────────────────────────

func saveConfigTrigger(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	taskID, err := ansiblePost(certRenewBase()+"/save_config/", map[string]any{
		"hostname": inputs["hostname"],
	})
	if err != nil {
		return nil, fmt.Errorf("save_config__trigger: %w", err)
	}
	return map[string]any{"task_id": taskID}, nil
}

func saveConfigCollect(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	taskID, _ := inputs["task_id"].(string)
	outer, err := collectAnsibleResult(taskID)
	if err != nil || outer == nil {
		return nil, err
	}
	if err := checkAnsibleError(outer, "save_config__collect"); err != nil {
		return nil, err
	}
	return innerResult(outer, "save_config__collect")
}

// ── check_if_cert_in_use ──────────────────────────────────────────────────────

func checkIfCertInUseTrigger(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	taskID, err := ansiblePost(certRenewBase()+"/check_if_cert_in_use/", map[string]any{
		"hostname":   inputs["hostname"],
		"cert_name":  inputs["cert_name"],
		"partition":  inputs["partition"],
	})
	if err != nil {
		return nil, fmt.Errorf("check_if_cert_in_use__trigger: %w", err)
	}
	return map[string]any{"task_id": taskID}, nil
}

func checkIfCertInUseCollect(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	taskID, _ := inputs["task_id"].(string)
	outer, err := collectAnsibleResult(taskID)
	if err != nil || outer == nil {
		return nil, err
	}
	if err := checkAnsibleError(outer, "check_if_cert_in_use__collect"); err != nil {
		return nil, err
	}
	return innerResult(outer, "check_if_cert_in_use__collect")
}

// ── retrieve_infos_for_activation_cert ───────────────────────────────────────

func retrieveInfosForActivationCertTrigger(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	taskID, err := ansiblePost(certRenewBase()+"/retrieve_infos_for_activation_cert/", map[string]any{
		"hostname":      inputs["hostname"],
		"cert_name":     inputs["cert_name"],
		"new_cert_name": inputs["new_cert_name"],
		"partition":     inputs["partition"],
	})
	if err != nil {
		return nil, fmt.Errorf("retrieve_infos_for_activation_cert__trigger: %w", err)
	}
	return map[string]any{"task_id": taskID}, nil
}

func retrieveInfosForActivationCertCollect(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	taskID, _ := inputs["task_id"].(string)
	outer, err := collectAnsibleResult(taskID)
	if err != nil || outer == nil {
		return nil, err
	}
	if err := checkAnsibleError(outer, "retrieve_infos_for_activation_cert__collect"); err != nil {
		return nil, err
	}
	return innerResult(outer, "retrieve_infos_for_activation_cert__collect")
}

// ── activation_cert ───────────────────────────────────────────────────────────

// activation_cert__trigger loops over retrieve_info_list and fires one Ansible
// task per SSL profile. Returns {"task_ids": [...]} for the collect to poll.
// Matches Python: for info in retrieve_info_list: POST → collect task_ids list.
func activationCertTrigger(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	hostname, _ := inputs["hostname"].(string)
	rawList, _ := inputs["retrieve_info_list"].([]any)

	taskIDs := make([]string, 0, len(rawList))
	for i, item := range rawList {
		info, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("activation_cert__trigger: item %d is not a map", i)
		}
		taskID, err := ansiblePost(certRenewBase()+"/activation_cert/", map[string]any{
			"hostname":      hostname,
			"ssl_profile":   info["ssl_profile"],
			"cert_key_chain": info["cert_key_chain"],
			"new_cert_name": info["new_cert_name"],
			"new_key_name":  info["new_key_name"],
		})
		if err != nil {
			return nil, fmt.Errorf("activation_cert__trigger[%d]: %w", i, err)
		}
		taskIDs = append(taskIDs, taskID)
	}
	return map[string]any{"task_ids": taskIDs}, nil
}

// activation_cert__collect waits for all activation task IDs to complete.
// Returns nil,nil if any task is still running (engine retries next tick).
// Returns {"success": true} only when every task has succeeded.
// Matches Python: for task_id in task_ids: if not result: return None
func activationCertCollect(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	rawIDs, _ := inputs["task_ids"].([]any)

	for i, raw := range rawIDs {
		taskID, _ := raw.(string)
		outer, err := collectAnsibleResult(taskID)
		if err != nil {
			return nil, fmt.Errorf("activation_cert__collect[%d]: %w", i, err)
		}
		if outer == nil {
			return nil, nil // this task still running — retry whole collect next tick
		}
		if err := checkAnsibleError(outer, fmt.Sprintf("activation_cert__collect[%d]", i)); err != nil {
			return nil, err
		}
	}
	return map[string]any{"success": true}, nil
}
