package protego

import (
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.corp.ebay.com/security-platform/pfsecapi/config"
	"github.corp.ebay.com/security-platform/pfsecapi/patronus"
	"github.corp.ebay.com/security-platform/pfsecapi/rest"
	"github.corp.ebay.com/security-platform/pfsecapi/trustfabric"
	"github.corp.ebay.com/security-platform/pfsecapi/util"
)

const (
	getCertApiPath  = "/publish/v1/certs"
	certChainParam  = "chain"
	certPollingPath = "/publish/v1/na/cert"
)

// protegoClientImpl implements ProtegoClient
type protegoClientImpl struct {
	config    config.Config
	rClient   rest.RestClient
	trfClient trustfabric.TrustFabricClient
}

// NewProtegoClient creates a new instance of ProtegoClient
func NewProtegoClient(config config.Config, trfClient trustfabric.TrustFabricClient) ProtegoClient {
	protegoClient := protegoClientImpl{config: config, trfClient: trfClient}
	protegoClient.rClient = rest.NewRestClientWithHook(config, protegoClient.authHook)
	return &protegoClient
}

// authHook injects TrustFabric token to the http requests
func (p *protegoClientImpl) authHook(_, _ *string, _ *[]byte, headers map[string]string) (err error) {
	var token string
	if token, err = p.trfClient.GetToken(); err == nil {
		headers[rest.HeaderAuthorization] = token
	}
	return err
}

func (p *protegoClientImpl) GetCert(req *GetCertRequest) (*GetCertResponse, error) {
	certURL := req.CertURL
	if certURL == "" {
		if req.CertID == "" {
			return nil, fmt.Errorf("either CertID or CertURL must be provied in GetCertRequest")
		}
		certURL = util.PathToUrl(p.config.ProtegoPubHost(), getCertApiPath, req.CertID, "")
	}
	parsedCertURL, err := url.Parse(certURL)
	if err != nil {
		return nil, fmt.Errorf("failed to parse certURL: %s, error: %s", certURL, err)
	}
	certChainParamValue := "true"
	if req.OnlyLeaf {
		certChainParamValue = "false"
	}
	query := parsedCertURL.Query()
	query.Set(certChainParam, certChainParamValue)
	parsedCertURL.RawQuery = query.Encode()
	certChainBytes, err := p.rClient.GetRequest(parsedCertURL.String(), nil)
	if err != nil {
		return nil, err
	}
	getCertResponse := &GetCertResponse{}
	getCertResponse.CertID = extractCertIdFromCertURL(parsedCertURL)
	getCertResponse.CertMaterial = string(certChainBytes[:])
	getCertResponse.LeafCert, err = p.validateAndReturnLeafCert(certChainBytes, req.SkipValidation)
	if err != nil {
		return nil, fmt.Errorf("failed to extract leaf cert details of the response from Protego Publisher, error: %s", err)
	}

	if req.IncludeKey {
		keyIdentifier := string(getCertResponse.LeafCert.SubjectKeyId[:])
		//for the certs that signed by protego, the keyExportURL will be put in the SubjectKeyId extension
		keyURL := strings.TrimSpace(keyIdentifier)
		if !strings.HasPrefix(keyURL, "http") {
			fmt.Printf("The SubjectKeyId: %s in cert: %s is not a valid url, trying to query it from protego\n", keyIdentifier,
				certURL)

			//if the SubjectKeyId isn't a valid url, try querying it from protego API
			keyURL, err = p.queryProtegoForKeyUrl(*parsedCertURL)
			if err != nil {
				_, ok := err.(rest.ServiceError)
				if ok {
					return nil, err
				}
				return nil, fmt.Errorf("failed to query cert key url, error: %s", err)
			}
		}
		exportKeyRespBytes, err := p.rClient.GetRequest(keyURL, nil)
		if err != nil {
			serviceErr, ok := err.(rest.ServiceError)
			if ok {
				tf, _ := p.trfClient.GetToken()
				//recreate the ServiceError to add more information
				return nil, &rest.ServiceError{Code: serviceErr.Code, Data: fmt.Sprintf("failed to fetch key with URL: %s, service error: %s, the tf info: %s", keyURL, serviceErr.Data, tf)}
			}
			return nil, fmt.Errorf("failed to fetch key with URL: %s, error: %s", keyURL, err)
		}
		exportKeyResp := &patronus.ExportKeyResponse{}
		if err := json.Unmarshal(exportKeyRespBytes, exportKeyResp); err != nil {
			return nil, fmt.Errorf("failed to unmarshal the ExportKey response, error: %s, keyURL: %s", err, keyURL)
		}
		getCertResponse.KeyMaterial = exportKeyResp.Material
	}
	return getCertResponse, nil
}

