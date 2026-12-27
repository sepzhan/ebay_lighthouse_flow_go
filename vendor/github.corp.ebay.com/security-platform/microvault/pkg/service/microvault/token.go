package microvault

import (
	"context"
	"github.corp.ebay.com/security-platform/pfsecapi/trustfabric"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"strings"
)

func (m *microVaultService) GetToken(_ context.Context, in *GetTokenRequest) (*GetTokenResponse, error) {
	var (
		token string
		err   error
	)
	scopes := strings.TrimSpace(in.GetScopes())
	if len(scopes) > 0 {
		token, err = m.trustfabric.GetTokenWithScopes(scopes)
	} else {
		token, err = m.trustfabric.GetTokenWithoutBearer()
	}
	if err != nil {
		return nil, status.Error(codes.Unavailable, err.Error())
	}
	resp := &GetTokenResponse{Token: token}
	return resp, nil
}

func (m *microVaultService) ValidateToken(_ context.Context, in *ValidateTokenRequest) (*ValidateTokenResponse, error) {
	var (
		err   error
		sesP  *trustfabric.SessionPrincipal
		servP *trustfabric.ServicePrincipal
	)
	if in.ServiceToken == "" {
		return nil, status.Error(codes.InvalidArgument, "service token must be provided")
	}
	if in.SessionToken != "" {
		sesP, servP, err = m.sessionValidator.Validate(in.SessionToken, in.ServiceToken, in.ClientIp)
	} else {
		servP, err = m.serviceValidator.Validate(in.ServiceToken, in.ClientIp)
	}
	resp := &ValidateTokenResponse{}
	if err == nil {
		resp.Valid = true
		resp.ServicePrincipal = new(ServicePrincipal)
		resp.SessionPrincipal = new(SessionPrincipal)
		resp.ServicePrincipal.CopyFrom(servP)
		resp.SessionPrincipal.CopyFrom(sesP)
	} else {
		resp.Valid = false
		resp.Error = err.Error()
	}
	return resp, nil
}
