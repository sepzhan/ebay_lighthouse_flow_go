package trustfabric

import (
	"errors"
	"fmt"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.corp.ebay.com/security-platform/pfsecapi/config"
	"github.corp.ebay.com/security-platform/pfsecapi/util"
	"time"
)

const (
	devTokenX5u         = "internal://devcert"
	devRealm            = "dev"
	devClientIdTemplate = "cn=%s-app-ENVxxxxxxxx.xxx.ebay.com,ou=%s-app:ENVxxxxxxxx+l=%s, o=%s,dc=ebay, dc=com"
)

var audiences = jwt.Audience{"fidelius", "patronus", "patronuskmip", "protegoca", "protegopub", "protegoreg"}

// trustFabricDevClientImpl is an implementation of TrustFabricClient interface
type trustFabricDevClientImpl struct {
	config config.Config
	signer jose.Signer
}

func (t *trustFabricDevClientImpl) GetTokenWithExchange(_ TokenExchangeParams, _ ...TokenOption) (string, error) {
	return t.GetToken()
}

// NewTrustFabricDevClient creates a new instance of TrustFabricClient for Dev environment
func NewTrustFabricDevClient(config config.Config) TrustFabricClient {
	tfClient := trustFabricDevClientImpl{config: config}
	if signer, err := createSigner(); err != nil {
		fmt.Printf("Error loading dev signing key: %v\n", err.Error())
	} else {
		tfClient.signer = signer
	}
	return &tfClient
}

// GetTokenWithoutBearer returns token without bearer prefix
func (t *trustFabricDevClientImpl) GetTokenWithoutBearer() (string, error) {
	privateClaims := make(map[string]interface{})
	privateClaims[ClaimKeyRealm] = devRealm

	sub, err := getDevClientId(t.config)
	if err != nil {
		return "", err
	}
	claims := &jwt.Claims{
		Subject:   sub,
		Issuer:    Issuer,
		NotBefore: jwt.NewNumericDate(time.Now()),
		IssuedAt:  jwt.NewNumericDate(time.Now()),
		Expiry:    jwt.NewNumericDate(time.Now().Add(time.Hour * 24)),
		Audience:  audiences,
	}
	return t.getTokenWithoutBearer(claims, privateClaims)
}

func (t *trustFabricDevClientImpl) getTokenWithoutBearer(claims *jwt.Claims, pClaims map[string]interface{}) (string, error) {
	if t.signer == nil {
		return "", errors.New("trustfabric dev token signer is not initialized")
	}
	return jwt.Signed(t.signer).Claims(claims).Claims(pClaims).Serialize()
}

// GetToken returns the trust fabric access token
func (t *trustFabricDevClientImpl) GetToken() (string, error) {
	token, err := t.GetTokenWithoutBearer()
	if err == nil {
		token = "Bearer " + token
	}
	return token, err
}

func (t *trustFabricDevClientImpl) GetTokenWithScopes(scopes string, options ...TokenOption) (string, error) {
	return t.GetToken()
}

func getDevClientId(c config.Config) (string, error) {
	appName, err := c.AppName()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(devClientIdTemplate, appName, appName, devRealm, appName), nil
}

func createSigner() (jose.Signer, error) {
	headers := make(map[jose.HeaderKey]interface{})
	headers[HeaderKeyKid] = DevKid
	headers[HeaderKeyX5u] = devTokenX5u
	headers[HeaderKeyType] = TokenType
	opts := &jose.SignerOptions{
		ExtraHeaders: headers,
	}
	key, err := util.ParsePrivateKeyFromPEM([]byte(devKeyBytes))
	if err != nil {
		return nil, err
	}
	s, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, opts)
	if err != nil {
		return nil, err
	}
	return s, nil
}
