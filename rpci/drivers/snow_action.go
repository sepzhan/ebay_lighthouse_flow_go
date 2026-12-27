package drivers

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"lighthouse-flow-go/rpci/engine/actions"
	lf "lighthouse-flow-go/protos"
	corpproxy "lighthouse-flow-go/rpci/proxy"
)

// ── HTTP clients ──────────────────────────────────────────────────────────────

// snowExtHTTPClient routes through tproxy — SNOW_HOST (ebayinctest.service-now.com)
// is external SaaS on the internet.
// Used for: OAuth token fetch, GET change_request.
var snowExtHTTPClient = &http.Client{
	Timeout: 30 * time.Second,
	Transport: &http.Transport{
		Proxy:           corpproxy.TProxy(),
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec
	},
}

// snowHTTPClient is direct (no proxy) for SNOW_VIP_HOST — an internal Tess VIP
// (ebaysnowestest.ebaysnq.svc.130.tess.io) not reachable via the corporate proxy.
// Used for: POST to /api/message/send.
var snowHTTPClient = &http.Client{
	Timeout: 30 * time.Second,
	Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec
	},
}

var mmiHTTPClient = &http.Client{
	Timeout: 5 * time.Second,
	Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec
	},
}

var slackBotHTTPClient = &http.Client{
	Timeout: 10 * time.Second,
	Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec
	},
}

// ── SNow OAuth token cache ────────────────────────────────────────────────────
// Matches Python's SNow class: caches the access token in-process and refreshes on 401.

var snowAuth = &struct {
	mu    sync.Mutex
	token string
}{}

func getSnowToken() (string, error) {
	snowAuth.mu.Lock()
	defer snowAuth.mu.Unlock()
	if snowAuth.token != "" {
		return snowAuth.token, nil
	}
	return refreshSnowTokenLocked()
}

// refreshSnowTokenLocked fetches a new access token via OAuth2 password grant.
// Caller must hold snowAuth.mu.
// Matches Python gns_api/snow.py: grant_type=password + client_id + client_secret + username + password.
func refreshSnowTokenLocked() (string, error) {
	form := url.Values{}
	form.Set("grant_type", "password")
	form.Set("client_id", os.Getenv("SNOW_CLIENT_ID"))
	form.Set("client_secret", os.Getenv("SNOW_CLIENT_SECRET"))
	form.Set("username", os.Getenv("SNOW_USERNAME"))
	form.Set("password", os.Getenv("SNOW_PASSWORD"))

	req, err := http.NewRequest(http.MethodPost,
		os.Getenv("SNOW_HOST")+"/oauth_token.do",
		strings.NewReader(form.Encode()),
	)
	if err != nil {
		return "", fmt.Errorf("refreshSnowToken: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := snowExtHTTPClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("refreshSnowToken: request: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("refreshSnowToken: status %d: %s", resp.StatusCode, body)
	}

	var result struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", fmt.Errorf("refreshSnowToken: parse: %w", err)
	}
	snowAuth.token = result.AccessToken
	return snowAuth.token, nil
}

// ── SNow HTTP helpers ─────────────────────────────────────────────────────────

// snowPost POSTs JSON to SNOW_VIP_HOST/api/message/send using the direct (no-proxy)
// client — SNOW_VIP_HOST is an internal Tess VIP unreachable via the corporate proxy.
func snowPost(body map[string]any) (map[string]any, error) {
	return snowDoRequest(snowHTTPClient, http.MethodPost,
		os.Getenv("SNOW_VIP_HOST")+"/api/message/send", body, nil)
}

// snowGetCR queries GET /api/now/table/change_request on SNOW_HOST using the
// proxy client — SNOW_HOST is an external SaaS endpoint.
func snowGetCR(sysparmQuery string) (map[string]any, error) {
	params := url.Values{
		"sysparm_query":                  {sysparmQuery},
		"sysparm_display_value":          {"true"},
		"sysparm_exclude_reference_link": {"true"},
	}
	return snowDoRequest(snowExtHTTPClient, http.MethodGet,
		os.Getenv("SNOW_HOST")+"/api/now/table/change_request", nil, params)
}

