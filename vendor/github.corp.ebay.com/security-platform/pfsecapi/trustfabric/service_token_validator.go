package trustfabric

import (
	"errors"
	"fmt"
	lru "github.com/hashicorp/golang-lru/v2"
	"github.corp.ebay.com/security-platform/pfsecapi/config"
	"github.corp.ebay.com/security-platform/pfsecapi/util"
	"time"
)

const (
	localRealm   = "local"
	s2sAccessKey = "s2saccess"
	appKey       = "app"
	version3     = "3"
	poolKey      = "pool"
	realmKey     = "realm"
	subKey       = "sub"
	emptyString  = ""
)

var (
	ErrNoMatchingS2sPolicy = errors.New("service token validation failed - no matching s2s access policy exist")
	ErrInvalidRealmForS2S  = errors.New("invalid realm 'dev' in token for s2s access policy validation")
)

type serviceTokenValidatorImpl struct {
	jwtValidator   *jwtTokenValidator
	claimsProvider ClaimsProvider
	cfg            config.Config
	allowedRealms  []string
	serverName     string
	serverRealm    string
	tokenCache     *lru.Cache[string, *CachedResult]
}

func NewServiceTokenValidator(cfg config.Config, options ...Option) (ServiceTokenValidator, error) {
	var err error
	validator := &serviceTokenValidatorImpl{cfg: cfg}
	for _, opt := range options {
		opt(validator)
	}
	if validator.serverName, err = getServerName(cfg, validator); err != nil {
		return nil, err
	}
	if validator.serverRealm, err = getRealm(cfg, validator); err != nil {
		return nil, err
	}
	validator.serverRealm = NormalizedRealm(validator.serverRealm)
	if len(validator.allowedRealms) == 0 {
		validator.allowedRealms = GetDefaultAllowedRealms(validator.serverRealm)
	}
	allowDev := validator.serverRealm == localRealm
	for i, r := range validator.allowedRealms {
		if r == localRealm {
			allowDev = true
			// replace local with dev as the token will only refer the local realm as 'dev'
			validator.allowedRealms[i] = devRealm
		}
	}
	validator.allowedRealms = util.RemoveDuplicates(validator.allowedRealms)
	if validator.jwtValidator == nil {
		jwtValidator, err1 := newJwtTokenValidator(cfg, cfg.ServiceTokenJwksUrl(), allowDev)
		if err1 != nil {
			return nil, err1
		}
		validator.jwtValidator = jwtValidator
	}
	if cfg.ServiceTokenCacheSize() > 0 {
		validator.tokenCache, _ = lru.New[string, *CachedResult](cfg.ServiceTokenCacheSize())
	}
	return validator, nil
}

func WithAllowedRealms(allowedRealms ...string) Option {
	return func(o interface{}) {
		if v, ok := o.(*serviceTokenValidatorImpl); ok {
			v.allowedRealms = allowedRealms
		}
	}
}

func WithClaimsProvider(claimsProvider ClaimsProvider) Option {
	return func(o interface{}) {
		if v, ok := o.(*serviceTokenValidatorImpl); ok {
			v.claimsProvider = claimsProvider
		}
	}
}

func withJwtTokenValidator(jwtValidator *jwtTokenValidator) Option {
	return func(o interface{}) {
		if v, ok := o.(*serviceTokenValidatorImpl); ok {
			v.jwtValidator = jwtValidator
		}
	}
}

func (s *serviceTokenValidatorImpl) cachedValidate(serviceToken, clientIp string) *ServicePrincipal {
	if s.tokenCache != nil {
		if cached, ok := s.tokenCache.Get(serviceToken); ok {
			if cached.clientIp == clientIp && time.Now().Unix() < cached.expiry {
				return cached.result.(*ServicePrincipal)
			}
			s.tokenCache.Remove(serviceToken)
		}
	}
	return nil
}

func (s *serviceTokenValidatorImpl) Validate(serviceToken, clientIp string) (*ServicePrincipal, error) {
	if res := s.cachedValidate(serviceToken, clientIp); res != nil {
		return res, nil
	}
	jwt, err := s.jwtValidator.validate(serviceToken)
	if err != nil {
		return nil, err
	}
	p, err := newServicePrincipal(jwt)
	if err != nil {
		return nil, err
	}
	if jwt.GetKeyID() == DevKid && p.Realm != devRealm {
		return nil, NewTokenValidationErr(fmt.Errorf("jwt realm must be '%s' for dev tokens", devRealm), p, nil)
	}
	if err := s.validateClaims(p, jwt, clientIp); err != nil {
		return nil, NewTokenValidationErr(err, p, nil)
	}
	s.cacheResult(p, serviceToken, clientIp)
	return p, nil
}

func (s *serviceTokenValidatorImpl) cacheResult(p *ServicePrincipal, serviceToken, clientIp string) {
	if s.tokenCache != nil {
		cached := &CachedResult{
			result:   p,
			expiry:   p.jwtToken.tokClaims.Expiry,
			clientIp: clientIp,
		}
		p.jwtToken = nil
		s.tokenCache.Add(serviceToken, cached)
	}
}

