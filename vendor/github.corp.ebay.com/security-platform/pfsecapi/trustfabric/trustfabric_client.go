package trustfabric

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/go-jose/go-jose/v3"
	"github.corp.ebay.com/security-platform/pfsecapi/logger"
	"github.corp.ebay.com/security-platform/pfsecapi/util"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.corp.ebay.com/security-platform/pfsecapi/config"
	"github.corp.ebay.com/security-platform/pfsecapi/rest"
)

const (
	clientIdTemplate      = "networkaddress=%s,ou=%s+l=%s,o=%s,dc=tess,dc=ebay,dc=com"
	tfTokenEndpointURL    = "https://%s/v3/token"
	codeGrantPathTemplate = "/var/run/secrets/trustfabric/trustfabric_%s.cg"
)

// trustFabricClientImpl is an implementation of TrustFabricClient interface
type trustFabricClientImpl struct {
	config            config.Config
	rClient           rest.RestClient
	tokenRes          *tokenResponse
	scopedTokenResMap map[string]*tokenResponse
	bgRefreshStarted  bool
	lock              sync.Mutex
	clientId          string
	grantFilePath     string
}

// tokenResponse describes the object returned by the trustfabric token api calls
type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token,omitempty"`
	TokenType    string `json:"token_type"`
	ExpiresIn    uint64 `json:"expires_in"`
	expiry       time.Time
	nextRefresh  time.Time
}

// NewTrustFabricClient creates a new instance of TrustFabricClient
func NewTrustFabricClient(config config.Config) TrustFabricClient {
	tfClient := trustFabricClientImpl{config: config}
	tfClient.rClient = rest.NewRestClient(config)
	tfClient.grantFilePath, _ = getGrantFilePath(config)
	tfClient.clientId, _ = initializeClientId(config, tfClient.grantFilePath)
	tfClient.scopedTokenResMap = make(map[string]*tokenResponse)
	setEnvironment(tfClient.clientId)
	return &tfClient
}

// GetTokenWithoutBearer returns token without bearer prefix
func (t *trustFabricClientImpl) GetTokenWithoutBearer() (string, error) {
	if !isTokenValid(t.tokenRes) {
		t.lock.Lock()
		defer t.lock.Unlock()
		if !isTokenValid(t.tokenRes) {
			grant, err := readGrant(t)
			if err != nil {
				return "", err
			}
			t.tokenRes, err = getTokenForGrant(t, grant, nil)
			if err != nil {
				return "", err
			}
		}
	}
	return t.tokenRes.AccessToken, nil
}

// GetToken returns the trust fabric access token
func (t *trustFabricClientImpl) GetToken() (string, error) {
	token, err := t.GetTokenWithoutBearer()
	if err == nil {
		token = "Bearer " + token
	}
	return token, err
}

// GetTokenWithScopes returns the trust fabric access token for the given set of scopes
func (t *trustFabricClientImpl) GetTokenWithScopes(scopes string, options ...TokenOption) (string, error) {
	cache := true
	for _, option := range options {
		if option == TokenOptionNoCache {
			cache = false
		}
	}
	if tok, ok := t.scopedTokenResMap[scopes]; ok && cache {
		if isTokenValid(tok) {
			return tok.AccessToken, nil
		}
	}
	t.lock.Lock()
	defer t.lock.Unlock()
	grant, err := readGrant(t)
	if err != nil {
		return "", err
	}
	tokRes, err1 := getTokenForGrant(t, grant, &scopes)
	if err1 != nil {
		return "", err1
	}
	if cache {
		t.scopedTokenResMap[scopes] = tokRes
	}
	return tokRes.AccessToken, nil
}

func (t *trustFabricClientImpl) GetTokenWithExchange(params TokenExchangeParams, _ ...TokenOption) (string, error) {
	actor, err := t.GetTokenWithoutBearer()
	if err != nil {
		return "", fmt.Errorf("error getting actor token: %w", err)
	}
	postData := url.Values{}
	postData.Set("grant_type", GrantTypeTokenExchange)
	subject := params.Subject
	if subject == "" {
		subject = actor
	}
	postData.Set("subject_token", subject)
	postData.Set("subject_token_type", OAuthTokenTypeJwt)
	postData.Set("actor_token", actor)
	postData.Set("actor_token_type", OAuthTokenTypeAccessToken)
	postData.Set("scope", params.Scope)
	postData.Set("resource", params.Resource)
	postData.Set("audience", params.Audience)
	body := postData.Encode()
	tokenRes, err := sendTokenRequest(t, []byte(body))
	if err != nil {
		return "", err
	}
	return tokenRes.AccessToken, nil
}

