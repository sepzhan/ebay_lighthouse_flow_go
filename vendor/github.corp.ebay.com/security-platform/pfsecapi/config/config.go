package config

import (
	"bytes"
	"flag"
	"fmt"
	"github.corp.ebay.com/security-platform/pfsecapi/util"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

const (
	PodIP                     = "POD_IP"
	PodName                   = "POD_NAME"
	AppName                   = "APP_NAME"
	PodEnv                    = "POD_ENV"
	PodAppInst                = "POD_APP_INST"
	AppInstanceName           = "APP_INSTANCE_NAME"
	TrustFabricHost           = "TRUSTFABRIC_HOST"
	TrfGrantFile              = "TRF_GRANT_FILE"
	TrfClientId               = "TRF_CLIENT_ID"
	TrfBgRefreshEnabled       = "TRF_BG_REFRESH_ENABLED"
	FideliusHost              = "FIDELIUS_HOST"
	PatronusHost              = "PATRONUS_HOST"
	ProtegoPubHost            = "PROTEGOPUB_HOST"
	ProtegoSkipCertValidation = "PROTEGO_SKIP_CERT_VALIDATION"
	HttpMaxIdleConnections    = "HTTP_MAX_IDLE_CONNECTIONS"
	HttpRequestTimeout        = "HTTP_REQUEST_TIMEOUT"
	TlsInsecure               = "TLS_INSECURE"
	DebugEnabled              = "DEBUG_ENABLED"

	SessionTokenIssuer  = "SESSION_TOKEN_ISSUER"
	SessionTokenJwksUrl = "SESSION_TOKEN_JWKS_URL"

	ServiceTokenIssuer               = "SERVICE_TOKEN_ISSUER"
	ServiceTokenJwksUrl              = "SERVICE_TOKEN_JWKS_URL"
	ServiceTokenCacheSize            = "SERVICE_TOKEN_CACHE_SIZE"
	defaultTrfHost                   = "trustfabric.vip.ebay.com"
	defaultFideliusTcpHost           = "fidelius-tcp.vip.ebay.com"
	defaultPatronusTcpHost           = "patronus-tcp.vip.ebay.com"
	defaultFideliusProdHost          = "fidelius.vip.ebay.com"
	defaultPatronusProdHost          = "patronus.vip.ebay.com"
	defaultProtegoPubProdHost        = "protegopub.vip.ebay.com"
	defaultMaxIdleConnections        = 5
	defaultRequestTimeout            = 10
	defaultTlsInsecure               = false
	defaultDebugEnabled              = false
	defaultTrfBgRefreshEnabled       = false
	defaultProtegoSkipCertValidation = false

	defaultServiceTokenIssuer    = "trustfabric"
	defaultServiceTokenJwksUrl   = "https://trustfabric.vip.ebay.com/k/jwks.json"
	defaultSessionTokenIssuer    = "https://siteiam.vip.ebay.com"
	defaultServiceTokenCacheSize = 0
)

// configImpl is an implementation of the type Config. By default the value for the configuration is queried from
// the system environment variables. Optionally the values for the configuration can also be passed in as a map
// argument during the initialization or flag.FlagSet values. The argument values takes precedence over the
// environment variables.

type configImpl struct {
	values map[string]string
}

// NewConfig creates a new Config instance. It uses system environment variables to provide configuration values.
func NewConfig() Config {
	return &configImpl{make(map[string]string)}
}

// NewConfigFromFlagSet creates new Config using the values provided via flag set.
func NewConfigFromFlagSet(flagSet *flag.FlagSet) Config {
	return NewConfigFromValues(util.FlagSetToEnvMap(flagSet))
}

// NewConfigFromValues creates new Config using the provided values. If the required configuration is not available
// in the values, system environment value is used.
func NewConfigFromValues(values map[string]string) Config {
	return &configImpl{values}
}

// PodIP returns the IP address of the current Pod
func (e *configImpl) PodIP() (string, error) {
	podIP, err := e.getValue(PodIP)
	if err != nil {
		return executeCmd("hostname", "-i")
	}
	return podIP, err
}

// executeCmd executes the provided command and return the output
func executeCmd(name string, arg ...string) (string, error) {
	cmd := exec.Command(name, arg...)
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out.String()), nil
}

