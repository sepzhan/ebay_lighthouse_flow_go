package trustfabric

import (
	"fmt"
	"github.corp.ebay.com/security-platform/pfsecapi/config"
	"github.corp.ebay.com/security-platform/pfsecapi/util"
)

type sessionTokenValidatorImpl struct {
	jwtValidator *jwtTokenValidator
	svcValidator ServiceTokenValidator
	cfg          config.Config
	serverName   string
}

func NewSessionTokenValidator(cfg config.Config, svcValidator ServiceTokenValidator) (SessionTokenValidator, error) {
	jwtValidator, err := newJwtTokenValidator(cfg, cfg.SessionTokenJwksUrl(), false)
	if err != nil {
		return nil, err
	}
	return newSessionTokenValidator(cfg, svcValidator, jwtValidator)
}

func newSessionTokenValidator(cfg config.Config, svcValidator ServiceTokenValidator, jwtValidator *jwtTokenValidator) (SessionTokenValidator, error) {
	validator := &sessionTokenValidatorImpl{cfg: cfg}
	validator.svcValidator = svcValidator
	validator.jwtValidator = jwtValidator
	var err error
	if _, ok := svcValidator.(*serviceTokenValidatorImpl); ok {
		validator.serverName = svcValidator.(*serviceTokenValidatorImpl).serverName
	} else if validator.serverName, err = cfg.AppName(); err != nil {
		return nil, err
	}
	return validator, nil
}

func (s *sessionTokenValidatorImpl) Validate(sessionToken, serviceToken, clientIp string) (*SessionPrincipal, *ServicePrincipal, error) {

	svp, err := s.svcValidator.Validate(serviceToken, clientIp)
	if err != nil {
		return nil, nil, err
	}
	jwt, err := s.jwtValidator.validate(sessionToken)
	if err != nil {
		return nil, nil, NewTokenValidationErr(err, svp, nil)
	}
	p, err := newSessionPrincipal(jwt)
	if err != nil {
		return nil, nil, NewTokenValidationErr(err, svp, nil)
	}
	if err := s.validateClaims(svp, jwt.tokClaims); err != nil {
		return nil, nil, NewTokenValidationErr(err, svp, p)
	}
	return p, svp, nil
}

func (s *sessionTokenValidatorImpl) validateClaims(svp *ServicePrincipal, tokClaims *TokenClaims) error {
	// check the audience claim
	if !util.SliceContains(tokClaims.Audience, s.serverName) {
		return fmt.Errorf("jwt does not contain the required audience '%s'", s.serverName)
	}
	if tokClaims.Issuer != s.cfg.SessionTokenIssuer() {
		return fmt.Errorf("jwt issuer '%s' is not allowed", tokClaims.Issuer)
	}

	if tokClaims.Azp == "" {
		return fmt.Errorf("session token does not contain 'azp' claim")
	}
	dnMap, err := util.ParseDn(tokClaims.Azp)
	if err != nil {
		return fmt.Errorf("error parsing 'azp' claim %s", tokClaims.Azp)
	}
	if azpName, ok := dnMap["o"]; !ok {
		return fmt.Errorf("'azp' claim do not contain 'o' attribute")
	} else {
		if azpName.(string) != svp.Name {
			return fmt.Errorf("azp name mismatch: expecting %s but found %s", svp.Name, azpName.(string))
		}
	}
	if realm, ok := dnMap["l"]; !ok {
		return fmt.Errorf("'azp' claim do not contain 'l' attribute")
	} else {
		if realm.(string) != svp.Realm {
			return fmt.Errorf("azp realm mismatch: expecting %s but found %s", svp.Realm, realm.(string))
		}
	}
	return nil
}
