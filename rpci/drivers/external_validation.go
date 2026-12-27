package drivers

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	corpproxy "lighthouse-flow-go/rpci/proxy"
)

// ErrAPIUnavailable is returned when a Meraki or Mist API call fails due to
// connectivity issues, unexpected status codes, or missing credentials.
// Callers should map this to HTTP 500. Plain errors from these functions
// mean the network/site was not found and should map to HTTP 400.
type ErrAPIUnavailable struct{ msg string }

func (e *ErrAPIUnavailable) Error() string { return e.msg }

func apiUnavailable(format string, args ...any) *ErrAPIUnavailable {
	return &ErrAPIUnavailable{msg: fmt.Sprintf(format, args...)}
}

func newValidationClient() *http.Client {
	return &http.Client{
		Timeout: 15 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec
			Proxy:           corpproxy.TProxy(),
		},
	}
}

var (
	merakiValidationClient = newValidationClient()
	mistValidationClient   = newValidationClient()
)

// ValidateMerakiNetworks checks that every name in networkNames exists as a
// network in the Meraki org. Fetches all networks with cursor pagination and
// performs client-side exact name matching (the Meraki ?name= filter is a
// substring hint that is not reliable for exact lookups).
//
// Required env vars:
//   - MERAKI_API_KEY  — sent as X-Cisco-Meraki-API-Key header
//   - MERAKI_ORG_ID   — single org ID (e.g. "1041745" for eBay prod, "1562452" for eBayLab)
//
// Optional:
//   - MERAKI_API_URL  — override base URL (default: https://api.meraki.com)
//
// Returns a plain error when a network is not found (caller → HTTP 400).
// Returns *ErrAPIUnavailable for credential or connectivity failures (caller → HTTP 500).
func ValidateMerakiNetworks(ctx context.Context, networkNames []string, region string) error {
	apiKey, orgID, baseURL, err := merakiEnvVars()
	if err != nil {
		return err
	}
	found, err := fetchMerakiNetworkSet(ctx, apiKey, orgID, baseURL)
	if err != nil {
		return err
	}
	for _, name := range networkNames {
		if !found[name] {
			return fmt.Errorf("network %q not found in Meraki (region %q)", name, region)
		}
	}
	return nil
}

// ValidateMistSites checks that every site name exists in the Mist org.
// Applies the same SLC01-DC-Office1/2 → SLC01-DC-Office normalization that
// the engine cron uses before firing Mist events. Fetches all sites with
// page-based pagination and performs client-side exact name matching.
//
// Required env vars:
//   - MIST_API_TOKEN  — sent as "Authorization: Token <token>"
//   - MIST_ORG_ID     — org UUID to search sites in
//
// Optional:
//   - MIST_API_URL    — override base URL (default: https://api.ac2.mist.com)
//
// Returns a plain error when a site is not found (caller → HTTP 400).
// Returns *ErrAPIUnavailable for credential or connectivity failures (caller → HTTP 500).
func ValidateMistSites(ctx context.Context, siteNames []string) error {
	apiToken, orgID, baseURL, err := mistEnvVars()
	if err != nil {
		return err
	}
	found, err := fetchMistSiteSet(ctx, apiToken, orgID, baseURL)
	if err != nil {
		return err
	}
	for _, name := range normalizeMistValidationNames(siteNames) {
		if !found[name] {
			return fmt.Errorf("site %q not found in Mist", name)
		}
	}
	return nil
}

// ValidateMixedNetworks validates network names for device types that use both
// Meraki and Mist (Switch (with AP), Whole Network). Each name must exist in at
// least one of the two systems — names do not need to be present in both.
//
// This allows passing a mixed list like ["lab1-gold-do-not-delete", "LAB-SJC"]
// where the first name is a Meraki network and the second is a Mist site.
//
// Returns a plain error when a name is found in neither system (caller → HTTP 400).
// Returns *ErrAPIUnavailable for credential or connectivity failures (caller → HTTP 500).
func ValidateMixedNetworks(ctx context.Context, networkNames []string, region string) error {
	merakiKey, merakiOrg, merakiBase, err := merakiEnvVars()
	if err != nil {
		return err
	}
	mistToken, mistOrg, mistBase, err := mistEnvVars()
	if err != nil {
		return err
	}

	merakiFound, err := fetchMerakiNetworkSet(ctx, merakiKey, merakiOrg, merakiBase)
	if err != nil {
		return err
	}
	mistFound, err := fetchMistSiteSet(ctx, mistToken, mistOrg, mistBase)
	if err != nil {
		return err
	}

	for _, name := range networkNames {
		mistName := mistNormalize(name)
		if !merakiFound[name] && !mistFound[mistName] {
			return fmt.Errorf("network/site %q not found in Meraki or Mist (region %q)", name, region)
		}
	}
	return nil
}