// PodName returns the current pod name
func (e *configImpl) PodName() (string, error) {
	return e.getValue(PodName)
}

func (e *configImpl) HostName() (string, error) {
	return executeCmd("hostname")
}

// AppName returns the current app name
func (e *configImpl) AppName() (string, error) {
	return e.getValue(AppName)
}

// PodEnv returns the current pod environment (prod, dev, staging etc)
func (e *configImpl) PodEnv() (string, error) {
	return e.getValue(PodEnv)
}

// PodAppInst returns the current pod application instance name
func (e *configImpl) PodAppInst() (string, error) {
	//we can use either one of POD_APP_INST or APP_INSTANCE_NAME
	if inst, err := e.getValue(AppInstanceName); err == nil {
		return inst, nil
	}
	return e.getValue(PodAppInst)
}

// TrfGrantFile returns the file path of the TrustFabric code grant
func (e *configImpl) TrfGrantFile() (string, error) {
	return e.getValue(TrfGrantFile)
}

// TrfClientId returns the trustfabric client id
func (e *configImpl) TrfClientId() (string, error) {
	return e.getValue(TrfClientId)
}

func (e *configImpl) FideliusHost() string {
	fideliusHost, err := e.getValue(FideliusHost)
	if err == nil {
		return fideliusHost
	}
	env, _ := e.PodEnv()
	if util.IsProduction(env) {
		return defaultFideliusProdHost
	}
	return defaultFideliusTcpHost
}

// HttpMaxIdleConnections returns the maximum idle connections allowed for http requests
func (e *configImpl) HttpMaxIdleConnections() int {
	val, err := e.getIntValue(HttpMaxIdleConnections)
	if err != nil || val < 0 {
		return defaultMaxIdleConnections
	}
	return val
}

// HttpRequestTimeout returns the http request timeout in seconds
func (e *configImpl) HttpRequestTimeout() int {
	val, err := e.getIntValue(HttpRequestTimeout)
	if err != nil || val < 0 {
		return defaultRequestTimeout
	}
	return val
}

// TlsInsecure returns whether Tls verfication is enabled or not enabled
func (e *configImpl) TlsInsecure() bool {
	val, err := e.getBoolValue(TlsInsecure)
	if err != nil {
		return defaultTlsInsecure
	}
	return val
}

// DebugEnabled returns whether Debug feature is enabled or not enabled
func (e *configImpl) DebugEnabled() bool {
	val, err := e.getBoolValue(DebugEnabled)
	if err != nil {
		return defaultDebugEnabled
	}
	return val
}

func (e *configImpl) ProtegoSkipCertValidation() bool {
	val, err := e.getBoolValue(ProtegoSkipCertValidation)
	if err != nil {
		return defaultProtegoSkipCertValidation
	}
	return val
}

func (e *configImpl) PatronusHost() string {
	patronusHost, err := e.getValue(PatronusHost)
	if err == nil {
		return patronusHost
	}
	env, _ := e.PodEnv()
	if util.IsProduction(env) {
		return defaultPatronusProdHost
	}
	return defaultPatronusTcpHost
}

func (e *configImpl) ProtegoPubHost() string {
	protegoPubHost, err := e.getValue(ProtegoPubHost)
	if err == nil {
		return protegoPubHost
	}
	//for Protego Publisher is in TCoP and could be accessed by all envs
	return defaultProtegoPubProdHost
}

// TrustFabricHost returns the trustfabric server host name. If the hostname is not available in the environment
// variable a default value is returned
func (e *configImpl) TrustFabricHost() string {
	tfHost, err := e.getValue(TrustFabricHost)
	if err != nil {
		return defaultTrfHost
	}
	return tfHost
}

func (e *configImpl) ServiceTokenIssuer() string {
	issuer, err := e.getValue(ServiceTokenIssuer)
	if err == nil {
		return issuer
	}
	return defaultServiceTokenIssuer
}

