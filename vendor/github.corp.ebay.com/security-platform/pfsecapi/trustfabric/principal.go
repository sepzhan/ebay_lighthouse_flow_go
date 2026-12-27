package trustfabric

import (
	"fmt"
	"github.corp.ebay.com/security-platform/pfsecapi/util"
)

func newServicePrincipal(jwt *JwtToken) (*ServicePrincipal, error) {
	var p ServicePrincipal
	p.Name = jwt.tokClaims.Application
	p.Realm = jwt.tokClaims.Realm
	if p.Name == "" || p.Realm == "" {
		if jwt.tokClaims.Subject == "" {
			return nil, fmt.Errorf("token does not contain 'sub' claim")
		}
		dnMap, err := util.ParseDn(jwt.tokClaims.Subject)
		if err != nil {
			return nil, err
		}
		if name, ok := dnMap["o"]; !ok {
			return nil, fmt.Errorf("token subject claim do not contain 'ou' attribute")
		} else {
			p.Name = name.(string)
		}
		if realm, ok := dnMap["l"]; !ok {
			return nil, fmt.Errorf("token subject claim do not contain 'l' attribute")
		} else {
			p.Realm = realm.(string)
		}
	}
	p.jwtToken = jwt
	p.RawClaims = jwt.rawClaims
	return &p, nil
}

func newSessionPrincipal(jwt *JwtToken) (*SessionPrincipal, error) {
	if jwt.tokClaims.Subject == "" {
		return nil, fmt.Errorf("sesison token does not contain 'sub' claim")
	}
	var p SessionPrincipal
	p.Name = jwt.tokClaims.Subject
	p.jwtToken = jwt
	p.RawClaims = jwt.rawClaims
	return &p, nil
}
