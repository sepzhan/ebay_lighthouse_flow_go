package microvault

import (
	"context"
	"fmt"
	"github.corp.ebay.com/security-platform/microvault/pkg/util"
	"github.corp.ebay.com/security-platform/pfsecapi/protego"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"net/url"
)

const (
	//the GeneralNameTag constants are defined in https://tools.ietf.org/html/rfc3280#page-33
	GeneralNameTagDNSName   = 2
	GeneralNameTagIPAddress = 7
	GeneralNameTagURI       = 6
)

func (m *microVaultService) GetCert(ctx context.Context, in *GetCertRequest) (*GetCertResponse, error) {
	//check the cache first
	if getCertResp, err := m.certc.Get(certReqCacheKey(in)); err == nil {
		_, ok := getCertResp.(*GetCertResponse)
		if ok {
			return getCertResp.(*GetCertResponse), nil
		}
	}

	getCertReq := &protego.GetCertRequest{OnlyLeaf: in.OnlyLeaf, IncludeKey: in.IncludeKey, SkipValidation: in.SkipValidation}
	parsed, err := url.Parse(in.GetIdOrURL())
	//if the url is not valid, we will treat it as CertID
	if err != nil || parsed.Scheme == "" {
		getCertReq.CertID = in.IdOrURL
	} else {
		getCertReq.CertURL = in.IdOrURL
	}

	certResp, err := m.protego.GetCert(getCertReq)
	if err != nil {
		return nil, util.ServiceError(err)
	}
	if certResp == nil || certResp.LeafCert == nil || certResp.CertMaterial == "" {
		return nil, status.Error(codes.Internal, fmt.Sprintf("failed to getCert from protego by param %+v, the response is empty", *getCertReq))
	}
	var sans []*SAN
	for _, dnsName := range certResp.LeafCert.DNSNames {
		sans = append(sans, &SAN{GeneralNameTag: GeneralNameTagDNSName, Value: dnsName})
	}
	for _, ipAddr := range certResp.LeafCert.IPAddresses {
		sans = append(sans, &SAN{GeneralNameTag: GeneralNameTagIPAddress, Value: ipAddr.String()})
	}
	for _, uri := range certResp.LeafCert.URIs {
		sans = append(sans, &SAN{GeneralNameTag: GeneralNameTagURI, Value: uri.String()})
	}
	getCertResp := &GetCertResponse{
		Cert: &Cert{
			Id:           certResp.CertID,
			Serial:       certResp.LeafCert.SerialNumber.String(),
			SubjectKeyId: certResp.LeafCert.SubjectKeyId,
			Subject:      certResp.LeafCert.Subject.String(),
			Sans:         sans,
			CertMaterial: certResp.CertMaterial,
			KeyMaterial:  certResp.KeyMaterial,
		},
	}
	m.certc.Put(certReqCacheKey(in), getCertResp)
	return getCertResp, nil
}

func certReqCacheKey(in *GetCertRequest) string {
	return fmt.Sprintf("%s-%t-key-%t", in.IdOrURL, in.OnlyLeaf, in.IncludeKey)
}
