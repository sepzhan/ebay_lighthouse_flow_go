package microvault

import (
	"context"
	"github.corp.ebay.com/security-platform/microvault/pkg/util"
	pfsutil "github.corp.ebay.com/security-platform/pfsecapi/util"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (m *microVaultService) GetSecret(ctx context.Context, in *GetSecretRequest) (*GetSecretResponse, error) {
	resp := new(GetSecretResponse)
	// get the response from the secure cache if exists
	if err := m.sc.Get(in.GetPath(), resp); err == nil {
		return resp, nil
	}
	secRes, err := m.fidelius.GetSecret(in.GetPath())
	if err != nil {
		return nil, util.ServiceError(err)
	}
	if err := pfsutil.Convert(secRes, resp); err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	if err = m.sc.Put(in.GetPath(), resp); err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return resp, nil
}