func snowDoRequest(client *http.Client, method, endpoint string, body map[string]any, params url.Values) (map[string]any, error) {
	token, err := getSnowToken()
	if err != nil {
		return nil, err
	}
	statusCode, respBody, err := snowExecHTTP(client, method, endpoint, token, body, params)
	if err != nil {
		return nil, err
	}
	if statusCode == http.StatusUnauthorized {
		// Token expired — clear and refresh once, matching Python's SNow._validate().
		snowAuth.mu.Lock()
		snowAuth.token = ""
		token, err = refreshSnowTokenLocked()
		snowAuth.mu.Unlock()
		if err != nil {
			return nil, fmt.Errorf("snowDoRequest: token refresh: %w", err)
		}
		statusCode, respBody, err = snowExecHTTP(client, method, endpoint, token, body, params)
		if err != nil {
			return nil, err
		}
	}
	if statusCode < 200 || statusCode >= 300 {
		return nil, fmt.Errorf("snowDoRequest %s %s: status %d: %s", method, endpoint, statusCode, respBody)
	}
	var result map[string]any
	if err := json.Unmarshal(respBody, &result); err != nil {
		return nil, fmt.Errorf("snowDoRequest parse: %w", err)
	}
	return result, nil
}

func snowExecHTTP(client *http.Client, method, endpoint, token string, body map[string]any, params url.Values) (int, []byte, error) {
	var reqBody io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return 0, nil, fmt.Errorf("snowExecHTTP marshal: %w", err)
		}
		reqBody = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, endpoint, reqBody)
	if err != nil {
		return 0, nil, fmt.Errorf("snowExecHTTP build: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	if len(params) > 0 {
		req.URL.RawQuery = params.Encode()
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("snowExecHTTP: %w", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, respBody, nil
}

// snowUpdateCR posts an update_change_request body to SNOW_VIP_HOST.
// closeCode is optional; pass "" to omit it.
func snowUpdateCR(transactionID, status, closeCode string) error {
	payload := map[string]any{
		"status":        status,
		"transactionid": transactionID,
	}
	if closeCode != "" {
		payload["close_code"] = closeCode
	}
	_, err := snowPost(map[string]any{
		"source":  "lighthouse",
		"table":   "x_ebay_change_mgmt_import_change_api_data",
		"payload": payload,
	})
	return err
}

// ── Synthetic task_id encoding ────────────────────────────────────────────────
//
// In Python, SNow/MMI TRIGGER actions fire Celery tasks and return the Celery task_id.
// COLLECT actions (collect_result_by_task_id, check_if_task_done_with_succeed) poll
// the Celery result store for that task_id.
//
// In Go we have no Celery. Instead:
//   - TRIGGER actions do the HTTP call synchronously and encode the result as a
//     synthetic task_id: "snr:<base64url(json bytes)>".
//   - COLLECT actions decode the synthetic task_id and return the embedded result
//     immediately (no polling needed — the result is already there).
//
// Special sentinel: "done" — produced by suspend_for_minutes__start so that the
// start_to_wait_10_minutes / move_on_after_10_minutes loop works correctly.

const snowResultPrefix = "snr:"

func encodeSnowResult(result map[string]any) (string, error) {
	data, err := json.Marshal(result)
	if err != nil {
		return "", fmt.Errorf("encodeSnowResult: %w", err)
	}
	return snowResultPrefix + base64.URLEncoding.EncodeToString(data), nil
}

func decodeSnowResult(taskID string) (map[string]any, bool) {
	if !strings.HasPrefix(taskID, snowResultPrefix) {
		return nil, false
	}
	data, err := base64.URLEncoding.DecodeString(taskID[len(snowResultPrefix):])
	if err != nil {
		return nil, false
	}
	var result map[string]any
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, false
	}
	return result, true
}

// ── Registration ──────────────────────────────────────────────────────────────

// RegisterSnowActions registers all ServiceNow + MMI + Slack + generic COLLECT actions.
// Call from main.go at startup — no DB dependency; reads credentials from env at call time.
func RegisterSnowActions() {
	// SNow TRIGGER actions: each performs an HTTP call and encodes the result in task_id.
	actions.RegisterAction("create_cr_ticket_in_snow_for_activation_cert", actions.ActionTypeTrigger, createCrForActivationCert)
	actions.RegisterAction("get_cr_number_in_snow", actions.ActionTypeTrigger, getCrNumberInSnow)
	actions.RegisterAction("change_cr_ticket_to_implementation_in_snow", actions.ActionTypeTrigger, changeCrToImplementation)
	actions.RegisterAction("close_cr_ticket_in_snow", actions.ActionTypeTrigger, closeCrSuccess)
	actions.RegisterAction("close_cr_ticket_in_snow_failed", actions.ActionTypeTrigger, closeCrFailed)

	// MMI TRIGGER
	actions.RegisterAction("check_if_MMI_allowed", actions.ActionTypeTrigger, checkMMIAllowed)

	// Slack TRIGGER (cert-renew specific: uses Bearer token, not a webhook URL)
	actions.RegisterAction("send_slack_notify", actions.ActionTypeTrigger, sendCertRenewSlack)

	// Generic COLLECT actions: decode synthetic task_id produced by the TRIGGERs above.
	// Also handles "done" from suspend_for_minutes__start.
	actions.RegisterAction("collect_result_by_task_id", actions.ActionTypeCollect, collectResultByTaskID)
	actions.RegisterAction("check_if_task_done_with_succeed", actions.ActionTypeCollect, checkTaskDoneWithSucceed)
}

// ── SNow TRIGGER actions ──────────────────────────────────────────────────────

// create_cr_ticket_in_snow_for_activation_cert opens a ServiceNow CR for F5 cert activation.
// Matches Python: tasks.create_cr_ticket_in_snow_for_activation_cert
//
// Input:  hostname, retrieve_info_list (list of {ssl_profile, cert_key_chain, new_cert_name, new_key_name})
// Output: {task_id: "snr:<encoded {transaction_id}>"}
func createCrForActivationCert(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	hostname, _ := inputs["hostname"].(string)
	rawList, _ := inputs["retrieve_info_list"].([]any)

	cmds := make([]string, 0, len(rawList))
	for _, raw := range rawList {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		cmds = append(cmds, fmt.Sprintf(
			"tmsh modify ltm profile client-ssl %v cert-key-chain modify { %v { cert %v key %v } }",
			item["ssl_profile"], item["cert_key_chain"], item["new_cert_name"], item["new_key_name"],
		))
	}
	allCmds := strings.Join(cmds, ";")

	resp, err := snowPost(map[string]any{
		"source": "lighthouse",
		"table":  "x_ebay_change_mgmt_import_change_api_data",
		"payload": map[string]any{
			"short_description":       "Lighthouse to activate cert on F5 Load Balancer",
			"category":                "CNS F5",
			"type":                    "Configuration",
			"subtype":                 "VIP Cert Renewal",
			"cis":                     []string{hostname + ".ilo.corp.ebay.com"},
			"implementation_plan":     "Activate new cert/key via CLI: " + allCmds,
			"verification_plan":       "No output from '" + allCmds + "' command means activation is successful. Otherwise activation is unsuccessful and requires admin intervention",
			"rollback_plan":           "Failure will cause no impact so no need to rollback",
			"business_justification":  "Renew expiring SSL cert",
			"environment":             "Production",
			"assigned_group":          "CNS F5",
			"human_trigger":           "false",
			"status":                  "Scheduled",
		},
	})
	if err != nil {
		return nil, fmt.Errorf("create_cr_ticket_in_snow_for_activation_cert: %w", err)
	}

	transactionID, _ := resp["transactionid"].(string)
	taskID, err := encodeSnowResult(map[string]any{"transaction_id": transactionID})
	if err != nil {
		return nil, fmt.Errorf("create_cr_ticket_in_snow_for_activation_cert: encode: %w", err)
	}
	return map[string]any{"task_id": taskID}, nil
}

// get_cr_number_in_snow queries the SNow change_request table for the CR number.
// Matches Python: tasks.get_cr_number_in_snow
//
// Input:  transaction_id (from collect_result_by_task_id output)
// Output: {task_id: "snr:<encoded {cr_number, transaction_id}>"}
func getCrNumberInSnow(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	transactionID, _ := inputs["transaction_id"].(string)

	data, err := snowGetCR("x_ebay_message_bus_msb_transaction_id=" + transactionID)
	if err != nil {
		return nil, fmt.Errorf("get_cr_number_in_snow: %w", err)
	}

	results, ok := data["result"].([]any)
	if !ok || len(results) == 0 {
		return nil, fmt.Errorf("get_cr_number_in_snow: no result for transaction_id=%q", transactionID)
	}
	first, ok := results[0].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("get_cr_number_in_snow: unexpected result format")
	}
	crNumber, _ := first["number"].(string)

	taskID, err := encodeSnowResult(map[string]any{
		"cr_number":      crNumber,
		"transaction_id": transactionID,
	})
	if err != nil {
		return nil, fmt.Errorf("get_cr_number_in_snow: encode: %w", err)
	}
	return map[string]any{"task_id": taskID}, nil
}

