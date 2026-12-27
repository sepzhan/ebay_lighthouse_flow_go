package config

// Config provides the configuration required for the platform security api clients
type Config interface {
	PodIP() (string, error)
	PodName() (string, error)
	AppName() (string, error)
	PodEnv() (string, error)
	PodAppInst() (string, error)
	TrustFabricHost() string
	FideliusHost() string
	PatronusHost() string
	ProtegoPubHost() string
	ProtegoSkipCertValidation() bool
	TrfGrantFile() (string, error)
	TrfClientId() (string, error)
	HttpMaxIdleConnections() int
	HttpRequestTimeout() int
	TlsInsecure() bool
	DebugEnabled() bool
	ServiceTokenIssuer() string
	ServiceTokenJwksUrl() string
	SessionTokenIssuer() string
	SessionTokenJwksUrl() string
	TrfBgRefreshEnabled() bool
	HostName() (string, error)
	ServiceTokenCacheSize() int
}
