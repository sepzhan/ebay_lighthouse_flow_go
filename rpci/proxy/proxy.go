package proxy

import (
	"net/http"
	"net/url"
	"os"
)

// TProxy returns the proxy function for external/internet vendors (e.g. Meraki, Mist, Slack, ServiceNow).
// Uses TPROXY_URL if set; otherwise falls back to standard http_proxy/https_proxy env vars.
// Leave all proxy vars unset for local dev to force a direct connection.
func TProxy() func(*http.Request) (*url.URL, error) {
	if u := os.Getenv("TPROXY_URL"); u != "" {
		parsed, _ := url.Parse(u)
		return http.ProxyURL(parsed)
	}
	return http.ProxyFromEnvironment
}
