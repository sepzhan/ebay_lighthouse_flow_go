package trustfabric

import (
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/go-jose/go-jose/v4"
	"github.corp.ebay.com/security-platform/pfsecapi/config"
	"github.corp.ebay.com/security-platform/pfsecapi/util"
	"strings"
	"time"
)

const (
	bearerPrefix = "Bearer "
)

var (
	ErrInvalidIssuer   = errors.New("token contains invalid issuer claim")
	ErrInvalidSubject  = errors.New("token contains invalid subject claim")
	ErrInvalidExpiry   = errors.New("token contains invalid expiry claim")
	ErrInvalidAudience = errors.New("token contains invalid audience claim")
	SigAlgorithms      = []jose.SignatureAlgorithm{jose.RS256, jose.RS384, jose.RS512, jose.ES256, jose.ES384,
		jose.ES512, jose.PS256, jose.PS384, jose.PS512}
)

type jwtTokenValidator struct {
	cfg      config.Config
	jwks     JwksDownloader
	keySet   *jose.JSONWebKeySet
	devKey   *rsa.PublicKey
	allowDev bool
}

func NewJwtTokenValidator(cfg config.Config, jwks string) (JwtTokenValidator, error) {
	return newJwtTokenValidator(cfg, jwks, false)
}

func (j *jwtTokenValidator) Validate(jwt string, expected map[string]interface{}) (*JwtToken, error) {
	tok, err := j.validate(jwt)
	if err != nil {
		return nil, err
	}
	if len(expected) > 0 {
		mapClaims, err := tok.MapClaims()
		if err != nil {
			return nil, fmt.Errorf("error parsing token claims: %w", err)
		}
		for k, v := range expected {
			val, exist := mapClaims[k]
			if !exist {
				return nil, fmt.Errorf("jwt is missing a must have claim: %s", k)
			}
			if v != nil && !valueMatchesOrContains(val, v) {
				return nil, fmt.Errorf("jwt claim '%s' does not match expected value: %s", k, v)
			}
		}
	}
	return tok, nil
}

func valueMatchesOrContains(src, dst interface{}) bool {
	switch src.(type) {
	case []string:
		for _, v := range src.([]string) {
			if v == dst {
				return true
			}
		}
	case []interface{}:
		for _, v := range src.([]interface{}) {
			if v == dst {
				return true
			}
		}
	default:
		return src == dst
	}
	return false
}

func newJwtTokenValidator(cfg config.Config, jwksUrl string, allowDev bool) (*jwtTokenValidator, error) {
	jwks := NewJwksDownloader(cfg, jwksUrl)
	return newJwtTokenValidatorInternal(cfg, jwks, allowDev)
}

func newJwtTokenValidatorInternal(cfg config.Config, jwks JwksDownloader, allowDev bool) (*jwtTokenValidator, error) {
	jwtValidator := &jwtTokenValidator{cfg: cfg, allowDev: allowDev}
	jwtValidator.jwks = jwks
	if allowDev {
		if devPrivateKey, err := util.ParsePrivateKeyFromPEM([]byte(devKeyBytes)); err != nil {
			return nil, err
		} else {
			jwtValidator.devKey = &devPrivateKey.PublicKey
		}
	}
	return jwtValidator, nil
}

func (j *jwtTokenValidator) keyFunc(kid string) (interface{}, error) {
	if j.allowDev && kid == DevKid {
		return j.devKey, nil
	}
	keys := j.keySet.Key(kid)
	if len(keys) == 0 {
		return nil, fmt.Errorf("jwt header contains unknown kid")
	}
	return keys[0], nil
}

func (j *jwtTokenValidator) ensureKeyLoaded() error {
	if j.keySet == nil {
		var err error
		if j.keySet, err = j.jwks.Download(); err != nil {
			return err
		}
	}
	return nil
}

func (j *jwtTokenValidator) validate(jwtToken string) (*JwtToken, error) {
	if strings.HasPrefix(jwtToken, bearerPrefix) {
		jwtToken = strings.TrimPrefix(jwtToken, bearerPrefix)
	}
	if err := j.ensureKeyLoaded(); err != nil {
		return nil, err
	}
	jwt, err := verify(jwtToken, j.keyFunc)
	if err != nil {
		return nil, err
	}
	if jwt.GetKeyID() == DevKid && len(jwt.tokClaims.Realm) > 0 && jwt.tokClaims.Realm != devRealm {
		return nil, fmt.Errorf("jwt realm must be '%s' for dev tokens", devRealm)
	}
	return jwt, nil
}

func verify(token string, keyFunc func(kid string) (interface{}, error)) (*JwtToken, error) {
	object, err := jose.ParseSignedCompact(token, SigAlgorithms)
	if err != nil {
		return nil, err
	}
	if len(object.Signatures) == 0 || len(object.Signatures[0].Signature) == 0 {
		return nil, errors.New("token do not contain a valid signature")
	}
	headers := object.Signatures[0].Protected
	if headers.KeyID == "" {
		return nil, fmt.Errorf("jwt header is missing kid")
	}
	key, err := keyFunc(headers.KeyID)
	if err != nil {
		return nil, err
	}
	data, err := object.Verify(key)
	if err != nil {
		return nil, err
	}
	var tokClaims TokenClaims
	if err := json.Unmarshal(data, &tokClaims); err != nil {
		return nil, err
	}
	if err := tokClaims.Verify(); err != nil {
		return nil, err
	}
	return &JwtToken{
		headers:   &headers,
		tokClaims: &tokClaims,
		rawClaims: data,
	}, nil
}

func GetUnverifiedClaims(token string) (map[string]interface{}, error) {
	object, err := jose.ParseSignedCompact(token, SigAlgorithms)
	if err != nil {
		return nil, err
	}
	var mapClaims map[string]interface{}
	if err := json.Unmarshal(object.UnsafePayloadWithoutVerification(), &mapClaims); err != nil {
		return nil, err
	}
	return mapClaims, nil
}

func (t *TokenClaims) Verify() error {
	if t.Issuer == "" {
		return ErrInvalidIssuer
	}
	if t.Subject == "" {
		return ErrInvalidSubject
	}
	now := time.Now().Unix()
	if t.NotBefore > 0 && now < t.NotBefore {
		return fmt.Errorf("token is not valid until %v", time.Unix(t.NotBefore, 0))
	}
	if t.Expiry == 0 {
		return ErrInvalidExpiry
	}
	if now > t.Expiry {
		return fmt.Errorf("token is expired at %v", time.Unix(t.Expiry, 0))
	}
	if len(t.Audience) == 0 {
		return ErrInvalidAudience
	}
	return nil
}