func setEnvironment(clientId string) {
	if clientId != "" {
		dnMap, err := util.ParseDn(clientId)
		if err != nil {
			return
		}
		if app, ok := dnMap["o"]; ok && os.Getenv(config.AppName) == "" {
			_ = os.Setenv(config.AppName, app.(string))
		}
		if pool, ok := dnMap["ou"]; ok && os.Getenv(config.AppInstanceName) == "" {
			_ = os.Setenv(config.AppInstanceName, pool.(string))
		}
		if realm, ok := dnMap["l"]; ok && os.Getenv(config.PodEnv) == "" {
			_ = os.Setenv(config.PodEnv, realm.(string))
		}
	}
}

// isTokenValid checks if the token in the tokenResponse is valid or not
func isTokenValid(tokenRes *tokenResponse) bool {
	return tokenRes != nil && time.Now().Before(tokenRes.expiry)
}

// readGrant reads the trustfabric token grant for the current application
func readGrant(t *trustFabricClientImpl) (string, error) {
	if t.grantFilePath == "" {
		gfPath, err := getGrantFilePath(t.config)
		if err != nil {
			return "", err
		}
		t.grantFilePath = gfPath
	}

	for {
		grant, err := readGrantFromPath(t.grantFilePath)
		if err != nil {
			return "", err
		}
		if grant != "" {
			return grant, nil
		}
		time.Sleep(1 * time.Second)
	}
}

func readGrantFromPath(grantFilePath string) (string, error) {
	if _, err := os.Stat(grantFilePath); os.IsNotExist(err) {
		logger.Warn("failed reading grant %v , err: %v\n", grantFilePath, err)
		return "", nil
	} else {
		data, err := os.ReadFile(grantFilePath)
		if err != nil {
			logger.Warn("error reading grant: %v\n", err)
			return "", fmt.Errorf("error reading grant file %v : %v", grantFilePath, err.Error())
		}
		logger.Info("succeeded reading grant")
		grant := strings.TrimSpace(string(data))
		if len(grant) == 0 {
			logger.Warn("grant is empty")
		}
		return grant, nil
	}
}

func (t *trustFabricClientImpl) refreshTask() {
	for {
		sleepDurationInSeconds := 60
		if t.tokenRes != nil {
			now := time.Now().Unix()
			nxtRefresh := t.tokenRes.nextRefresh.Unix()
			if now < nxtRefresh {
				sleepDurationInSeconds = int(nxtRefresh - now)
			} else if (now - nxtRefresh) > 10 {
				sleepDurationInSeconds = 5 * 60 // 5 minutes
			}
		}
		time.Sleep(time.Duration(sleepDurationInSeconds * int(time.Second)))
		if t.tokenRes == nil || t.tokenRes.nextRefresh.Unix() < time.Now().Unix() {
			// need to run in a function to invoke defer
			func() {
				t.lock.Lock()
				defer t.lock.Unlock()
				if grant, err := readGrant(t); err == nil {
					tokenRes, err1 := getTokenForGrant(t, grant, nil)
					if err1 == nil {
						t.tokenRes = tokenRes
					}
				}
			}()
		}
	}
}

func getGrantFilePath(cfg config.Config) (string, error) {
	grantFilePath, err := cfg.TrfGrantFile()

	if err == nil {
		return grantFilePath, nil
	}
	podName, err := cfg.PodName()
	if err == nil {
		return fmt.Sprintf(codeGrantPathTemplate, podName), nil
	}
	logger.Info("config value for pod-name is not set. will use hostname as the pod name")
	if hostName, err1 := cfg.HostName(); err1 != nil {
		logger.Warn("fail to detect hostname: %s", err1.Error())
		return "", err
	} else {
		return fmt.Sprintf(codeGrantPathTemplate, hostName), nil
	}
}

