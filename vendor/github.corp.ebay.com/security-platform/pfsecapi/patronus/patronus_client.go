package patronus

import (
	"encoding/json"
	"github.corp.ebay.com/security-platform/pfsecapi/config"
	"github.corp.ebay.com/security-platform/pfsecapi/rest"
	"github.corp.ebay.com/security-platform/pfsecapi/trustfabric"
	"github.corp.ebay.com/security-platform/pfsecapi/util"
	"net/url"
	"strconv"
)

const (
	keysApiPath         = "/v1/api/keys"
	adminFoldersApiPath = "/v1/api/admin/folders"
	aclsApiPath         = "/v1/api/acls"
)

// patronusClientImpl implements PatronusClient
type patronusClientImpl struct {
	config    config.Config
	rClient   rest.RestClient
	trfClient trustfabric.TrustFabricClient
}

// NewPatronusClient creates a new instance of PatronusClient
func NewPatronusClient(config config.Config, trfClient trustfabric.TrustFabricClient) PatronusClient {
	patronusClient := patronusClientImpl{config: config, trfClient: trfClient}
	patronusClient.rClient = rest.NewRestClientWithHook(config, patronusClient.authHook)
	return &patronusClient
}

func (p *patronusClientImpl) authHook(_, _ *string, _ *[]byte, headers map[string]string) (err error) {
	var token string
	if token, err = p.trfClient.GetToken(); err == nil {
		headers[rest.HeaderAuthorization] = token
	}
	return err
}

// GetKey reads a key from Patronus
func (p *patronusClientImpl) GetKey(keyRef string) (r *GetKeyResponse, err error) {
	url := util.PathToUrl(p.config.PatronusHost(), keysApiPath, keyRef, "")
	if data, err := p.rClient.GetRequest(url, nil); err != nil {
		return nil, err
	} else {
		return r, util.JsonUnmarshal(data, &GetKeyResponse{}, &r)
	}
}

func (p *patronusClientImpl) GetKeys(path string) (r []GetKeyResponse, err error) {
	url := util.PathToUrl(p.config.PatronusHost(), keysApiPath, path, "versions")
	if data, err := p.rClient.GetRequest(url, nil); err != nil {
		return nil, err
	} else {
		err = json.Unmarshal(data, &r)
		return  r, err
	}
}

// ExportKey exports a key including the key material from Patronus
func (p *patronusClientImpl) ExportKey(keyRef string) (r *ExportKeyResponse, err error) {
	url := util.PathToUrl(p.config.PatronusHost(), keysApiPath, keyRef, "export")
	if data, err := p.rClient.GetRequest(url, nil); err != nil {
		return nil, err
	} else {
		return r, util.JsonUnmarshal(data, &ExportKeyResponse{}, &r)
	}
}

func (p *patronusClientImpl) CreateKey(keyPath, profile string) (r *CreateKeyResponse, err error) {
	url := util.PathToUrl(p.config.PatronusHost(), keysApiPath, keyPath, "")
	if data, err := p.rClient.PostRequest(url, []byte("{\"profileName\": \""+profile+"\"}"), nil); err != nil {
		return nil, err
	} else {
		return r, util.JsonUnmarshal(data, &CreateKeyResponse{}, &r)
	}
}

func (p *patronusClientImpl) RotateKey(keyPath string) (r *RotateKeyResponse, err error) {
	url := util.PathToUrl(p.config.PatronusHost(), keysApiPath, keyPath, "versions")
	if data, err := p.rClient.PostRequest(url, []byte("{}"), nil); err != nil {
		return nil, err
	} else {
		return r, util.JsonUnmarshal(data, &RotateKeyResponse{}, &r)
	}
}

func (p *patronusClientImpl) AddAcl(path string, req *AddAclRequest) (r *AddAclResponse, err error) {
	url := util.PathToUrl(p.config.PatronusHost(), aclsApiPath, path, "")
	acls, _ := json.Marshal(req)
	if data, err := p.rClient.PutRequest(url, []byte(acls), nil); err != nil {
		return nil, err
	} else {
		return r, util.JsonUnmarshal(data, &AddAclResponse{}, &r)
	}
}

func (p *patronusClientImpl) GetAcl(path string) (r *GetAclResponse, err error) {
	url := util.PathToUrl(p.config.PatronusHost(), aclsApiPath, path, "")
	if data, err := p.rClient.GetRequest(url, nil); err != nil {
		return nil, err
	} else {
		return r, util.JsonUnmarshal(data, &GetAclResponse{}, &r)
	}
}

func (p *patronusClientImpl) GetExpiredKeys(application string, daysAfter int) (string, error) {
	target := util.PathToUrl(p.config.PatronusHost(), adminFoldersApiPath, application, "expiring-keys")
	u, _ := url.Parse(target)
	q := u.Query()
	q.Set("expiringInDays", strconv.Itoa(daysAfter))
	u.RawQuery = q.Encode()
	target = u.String()
	contents, err := p.rClient.GetRequest(target, nil)
	return util.ResponseToString(contents, err)
}

func (p *patronusClientImpl) ListKeyOwners() (string, error) {
	url := util.PathToUrl(p.config.PatronusHost(), adminFoldersApiPath, "applications", "")
	contents, err := p.rClient.GetRequest(url, nil)
	return util.ResponseToString(contents, err)
}
