package trustfabric

import (
	"github.com/go-jose/go-jose/v4"
)

// TrustFabricClient is the interface for interacting with TrustFabric server
type TrustFabricClient interface {
	// GetToken returns the current access token
	GetToken() (string, error)

	// GetTokenWithoutBearer returns the access token without bearer prefix
	GetTokenWithoutBearer() (string, error)

	// GetTokenWithScopes returns access token for the given set of scopes
	GetTokenWithScopes(scopes string, options ...TokenOption) (string, error)

	// GetTokenWithExchange returns access token by performing oauth token exchange
	GetTokenWithExchange(params TokenExchangeParams, opts ...TokenOption) (string, error)
}

type ServicePrincipal struct {
	Name      string
	Realm     string
	jwtToken  *JwtToken
	RawClaims []byte
}

type SessionPrincipal struct {
	Name      string
	jwtToken  *JwtToken
	RawClaims []byte
}

type CachedResult struct {
	result   interface{}
	clientIp string
	expiry   int64
}

type TokenValidationErr struct {
	err              error
	ServicePrincipal *ServicePrincipal
	SessionPrincipal *SessionPrincipal
}

type ServiceTokenValidator interface {
	Validate(serviceToken, clientIp string) (*ServicePrincipal, error)
}

type SessionTokenValidator interface {
	Validate(sessionToken, serviceToken, clientIp string) (*SessionPrincipal, *ServicePrincipal, error)
}

type JwtTokenValidator interface {
	Validate(jwt string, claims map[string]interface{}) (*JwtToken, error)
}

// Option add options for trustfabric client creation.
type Option func(c interface{})

type JwtToken struct {
	tokClaims *TokenClaims
	headers   *jose.Header
	rawClaims []byte
}

type TokenOption int

const (
	TokenOptionNoCache TokenOption = iota + 1 // do not cache the token results
)

type TokenExchangeParams struct {
	Subject  string `json:"sub"`
	Scope    string `json:"scope"`
	Audience string `json:"aud"`
	Resource string `json:"resource"`
	// for future enhancements
	// SubjectTokenType string
}

type ClaimsProvider interface {
	GetValue(name string) (interface{}, error)
}

type TokenClaims struct {
	Id           string                 `json:"jti,omitempty"`
	Subject      string                 `json:"sub,omitempty"`
	Issuer       string                 `json:"iss,omitempty"`
	Audience     []string               `json:"aud,omitempty"`
	Expiry       int64                  `json:"exp,omitempty"`
	NotBefore    int64                  `json:"nbf,omitempty"`
	IssuedAt     int64                  `json:"iat,omitempty"`
	ParentId     string                 `json:"parent_jti,omitempty"`
	Instances    []string               `json:"instances,omitempty"`
	Vot          string                 `json:"vot,omitempty"`
	Vtm          string                 `json:"vom,omitempty"`
	Vpc          string                 `json:"vpc,omitempty"`
	Realm        string                 `json:"realm,omitempty"`
	Namespace    string                 `json:"ns,omitempty"`
	Cluster      string                 `json:"cluster,omitempty"`
	Node         string                 `json:"node,omitempty"`
	Fqdn         string                 `json:"fqdn,omitempty"`
	Version      string                 `json:"ver,omitempty"`
	Azp          string                 `json:"azp,omitempty"`
	Azf          []string               `json:"azf,omitempty"`
	Scope        string                 `json:"scope,omitempty"`
	ClientId     string                 `json:"client_id,omitempty"`
	Application  string                 `json:"app,omitempty"`
	Pool         string                 `json:"pool,omitempty"`
	Entitlements map[string]interface{} `json:"entitlements,omitempty"`
}

const (
	HeaderKeyKid              = "kid"
	HeaderKeyX5u              = "x5u"
	HeaderKeyType             = "typ"
	ClaimKeyRealm             = "realm"
	TokenType                 = "JWT"
	HeaderKeyAlg              = "alg"
	DevKid                    = "devkid"
	Issuer                    = "trustfabric"
	GrantTypeTokenExchange    = "urn:ietf:params:oauth:grant-type:token-exchange"
	OAuthTokenTypeJwt         = "urn:ietf:params:oauth:token-type:jwt"
	OAuthTokenTypeAccessToken = "urn:ietf:params:oauth:token-type:access-token"
)