func (p *protegoClientImpl) validateAndReturnLeafCert(certChainBytes []byte, skipValidation bool) (*x509.Certificate, error) {
	var certChain []*x509.Certificate
	block, restPem := pem.Decode(certChainBytes)
	for block != nil {
		certInChain, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("failed to read certficate. error: %s, content: %s", err, certChainBytes)
		}
		if block.Type != "CERTIFICATE" {
			return nil, fmt.Errorf("bad X509 entry type, expected: CERTIFICATE, found: %s", block.Type)
		}
		certChain = append(certChain, certInChain)
		block, restPem = pem.Decode(restPem)
	}
	if len(certChain) == 0 {
		return nil, fmt.Errorf("no cert to be decoded. content: %s", certChainBytes)
	}

	//if only contains leaf cert, don't need to do the cert chain validation
	leftCert := certChain[0]
	if len(certChain) == 1 {
		return leftCert, nil
	}

	if !p.config.ProtegoSkipCertValidation() && !skipValidation {
		//verify the certChain
		verifyOpts := x509.VerifyOptions{}
		verifyOpts.KeyUsages = []x509.ExtKeyUsage{
			x509.ExtKeyUsageServerAuth,
			x509.ExtKeyUsageClientAuth,
		}
		//if the cert chain includes more certs, add all non-leaf certs as the trusted root cert
		if len(certChain) > 1 {
			verifyOpts.Roots = x509.NewCertPool()
			for i := 1; i < len(certChain); i++ {
				verifyOpts.Roots.AddCert(certChain[i])
			}
		}
		_, err := leftCert.Verify(verifyOpts)
		if err != nil {
			return nil, fmt.Errorf("failed to verfiy cert, error: %s", err)
		}
	}
	return certChain[0], nil
}

func extractCertIdFromCertURL(certURL *url.URL) string {
	_, file := path.Split(certURL.Path)
	return file
}

func (p *protegoClientImpl) CheckHostCert(pollingRequest *CheckHostCertRequest) (*CheckHostCertResponse, error) {
	var jsonBytes []byte
	var err error
	if pollingRequest.CheckingParam == nil {
		jsonBytes, err = json.Marshal(pollingRequest)
		if err != nil {
			return nil, fmt.Errorf("failed to do json.Marshal against certPollingRequest: %+v, error: %s", pollingRequest, err)
		}
	} else {
		jsonBytes, err = json.Marshal(pollingRequest.CheckingParam)
		if err != nil {
			return nil, fmt.Errorf("failed to do json.Marshal against certCheckingParam: %+v, error: %s", pollingRequest.CheckingParam, err)
		}
	}

	jsonStr := string(jsonBytes[:])
	fmt.Printf("Polling cert with request: %s\n", jsonStr)
	pollingURL := util.PathToUrl(p.config.ProtegoPubHost(), certPollingPath, "", "")

	//this tess:true header is for protego service use
	reqHeaders := map[string]string{"tess": "true"}
	pollingRespBody, err := p.rClient.PostRequest(pollingURL, jsonBytes, reqHeaders)
	if err != nil {
		serviceErr, ok := err.(rest.ServiceError)
		//if Protego returns 304, it means there's no cert changes, just return.
		if ok && serviceErr.Code == http.StatusNotModified {
			return &CheckHostCertResponse{HasUpdate: false}, nil
		}
		return nil, err
	}
	pollingResult := &CheckHostCertResponse{HasUpdate: true}
	if err = json.Unmarshal(pollingRespBody, pollingResult); err != nil {
		return nil, fmt.Errorf("failed to unmarshal cert polling response. resp: %s, error: %s", pollingRespBody, err)
	}
	return pollingResult, nil
}

func (p *protegoClientImpl) queryProtegoForKeyUrl(certURL url.URL) (string, error) {
	certURL.Path = certURL.Path + "/keyurl"
	keyUrlQueryUrl := certURL.String()
	fmt.Printf("Querying keyUrl using url: %s\n", keyUrlQueryUrl)
	resp, err := p.rClient.GetRequest(keyUrlQueryUrl, nil)
	if err != nil {
		return "", err
	}
	return string(resp), nil
}
