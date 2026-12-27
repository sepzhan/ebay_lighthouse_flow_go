package trustfabric

import (
	"bytes"
	"encoding/json"
	"github.com/go-jose/go-jose/v4"
	"github.corp.ebay.com/security-platform/pfsecapi/config"
	"github.corp.ebay.com/security-platform/pfsecapi/rest"
	"net/url"
	"os"
	"strings"
)

type JwksDownloader interface {
	Download() (*jose.JSONWebKeySet, error)
}

type jwksDownloaderImpl struct {
	cfg     config.Config
	jwksUrl string
	rClient rest.RestClient
}

func NewJwksDownloader(cfg config.Config, jwksUrl string) JwksDownloader {
	j := &jwksDownloaderImpl{jwksUrl: jwksUrl, cfg: cfg}
	j.rClient = rest.NewRestClientWithHook(cfg, nil)
	return j
}

func (j *jwksDownloaderImpl) Download() (*jose.JSONWebKeySet, error) {
	u, err := url.Parse(j.jwksUrl)
	if err != nil {
		return nil, err
	}
	var data []byte
	if strings.EqualFold(u.Scheme, "file") {
		data, err = os.ReadFile(u.Path)
	} else {
		data, err = j.rClient.GetRequest(j.jwksUrl, nil)
	}
	if err != nil {
		return nil, err
	}
	var keys jose.JSONWebKeySet
	if err = json.NewDecoder(bytes.NewReader(data)).Decode(&keys); err != nil {
		return nil, err
	}
	return &keys, nil
}
