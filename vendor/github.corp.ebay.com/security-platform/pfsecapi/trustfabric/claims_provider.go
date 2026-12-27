package trustfabric

import (
	"github.corp.ebay.com/security-platform/pfsecapi/util"
	"sync"
	"time"
)

type mapClaimsProvider struct {
	claims map[string]interface{}
}

type jwtClaimsProvider struct {
	tfClient    TrustFabricClient
	delegate    ClaimsProvider
	nextRenewal int64
	lock        sync.Mutex
}

func NewMapClaimsProvider(claims map[string]interface{}) (ClaimsProvider, error) {
	cp := &mapClaimsProvider{claims: claims}
	if err := deriveMissingClaims(claims); err != nil {
		return nil, err
	}
	return cp, nil
}

func deriveMissingClaims(claims map[string]interface{}) error {
	if !(util.MapHasKey(claims, appKey) && util.MapHasKey(claims, poolKey)) && util.MapHasKey(claims, subKey) {
		dnMap, err := util.ParseDn(claims[subKey].(string))
		if err != nil {
			return err
		}
		if app, ok := dnMap["o"]; ok && !util.MapHasKey(claims, appKey) {
			claims[appKey] = app
		}
		if pool, ok := dnMap["ou"]; ok && !util.MapHasKey(claims, poolKey) {
			claims[poolKey] = pool
		}
		if realm, ok := dnMap["l"]; ok && !util.MapHasKey(claims, realmKey) {
			claims[realmKey] = realm
		}
	}
	return nil
}

func (m *mapClaimsProvider) GetValue(name string) (interface{}, error) {
	return m.claims[name], nil
}

func NewJwtClaimsProvider(tfClient TrustFabricClient) ClaimsProvider {
	return &jwtClaimsProvider{tfClient: tfClient}
}

func (j *jwtClaimsProvider) GetValue(name string) (interface{}, error) {
	if j.delegate == nil {
		j.lock.Lock()
		defer j.lock.Unlock()
		if j.delegate == nil {
			newDelegate, err := j.newDelegate()
			if err != nil {
				return nil, err
			}
			j.delegate = newDelegate
			j.updateNextRenewalTime(newDelegate)
		}
	}
	if j.nextRenewal < time.Now().Unix() {
		j.updateDelegate()
	}
	return j.delegate.GetValue(name)
}

func (j *jwtClaimsProvider) updateDelegate() {
	if j.lock.TryLock() {
		defer j.lock.Unlock()
		if newDelegate, err := j.newDelegate(); err == nil {
			j.updateNextRenewalTime(newDelegate)
			j.delegate = newDelegate
		}
	}
}

func (j *jwtClaimsProvider) updateNextRenewalTime(delegate ClaimsProvider) {
	if exp, err := delegate.GetValue("exp"); err == nil && exp != nil {
		j.nextRenewal = util.GetAsInt64(exp)
	}
	now := time.Now().Unix()
	if j.nextRenewal < now {
		j.nextRenewal = now + int64(time.Minute)*30
	}
}

func (j *jwtClaimsProvider) newDelegate() (ClaimsProvider, error) {
	token, err := j.tfClient.GetTokenWithoutBearer()
	if err != nil {
		return nil, err
	}
	mapClaims, err1 := GetUnverifiedClaims(token)
	if err1 != nil {
		return nil, err1
	}
	c, err2 := NewMapClaimsProvider(mapClaims)
	if err2 != nil {
		return nil, err2
	}
	return c, nil
}
