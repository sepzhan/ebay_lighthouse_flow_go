package fidelius

import (
	"encoding/json"
	"net/url"
	"strconv"

	"github.corp.ebay.com/security-platform/pfsecapi/config"
	"github.corp.ebay.com/security-platform/pfsecapi/rest"
	"github.corp.ebay.com/security-platform/pfsecapi/trustfabric"
	"github.corp.ebay.com/security-platform/pfsecapi/util"
)

const (
	foldersApiPath = "/v1/api/folders"
	objectsApiPath = "/v1/api/objects"
	aclsApiPath    = "/v1/api/acls"
)

// fideliusClientImpl is the implementation of FideliusClient
type fideliusClientImpl struct {
	config    config.Config
	rClient   rest.RestClient
	trfClient trustfabric.TrustFabricClient
}

// NewFideliusClient creates an instance of FideliusClient
func NewFideliusClient(config config.Config, trfClient trustfabric.TrustFabricClient) FideliusClient {
	fideliusClient := fideliusClientImpl{config: config, trfClient: trfClient}
	fideliusClient.rClient = rest.NewRestClientWithHook(config, fideliusClient.authHook)
	return &fideliusClient
}

// authHook injects TrustFabric token to the http requests
func (f *fideliusClientImpl) authHook(_, _ *string, _ *[]byte, headers map[string]string) (err error) {
	var token string
	if token, err = f.trfClient.GetToken(); err == nil {
		headers[rest.HeaderAuthorization] = token
	}
	return err
}

// PutSecret creates or updates a secret in Fidelius
func (f *fideliusClientImpl) PutSecret(path string, value string) (r *PutSecretResponse, err error) {
	byteValue, err := json.Marshal(map[string]string{"value": value})
	if err != nil {
		return nil, err
	}

	target := util.PathToUrl(f.config.FideliusHost(), objectsApiPath, path, "")
	if data, err := f.rClient.PutRequest(target, byteValue, nil); err != nil {
		return nil, err
	} else {
		return r, util.JsonUnmarshal(data, &PutSecretResponse{}, &r)
	}
}

func (f *fideliusClientImpl) AddAcl(path string, req *AddAclRequest) (r *AddAclResponse, err error) {
	target := util.PathToUrl(f.config.FideliusHost(), aclsApiPath, path, "")
	acls, _ := json.Marshal(req)
	if data, err := f.rClient.PutRequest(target, acls, nil); err != nil {
		return nil, err
	} else {
		return r, util.JsonUnmarshal(data, &AddAclResponse{}, &r)
	}
}

func (f *fideliusClientImpl) DeleteAcl(path string, applicationIds ...string) (resp *DeleteAclResponse, err error) {
	target := util.PathToUrl(f.config.FideliusHost(), aclsApiPath, path, "")
	params, err := url.Parse(target)
	if err != nil {
		return nil, err
	}
	query := params.Query()
	for _, appId := range applicationIds {
		query.Add("application-id", appId)
	}
	params.RawQuery = query.Encode()
	target = params.String()
	if data, err := f.rClient.DeleteRequest(target, nil); err != nil {
		return nil, err
	} else {
		return resp, util.JsonUnmarshal(data, &DeleteAclResponse{}, &resp)
	}
}

func (f *fideliusClientImpl) GetAcl(path string) (r *GetAclResponse, err error) {
	target := util.PathToUrl(f.config.FideliusHost(), aclsApiPath, path, "")
	if data, err := f.rClient.GetRequest(target, nil); err != nil {
		return nil, err
	} else {
		return r, util.JsonUnmarshal(data, &GetAclResponse{}, &r)
	}
}

func (f *fideliusClientImpl) ListNodes(path, scope string, page, limit int) (r *ListNodesResponse, err error) {
	target := util.PathToUrl(f.config.FideliusHost(), foldersApiPath, path, "list")
	u, _ := url.Parse(target)
	q := u.Query()
	q.Set("scope", scope)
	q.Set("page", strconv.Itoa(page))
	q.Set("size", strconv.Itoa(limit))
	u.RawQuery = q.Encode()
	target = u.String()
	if data, err := f.rClient.GetRequest(target, nil); err != nil {
		return nil, err
	} else {
		return r, util.JsonUnmarshal(data, &ListNodesResponse{}, &r)
	}
}

func (f *fideliusClientImpl) GetSecret0(path string) ([]byte, error) {
	target := util.PathToUrl(f.config.FideliusHost(), objectsApiPath, path, "")
	return f.rClient.GetRequest(target, nil)
}

// GetSecret reads a secret from Fidelius
func (f *fideliusClientImpl) GetSecret(path string) (r *GetSecretResponse, err error) {
	if data, err := f.GetSecret0(path); err != nil {
		return nil, err
	} else {
		return r, util.JsonUnmarshal(data, &GetSecretResponse{}, &r)
	}
}

// DeleteSecret deletes a secret from Fidelius
func (f *fideliusClientImpl) DeleteSecret(path string) (r *DeleteSecretResponse, err error) {
	target := util.PathToUrl(f.config.FideliusHost(), objectsApiPath, path, "")
	if data, err := f.rClient.DeleteRequest(target, nil); err != nil {
		return nil, err
	} else {
		return r, util.JsonUnmarshal(data, &DeleteSecretResponse{}, &r)
	}
}

func (f *fideliusClientImpl) RollbackSecret(path string) (r *RollbackSecretResponse, err error) {
	target := util.PathToUrl(f.config.FideliusHost(), objectsApiPath, path, "rollback")
	if data, err := f.rClient.PostRequest(target, nil, nil); err != nil {
		return nil, err
	} else {
		return r, util.JsonUnmarshal(data, &RollbackSecretResponse{}, &r)
	}
}