func (s *serviceTokenValidatorImpl) validateClaims(p *ServicePrincipal, jwt *JwtToken, clientIp string) error {
	// check the audience claim
	if p.Realm != devRealm {
		if !util.SliceContains(jwt.tokClaims.Audience, s.serverName) {
			return fmt.Errorf("jwt does not contain the required audience '%s'", s.serverName)
		}
		if len(jwt.tokClaims.Instances) > 0 {
			if clientIp == "" {
				return fmt.Errorf("client ip must be provided for service token validation")
			}
			if !util.SliceContains(jwt.tokClaims.Instances, clientIp) {
				return fmt.Errorf("jwt does not contain required instance claim '%s'", clientIp)
			}
		}
	}
	s2sPolicies := s.getMatchingS2SAccessPolicies(jwt)
	if len(s2sPolicies) > 0 {
		if err := s.validateAccessClaims(s2sPolicies, jwt); err != nil {
			return err
		}
	} else {
		if !util.SliceContains(s.allowedRealms, p.Realm) {
			return fmt.Errorf("jwt token realm '%s' is not allowed", p.Realm)
		}
	}

	if jwt.tokClaims.Issuer != s.cfg.ServiceTokenIssuer() {
		return fmt.Errorf("jwt issuer '%s' is not allowed", jwt.tokClaims.Issuer)
	}

	return nil
}

func (s *serviceTokenValidatorImpl) getMatchingS2SAccessPolicies(jwtToken *JwtToken) []map[string]interface{} {
	var s2sPolicies []map[string]interface{}
	entitlements := jwtToken.tokClaims.Entitlements
	if s.claimsProvider != nil && jwtToken.tokClaims.Version == version3 && len(entitlements) != 0 {
		if util.MapHasKey(entitlements, s2sAccessKey) {
			s2sAccessList := entitlements[s2sAccessKey].([]interface{})
			for _, s2s := range s2sAccessList {
				s2sPolicy := s2s.(map[string]interface{})
				if claimsContains(s2sPolicy, appKey, s.serverName) {
					s2sPolicies = append(s2sPolicies, s2sPolicy)
				}
			}
		}
	}
	return s2sPolicies
}

func (s *serviceTokenValidatorImpl) validateAccessClaims(s2sPolicies []map[string]interface{}, token *JwtToken) error {
	if token.GetKeyID() == DevKid {
		return ErrInvalidRealmForS2S
	}
	for _, policy := range s2sPolicies {
		// if a policy matches we allow
		match, err := s.policyMatches(policy)
		if err != nil {
			return err
		}
		if match {
			return nil
		}
	}
	// none of the policy matches
	return ErrNoMatchingS2sPolicy
}

func (s *serviceTokenValidatorImpl) policyMatches(s2sPolicy map[string]interface{}) (bool, error) {
	for k, v := range s2sPolicy {
		val, err := s.claimsProvider.GetValue(k)
		if err != nil {
			return false, fmt.Errorf("error getting claim value: %v", err)
		}
		if v == "" && val != nil {
			continue
		}
		if !claimValueMatches(v.(string), val) {
			return false, nil
		}
	}
	return true, nil
}

func claimValueMatches(srcVal string, dstVal interface{}) bool {
	switch dstVal.(type) {
	case string:
		return dstVal.(string) == srcVal
	case []string:
		return util.SliceContains(dstVal.([]string), srcVal)
	case nil:
		return false
	default:
		return fmt.Sprintf("%v", dstVal) == srcVal
	}
}

func claimsContains(claims map[string]interface{}, key, val string) bool {
	if v, ok := claims[key]; ok {
		return claimValueMatches(val, v)
	}
	return false
}

func getServerName(cfg config.Config, validator *serviceTokenValidatorImpl) (string, error) {
	// if initialized with a custom claims provider (non tf claims provider), use the value from it.
	_, trfClaimsProvider := validator.claimsProvider.(*jwtClaimsProvider)
	if validator.claimsProvider != nil && !trfClaimsProvider {
		return getStringValue(validator.claimsProvider, appKey)
	}
	return cfg.AppName()
}

func getRealm(cfg config.Config, validator *serviceTokenValidatorImpl) (string, error) {
	_, trfClaimsProvider := validator.claimsProvider.(*jwtClaimsProvider)
	if validator.claimsProvider != nil && !trfClaimsProvider {
		return getStringValue(validator.claimsProvider, realmKey)
	}
	return cfg.PodEnv()
}

func getStringValue(provider ClaimsProvider, key string) (string, error) {
	val, err := provider.GetValue(key)
	if err != nil {
		return emptyString, err
	}
	if val == nil {
		return emptyString, fmt.Errorf("service claim '%s' must be provided", key)
	}
	strVal, ok := val.(string)
	if !ok {
		return emptyString, fmt.Errorf("value for the service claim '%s' must be of 'string' type", key)
	}
	if strVal == emptyString {
		return emptyString, fmt.Errorf("value for the service claim '%s' must not be empty", key)
	}
	return strVal, nil
}