const devKeyBytes = `-----BEGIN PRIVATE KEY-----
MIIEvQIBADANBgkqhkiG9w0BAQEFAASCBKcwggSjAgEAAoIBAQDFHcHSJJDsuHiQ
Tswg08OOx82T45oLzgp8uLaDyDDEqD44+4J33/SYMJFZqpx1ZhBr4ux0Tn/oai+9
kVSR40ES7w/ambdijtXNrIrrcMtYj08p+oVaYH4HGCGvhrzcmn0eRLuGyYf3WuuP
zfxW+VDIRDuPjh82obn8xgEDAPW45idjh/unft4ym2wQIrviZ+NXuu/AJhjwPEKK
ZQ1UmZyrQePpxtgvE5JDqw+dXZe5lzUwdrId/JmH+vfxWjEMmu2JL5rES55Xjns4
R8oUEiZhomBUlrrUcln0Jsdm4pON+eiwE0NpowGkLIezD6rdniaVzpd8KVJxi/Zx
lpGiKE/lAgMBAAECggEAJL7EV+E7JvXIe9ZElUYEqYQznYMLP3IcYF2qoGxcMvzO
BJ9WFfSoywoavmVgnz30h7gYriHIFFJfLe5+nmeHxPjNssl+9x97Wcj1aKhxL8Qf
VMr/uvZL6BSmiusKH/Goq1DSyHCfKQxI51jV1nzJg1u84qjyxqNlYWqj26R9Kgdh
vBCD3Upv4Z5OS4JDpEhWeCPV7xSs+LyNRPHPETPdXNHdNPObuE+gcy4mhle/OqR7
L8N0u5qqTla9DZ1pixjAxwMS+9MUGClUUoe043L3HrKI7nr1pLPUuFMwFpcjDQ4l
zS7Cf0Gx+yuelB+TGVPrm/RWhs6L3+OPqm8/uJp97QKBgQDng4WSHUxFYW4vaqvy
IlrQq68Jg+OPP/7bXoSibMnuzQklTzgQt+YdE7C4GTkcv8KS1cf8lPMHK42oN4Yl
WFJanoY8z9pahFjYJN7zQlVsZCWqtOQ08fXD6fe/KIYvq0ImLaxn5zJLC3LseYmK
H3GsS8p7vyu7rp8o6orprclk3wKBgQDZ9uLrVeOdvX8g6BZaTZ6V5kW7YqgU8Vrt
eo8NJ76cReDcd7bkjUxUIBpTEEJJWQL3zRncDFmuq5zepgRCLM6Z1iZ8Yf2j5V48
jIEjMeEMru+xrx9AuKbXn7ICcaGxpLWlewj3rAKCUXJNwvtM3/kJM2hIAwoltAnK
yFdccB9/uwKBgHuVUa/1w8klgVP+dVsDy8aoXv+NT+QgHUOs6NBrkj/PY5pu91a1
VDkhUax0inA2TP9k7yR9vl2NekjZmtpEk3GcPbwomD7Jd0OqKvlf54m8y/6cIVXB
85dpRb7dOwQnP2Bx8R5l5Ar7SZXCKxF4R43Zx3TXT9kYFg4ZZZ3oDyGxAoGBAIG/
OW0lf40SlG6eOVAgDFrm7HOTUsLEuX/MCQOnuQuFfUk/6hs7EUiyo3j2oL7QwbeI
2+/lWi1j8smGwdoymflxRQ+dtUKu8t3QNb8hnfnS2NRIjq4UPRz17x0NT1dT2N1c
1AW62vOAUC6B9t3YJYKYm2biiFPRTFLt1zMre1SpAoGAa7sszt9oRv5SP8M7fG0v
hXRiHBzJv4i2ShkxvNXCrnqBETGTJ7VYkl/SlV86O0bF34uxZZuASOTQxIkOslb6
AUe/M1rYWsvZsV9zWS2hPC4iybrhDu4AMBFexDgT6c3esXFbwNh4bejinP7NLUpy
/NEPTJ30+Zb2ChOQArUdPq0=
-----END PRIVATE KEY-----`