func (e *configImpl) ServiceTokenJwksUrl() string {
	jwksUrl, err := e.getValue(ServiceTokenJwksUrl)
	if err == nil {
		return jwksUrl
	}
	return defaultServiceTokenJwksUrl
}

func (e *configImpl) SessionTokenIssuer() string {
	issuer, err := e.getValue(SessionTokenIssuer)
	if err == nil {
		return issuer
	}
	return defaultSessionTokenIssuer
}

func (e *configImpl) SessionTokenJwksUrl() string {
	jwksUrl, err := e.getValue(SessionTokenJwksUrl)
	if err == nil {
		return jwksUrl
	}
	return e.SessionTokenIssuer() + "/v1/api/jwks.json"
}

// TrfBgRefreshEnabled - enable trustfabric background refresh of access token
func (e *configImpl) TrfBgRefreshEnabled() bool {
	val, err := e.getBoolValue(TrfBgRefreshEnabled)
	if err != nil {
		return defaultTrfBgRefreshEnabled
	}
	return val
}

// ServiceTokenCacheSize - get the size of the service token validation cache
func (e *configImpl) ServiceTokenCacheSize() int {
	val, err := e.getIntValue(ServiceTokenCacheSize)
	if err != nil {
		return defaultServiceTokenCacheSize
	}
	return val
}

// getValue returns the value of the configuration requested
func (e *configImpl) getValue(envName string) (string, error) {
	// check if the value exists in the values
	if val, ok := e.values[envName]; ok {
		return val, nil
	}
	// get the value from the system environment
	envValue, envExist := os.LookupEnv(envName)
	if !envExist || len(envValue) == 0 {
		return "", fmt.Errorf("configuration or environment variable %s does not exist", envName)
	}
	return envValue, nil
}

// getIntValue returns the int value of the configuration requested
func (e *configImpl) getIntValue(envName string) (int, error) {
	val, err := e.getValue(envName)
	if err != nil {
		return -1, err
	}
	intVal, err := strconv.Atoi(val)
	if err != nil {
		return -1, err
	}
	return intVal, nil
}

// getBoolValue returns the bool value of the configuration requested
func (e *configImpl) getBoolValue(envName string) (bool, error) {
	val, err := e.getValue(envName)
	if err != nil {
		return false, err
	}
	boolVal, err := strconv.ParseBool(val)
	if err != nil {
		return false, err
	}
	return boolVal, nil
}

// DefineFlags defines the flags used by the config
func DefineFlags(flags *flag.FlagSet) {
	flags.String("pod-ip", "", "ip address of the pod")
	flags.String("pod-name", "", "name of the pod")
	flags.String("pod-env", "", "environment where the pod is running")
	flags.String("pod-app-inst", "", "application instance name of the pod")
	flags.String("app-name", "", "application name of the pod")
	flags.String("trf-grant-file", "", "file path of the trustfabric code grant")
	flags.String("trf-client-id", "", "trustfabric client id to use")
	flags.String("trustfabric-host", "", "ip address of the pod")
	flags.String("fidelius-host", "", "fidelius host to use")
	flags.String("patronus-host", "", "patronus host to use")
	flags.String("protegopub-host", "", "protegopub host to use")
	flags.String("protego-skip-cert-validation", "", "skip verification of certs downloaded from protego")
	flags.String("http-max-idle-connections", "", "maximum idle connections allowed")
	flags.String("http-request-timeout", "", "request timeout for http(s) connections")
	flags.String("tls-insecure", "", "enable or disable server certificate verification when using tls")
	flags.String("debug-enabled", "", "print out full url of each request for debugging purpose")
	flags.String("service-token-issuer", "", "trustfabric service token issuer name")
	flags.String("service-token-jwks-url", "", "trustfabric service token jwks endpoint url")
	flags.String("session-token-issuer", "", "trustfabric session token issuer name")
	flags.String("session-token-jwks-url", "", "trustfabric session token jwks endpoint url")
	flags.String("service-token-cache-size", "0", "service token validation result cache size. specify 0 to disable")
}