// ── private fetch helpers ─────────────────────────────────────────────────────

func fetchMerakiNetworkSet(ctx context.Context, apiKey, orgID, baseURL string) (map[string]bool, error) {
	found := make(map[string]bool)
	nextURL := fmt.Sprintf("%s/api/v1/organizations/%s/networks?perPage=1000", baseURL, orgID)

	for nextURL != "" {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, nextURL, nil)
		if err != nil {
			return nil, apiUnavailable("meraki: build request: %v", err)
		}
		req.Header.Set("X-Cisco-Meraki-API-Key", apiKey)

		resp, err := merakiValidationClient.Do(req)
		if err != nil {
			return nil, apiUnavailable("meraki API unreachable: %v", err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			return nil, apiUnavailable("meraki API returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
		}

		var networks []map[string]any
		if err := json.Unmarshal(body, &networks); err != nil {
			return nil, apiUnavailable("meraki: parse response: %v", err)
		}
		for _, n := range networks {
			if name, ok := n["name"].(string); ok {
				found[name] = true
			}
		}
		nextURL = parseLinkNext(resp.Header.Get("Link"))
	}
	return found, nil
}

func fetchMistSiteSet(ctx context.Context, apiToken, orgID, baseURL string) (map[string]bool, error) {
	found := make(map[string]bool)
	const pageLimit = 1000
	page := 1

	for {
		endpoint := fmt.Sprintf("%s/api/v1/orgs/%s/sites?limit=%d&page=%d", baseURL, orgID, pageLimit, page)

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, apiUnavailable("mist: build request: %v", err)
		}
		req.Header.Set("Authorization", "Token "+apiToken)

		resp, err := mistValidationClient.Do(req)
		if err != nil {
			return nil, apiUnavailable("mist API unreachable: %v", err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			return nil, apiUnavailable("mist API returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
		}

		var sites []map[string]any
		if err := json.Unmarshal(body, &sites); err != nil {
			return nil, apiUnavailable("mist: parse response: %v", err)
		}
		for _, s := range sites {
			if name, ok := s["name"].(string); ok {
				found[name] = true
			}
		}

		total, _ := strconv.Atoi(resp.Header.Get("X-Page-Total"))
		if total == 0 || page*pageLimit >= total {
			break
		}
		page++
	}
	return found, nil
}

// ── env var helpers ───────────────────────────────────────────────────────────

func merakiEnvVars() (apiKey, orgID, baseURL string, err error) {
	apiKey = os.Getenv("MERAKI_API_KEY")
	if apiKey == "" {
		return "", "", "", apiUnavailable("MERAKI_API_KEY not configured")
	}
	orgID = os.Getenv("MERAKI_ORG_ID")
	if orgID == "" {
		return "", "", "", apiUnavailable("MERAKI_ORG_ID not configured")
	}
	baseURL = os.Getenv("MERAKI_API_URL")
	if baseURL == "" {
		baseURL = "https://api.meraki.com"
	}
	return apiKey, orgID, baseURL, nil
}

func mistEnvVars() (apiToken, orgID, baseURL string, err error) {
	apiToken = os.Getenv("MIST_API_TOKEN")
	if apiToken == "" {
		return "", "", "", apiUnavailable("MIST_API_TOKEN not configured")
	}
	orgID = os.Getenv("MIST_ORG_ID")
	if orgID == "" {
		return "", "", "", apiUnavailable("MIST_ORG_ID not configured")
	}
	baseURL = os.Getenv("MIST_API_URL")
	if baseURL == "" {
		baseURL = "https://api.ac2.mist.com"
	}
	return apiToken, orgID, baseURL, nil
}

// ── name normalization ────────────────────────────────────────────────────────

// parseLinkNext extracts the URL with rel=next from a Link header.
// Returns empty string if no next page exists.
// Example header: `<https://...?startingAfter=X>; rel=next, <...>; rel=last`
func parseLinkNext(header string) string {
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		urlPart, relPart, ok := strings.Cut(part, ";")
		if !ok {
			continue
		}
		if strings.TrimSpace(relPart) == `rel=next` {
			url := strings.Trim(strings.TrimSpace(urlPart), "<>")
			return url
		}
	}
	return ""
}

// normalizeMistValidationNames mirrors the engine cron normalization:
// SLC01-DC-Office1 and SLC01-DC-Office2 are both represented as SLC01-DC-Office in Mist.
func normalizeMistValidationNames(names []string) []string {
	seen := make(map[string]bool)
	out := make([]string, 0, len(names))
	for _, name := range names {
		name = mistNormalize(name)
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

// mistNormalize applies the single-name normalization rule.
func mistNormalize(name string) string {
	if name == "SLC01-DC-Office1" || name == "SLC01-DC-Office2" {
		return "SLC01-DC-Office"
	}
	return name
}