// change_cr_ticket_to_implementation_in_snow sets the CR status to "Implement".
// Matches Python: tasks.change_cr_ticket_to_implementation_in_snow
//
// Input:  transaction_id
// Output: {task_id: "snr:<encoded {is_success: true}>"}
func changeCrToImplementation(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	transactionID, _ := inputs["transaction_id"].(string)
	if err := snowUpdateCR(transactionID, "Implement", ""); err != nil {
		return nil, fmt.Errorf("change_cr_ticket_to_implementation_in_snow: %w", err)
	}
	taskID, err := encodeSnowResult(map[string]any{"is_success": true})
	if err != nil {
		return nil, fmt.Errorf("change_cr_ticket_to_implementation_in_snow: encode: %w", err)
	}
	return map[string]any{"task_id": taskID}, nil
}

// close_cr_ticket_in_snow closes the CR as "successful".
// Matches Python: tasks.close_cr_ticket_in_snow
//
// Input:  transaction_id
// Output: {task_id: "snr:<encoded {is_success: true}>"}
func closeCrSuccess(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	transactionID, _ := inputs["transaction_id"].(string)
	if err := snowUpdateCR(transactionID, "Closed", "successful"); err != nil {
		return nil, fmt.Errorf("close_cr_ticket_in_snow: %w", err)
	}
	taskID, err := encodeSnowResult(map[string]any{"is_success": true})
	if err != nil {
		return nil, fmt.Errorf("close_cr_ticket_in_snow: encode: %w", err)
	}
	return map[string]any{"task_id": taskID}, nil
}

