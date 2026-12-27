package drivers

import (
	"bytes"
	"context"
	"crypto/tls"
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

// certPortalClient routes through tproxy — cert portal resolves to an Azure IP not reachable from Tess pods directly.
var certPortalClient = &http.Client{
	Timeout: 30 * time.Second,
	Transport: &http.Transport{
		Proxy:           corpproxy.TProxy(),
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec
	},
}

// tokenClient uses standard TLS with no proxy — SSO QA (ssoqa.corp.ebay.com)
// is an internal eBay host reachable directly from Tess pods.
var tokenClient = &http.Client{Timeout: 30 * time.Second}

// certPortalAuth is the in-process token cache (replaces Django's get_cache/set_cache).
var certPortalAuth = &struct {
	mu        sync.Mutex
	token     string
	expiresAt time.Time
}{}

// RegisterCertPortalActions registers apply_cert__trigger and apply_cert__collect.
// No dependencies beyond env vars — call from main.go at startup.
func RegisterCertPortalActions() {
	actions.RegisterAction("apply_cert__trigger", actions.ActionTypeTrigger, applyCertTrigger)
	actions.RegisterAction("apply_cert__collect", actions.ActionTypeCollect, applyCertCollect)
}

// getAuth returns a cached Bearer token for the cert portal, refreshing it when
// it has expired. Matches Python: "{token_type} {access_token}", cached for
// expires_in-10 seconds.
func getAuth() (string, error) {
	certPortalAuth.mu.Lock()
	defer certPortalAuth.mu.Unlock()

	if certPortalAuth.token != "" && time.Now().Before(certPortalAuth.expiresAt) {
		return certPortalAuth.token, nil
	}

	oauthURL := os.Getenv("CERT_PORTAL_OAUTH_URL")
	clientID := os.Getenv("CERT_PORTAL_CLIENT_ID")
	clientSecret := os.Getenv("CERT_PORTAL_CLIENT_SECRET")

	form := url.Values{}
	form.Set("client_secret", clientSecret)
	form.Set("grant_type", "client_credentials")
	form.Set("client_id", clientID)

	req, err := http.NewRequest(http.MethodPost, oauthURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("getAuth: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := tokenClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("getAuth: request: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("getAuth: status %d: %s", resp.StatusCode, body)
	}

	var tokenResp struct {
		TokenType   string `json:"token_type"`
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &tokenResp); err != nil {
		return "", fmt.Errorf("getAuth: parse response: %w", err)
	}

	certPortalAuth.token = tokenResp.TokenType + " " + tokenResp.AccessToken
	certPortalAuth.expiresAt = time.Now().Add(time.Duration(tokenResp.ExpiresIn-10) * time.Second)
	return certPortalAuth.token, nil
}

// apply_cert__trigger POSTs the CSR to the cert portal and returns the request_id.
// Matches Python: POST /certportalambient/api/csr/autosubmit with groupEmail,
// csrPem, webServerType. Checks resp.status == "OK".
func applyCertTrigger(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	csrContent, _ := inputs["csr_content"].(string)

	auth, err := getAuth()
	if err != nil {
		return nil, fmt.Errorf("apply_cert__trigger: %w", err)
	}

	portalURL := os.Getenv("CERT_PORTAL_URL")
	endpoint := portalURL + "/certportalambient/api/csr/autosubmit"

	payload, _ := json.Marshal(map[string]string{
		"groupEmail":    "DL-eBay-gns-appdelivery@ebay.com",
		"csrPem":        csrContent,
		"webServerType": "ReverseProxy",
	})

	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("apply_cert__trigger: build request: %w", err)
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Content-Type", "application/json")

	resp, err := certPortalClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("apply_cert__trigger: request: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("apply_cert__trigger: status %d: %s", resp.StatusCode, body)
	}

	var result struct {
		Status string `json:"status"`
		Data   struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("apply_cert__trigger: parse response: %w", err)
	}
	if result.Status != "OK" {
		return nil, fmt.Errorf("apply_cert__trigger: portal status=%q body=%s", result.Status, body)
	}

	return map[string]any{"request_id": result.Data.ID}, nil
}

// apply_cert__collect polls the cert portal for the issued certificate.
// Returns nil,nil when the cert is not ready yet (COLLECT retry).
// Returns cert_content + success=true when pemBytes is present.
// Matches Python: strips \r\n from pemBytes, wraps with PEM headers.
func applyCertCollect(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	requestID, _ := inputs["request_id"].(string)

	auth, err := getAuth()
	if err != nil {
		return nil, fmt.Errorf("apply_cert__collect: %w", err)
	}

	portalURL := os.Getenv("CERT_PORTAL_URL")
	endpoint := fmt.Sprintf("%s/certportalambient/api/cert/autorenewal/%s", portalURL, requestID)

	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("apply_cert__collect: build request: %w", err)
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Content-Type", "application/json")

	resp, err := certPortalClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("apply_cert__collect: request: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("apply_cert__collect: status %d: %s", resp.StatusCode, body)
	}

	var result struct {
		Data struct {
			PemBytes *string `json:"pemBytes"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("apply_cert__collect: parse response: %w", err)
	}

	if result.Data.PemBytes == nil || *result.Data.PemBytes == "" {
		return nil, nil // cert not ready yet — engine will retry next tick
	}

	// Strip \r\n and wrap with PEM headers, matching Python exactly.
	certContent := strings.ReplaceAll(*result.Data.PemBytes, "\r\n", "")
	certContent = "-----BEGIN CERTIFICATE-----\n" + certContent + "\n-----END CERTIFICATE-----"

	return map[string]any{"cert_content": certContent, "success": true}, nil
}