func initializeClientId(c config.Config, grantFilePath string) (string, error) {
	clientId, err := c.TrfClientId()
	if err == nil {
		return clientId, nil
	}
	if grantFilePath != "" {
		grant, _ := readGrantFromPath(grantFilePath)
		if grant != "" {
			return getClientIdFromGrant(grant)
		}
	}
	return "", errors.New("failed to initialize client id")
}

func getClientId(c config.Config, grant string) (string, error) {
	clientId, err := c.TrfClientId()
	if err == nil {
		return clientId, nil
	}
	if grant != "" {
		// client id is not provided. first try to extract from the code grant.
		clientId, err = getClientIdFromGrant(grant)
		if err == nil {
			return clientId, nil
		}
	}
	// still no client id. construct a new one from environment variables
	podIP, err := c.PodIP()
	if err != nil {
		return "", err
	}

	appName, err := c.AppName()
	if err != nil {
		return "", err
	}

	podEnv, err := c.PodEnv()
	if err != nil {
		return "", err
	}

	podAppInst, err := c.PodAppInst()
	if err != nil {
		return "", err
	}

	return fmt.Sprintf(clientIdTemplate, podIP, podAppInst, podEnv, appName), nil
}

func getClientIdFromGrant(grant string) (string, error) {
	obj, err := jose.ParseSigned(grant)
	if err != nil {
		return "", err
	}
	body := obj.UnsafePayloadWithoutVerification()
	var mapClaims map[string]interface{}
	if err1 := json.Unmarshal(body, &mapClaims); err1 != nil {
		return "", err1
	}
	if sub, exist := mapClaims[subKey]; exist {
		return sub.(string), nil
	}
	return "", errors.New("unable to determine client id. code grant does not contain 'sub' claim")
}

// getTokenForGrant returns the trustfabric access token in exchange for a valid grant
func getTokenForGrant(t *trustFabricClientImpl, grant string, scopes *string) (*tokenResponse, error) {
	if t.clientId == "" {
		clientId, err := getClientId(t.config, grant)
		if err != nil {
			return nil, err
		}
		t.clientId = clientId
		setEnvironment(clientId)
	}
	body := "client_id=" + url.QueryEscape(t.clientId) + "&grant_type=authorization_code&code=" + grant
	if scopes != nil {
		body += "&scope=" + url.QueryEscape(*scopes)
	}
	tokenRes, err := sendTokenRequest(t, []byte(body))
	if err != nil {
		return nil, err
	}
	// set the expiry two minutes earlier so that we don't hand out token that is about to expire
	expireBuffer := time.Minute * 2
	if time.Duration(tokenRes.ExpiresIn)*time.Second <= expireBuffer {
		// if the token life is less than 2 minutes don't use any buffer. use the actual expiry time
		expireBuffer = 0
	}
	tokenRes.expiry = time.Now().Local().Add(time.Second*time.Duration(tokenRes.ExpiresIn) - expireBuffer)
	// enable background refresh only for non scooped token requests
	if t.config.TrfBgRefreshEnabled() && scopes == nil {
		tokenRes.nextRefresh = time.Now().Local().Add((time.Second * time.Duration(tokenRes.ExpiresIn)) / 2)
		if !t.bgRefreshStarted {
			go t.refreshTask()
			t.bgRefreshStarted = true
			if t.config.DebugEnabled() {
				logger.Debug("background refresh thread started")
			}
		}
	}
	return tokenRes, nil
}

func sendTokenRequest(t *trustFabricClientImpl, body []byte) (*tokenResponse, error) {
	tfHost := t.config.TrustFabricHost()
	headers := make(map[string]string)
	headers["Content-Type"] = "application/x-www-form-urlencoded"
	headers["Content-Length"] = strconv.Itoa(len(body))

	path := fmt.Sprintf(tfTokenEndpointURL, tfHost)

	data, err := t.rClient.PostRequest(path, body, headers)

	if err != nil {
		return nil, fmt.Errorf("error getting access token from trustfabric: %s", err.Error())
	}
	tokenRes := &tokenResponse{}
	err = json.Unmarshal(data, tokenRes)
	if err != nil {
		return nil, fmt.Errorf("error parsing token response from trustfabric: %s", err.Error())
	}
	return tokenRes, nil
}