// close_cr_ticket_in_snow_failed closes the CR as "rolled back/incomplete".
// Matches Python: tasks.close_cr_ticket_in_snow_failed
//
// Input:  transaction_id
// Output: {task_id: "snr:<encoded {is_success: true}>"}
func closeCrFailed(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	transactionID, _ := inputs["transaction_id"].(string)
	if err := snowUpdateCR(transactionID, "Closed", "rolled back/incomplete"); err != nil {
		return nil, fmt.Errorf("close_cr_ticket_in_snow_failed: %w", err)
	}
	taskID, err := encodeSnowResult(map[string]any{"is_success": true})
	if err != nil {
		return nil, fmt.Errorf("close_cr_ticket_in_snow_failed: encode: %w", err)
	}
	return map[string]any{"task_id": taskID}, nil
}

// check_if_MMI_allowed checks the Meraki Maintenance Inhibit status for a CR number.
// Matches Python: tasks.check_if_MMI_allowed → gns_api/mmi.py: is_allowed()
//
// GET {MMI_HOST}/api/change/check/{cr_number}
// Response {"currentStatus": "CHANGE ALLOWED"} → true; 404 → nil; other → false
//
// Input:  cr_number
// Output: {task_id: "snr:<encoded {if_MMI_allowed: true|false|null}>"}
func checkMMIAllowed(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	crNumber, _ := inputs["cr_number"].(string)

	req, err := http.NewRequest(http.MethodGet,
		os.Getenv("MMI_HOST")+"/api/change/check/"+crNumber, nil)
	if err != nil {
		return nil, fmt.Errorf("check_if_MMI_allowed: build request: %w", err)
	}

	resp, err := mmiHTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("check_if_MMI_allowed: request: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	var ifAllowed any
	switch resp.StatusCode {
	case http.StatusNotFound:
		ifAllowed = nil // matches Python: return None on 404
	default:
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("check_if_MMI_allowed: status %d: %s", resp.StatusCode, body)
		}
		var result struct {
			CurrentStatus string `json:"currentStatus"`
		}
		if err := json.Unmarshal(body, &result); err != nil {
			return nil, fmt.Errorf("check_if_MMI_allowed: parse: %w", err)
		}
		ifAllowed = result.CurrentStatus == "CHANGE ALLOWED"
	}

	taskID, err := encodeSnowResult(map[string]any{"if_MMI_allowed": ifAllowed})
	if err != nil {
		return nil, fmt.Errorf("check_if_MMI_allowed: encode: %w", err)
	}
	return map[string]any{"task_id": taskID}, nil
}

