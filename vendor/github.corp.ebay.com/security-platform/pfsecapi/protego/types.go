package protego

import "crypto/x509"

type ProtegoClient interface {
	//Gets the cert from Protego Publisher, params see GetCertRequest
	GetCert(*GetCertRequest) (*GetCertResponse, error)
	//Check the last host cert
	CheckHostCert(request *CheckHostCertRequest) (*CheckHostCertResponse, error)
}

//Only one of CertID and CertURL need to be provided, if both are provided, CertURL will take precedence
//If OnlyLeaf is set to true, only the Leaf Cert will be in the response CertPEM field,
//If IncludeKey is set to true, the key will be also fetched and put in the KeyMaterial field in the response struct
type GetCertRequest struct {
	CertID     string
	CertURL    string
	OnlyLeaf   bool
	IncludeKey bool
	SkipValidation bool
}

type GetCertResponse struct {
	//the CertMaterial is the cert in PEM format, this could be a Cert Chain (contains multiple certificate blocks)
	CertMaterial string
	LeafCert     *x509.Certificate
	CertID       string
	//the KeyMaterial is the key in PEM format, this field is filled only the includeKey=true in the GetCertRequest
	KeyMaterial string
}

type CheckHostCertRequest struct {
	Serial string `json:"serial"`
	Issuer string `json:"issuer"`
	//checkingParam is used to query a cert that is being generated. when doing the cert polling, if a new cert is needed,
	//protego will return a cert reference object in the response.Request field and the successive calls should use this param as query request body
	CheckingParam map[string]interface{} `json:"-"`
}

type CheckHostCertResponse struct {
	HasUpdate   bool                   `json:"-"`
	TryLater    int64                  `json:"tryLater"`
	DownloadUrl string                 `json:"downloadUrl"`
	Request     map[string]interface{} `json:"request"`
}
