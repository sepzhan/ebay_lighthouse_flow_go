package trustfabric

import "encoding/json"

// MapClaims returns the claims as Map
func (j *JwtToken) MapClaims() (map[string]interface{}, error) {
	var mapClaims map[string]interface{}
	if err := json.Unmarshal(j.rawClaims, &mapClaims); err != nil {
		return nil, err
	}
	return mapClaims, nil
}

// GetKeyID returns the token signing key id
func (j *JwtToken) GetKeyID() string {
	return j.headers.KeyID
}

func (serP *ServicePrincipal) Claims() (map[string]interface{}, error) {
	return serP.jwtToken.MapClaims()
}

func (sesP *SessionPrincipal) Claims() (map[string]interface{}, error) {
	return sesP.jwtToken.MapClaims()
}