// sendCertRenewSlack sends an urgent cert-activation-failure alert to Slack.
// Matches Python: local_task_driver.send_slack_notify + tasks.send_slack_notify
//
// Uses chat.postMessage with a Bearer API token — different from send_slack_notify_for_general
// which uses an incoming webhook URL.
//
// Input:  hostname, channel_id, new_cert_name, message (optional — default built from hostname+new_cert_name)
// Output: {task_id: "done"}
func sendCertRenewSlack(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	hostname, _ := inputs["hostname"].(string)
	channelID, _ := inputs["channel_id"].(string)
	newCertName, _ := inputs["new_cert_name"].(string)

	message, _ := inputs["message"].(string)
	if message == "" {
		message = fmt.Sprintf(
			"<!here> some error happened during activation cert.\nhostname: %s, has an unexpected error occurred while activating the certificate named: %s, please have a check.",
			hostname, newCertName,
		)
	}

	payload, _ := json.Marshal(map[string]any{
		"channel": channelID,
		"text":    message,
	})

	slackURL := os.Getenv("SLACK_API_HOST") + "/api/chat.postMessage"
	req, err := http.NewRequest(http.MethodPost, slackURL, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("send_slack_notify: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+os.Getenv("SLACK_API_TOKEN"))

	resp, err := slackBotHTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("send_slack_notify: request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("send_slack_notify: status %d: %s", resp.StatusCode, body)
	}

	return map[string]any{"task_id": "done"}, nil
}

// ── Generic COLLECT actions ───────────────────────────────────────────────────

// collectResultByTaskID decodes the synthetic task_id produced by SNow/MMI TRIGGERs
// and returns the embedded result map.
//
// Special value "done" (from suspend_for_minutes__start) returns an empty map so
// the engine advances; the move_on_after_10_minutes node has an always-true condition.
//
// Matches Python: local_task_driver.collect_result_by_task_id (Celery result poll).
func collectResultByTaskID(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	taskID, _ := inputs["task_id"].(string)
	if taskID == "done" {
		return map[string]any{}, nil
	}
	result, ok := decodeSnowResult(taskID)
	if !ok {
		return nil, fmt.Errorf("collect_result_by_task_id: unrecognised task_id %q", taskID)
	}
	return result, nil
}

// checkTaskDoneWithSucceed returns {"is_success": true} for any valid synthetic task_id
// or the "done" sentinel. Mirrors the success-only case of Celery result polling.
//
// Matches Python: local_task_driver.check_if_task_done_with_succeed
func checkTaskDoneWithSucceed(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	taskID, _ := inputs["task_id"].(string)
	if taskID == "done" {
		return map[string]any{"is_success": true}, nil
	}
	_, ok := decodeSnowResult(taskID)
	if !ok {
		return nil, fmt.Errorf("check_if_task_done_with_succeed: unrecognised task_id %q", taskID)
	}
	return map[string]any{"is_success": true}, nil
}
