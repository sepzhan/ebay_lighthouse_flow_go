package microvault

import (
	"context"
	"github.corp.ebay.com/security-platform/microvault/pkg/util"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"strings"
)

const (
	VersionsKey = "/versions/"
)

func (m *microVaultService) GetKeyInfo(ctx context.Context, req *GetKeyInfoRequest) (*GetKeyInfoResponse, error) {
	// If result is cached before, Get from cache
	if cresp, err := m.c.Get(req.GetKeyRef()); err == nil {
		return cresp.(*GetKeyInfoResponse), nil
	}
	key, err := m.patronus.GetKey(req.GetKeyRef())
	if err != nil {
		return nil, util.ServiceError(err)
	}
	resp := new(GetKeyInfoResponse)
	resp.Key = new(KmsKey)
	resp.Key.CopyFromGetResponse(key)
	// add the result to cache. we can lookup the key by id, path, and path+version
	m.c.Put(req.GetKeyRef(), resp)
	if req.GetKeyRef() != resp.Key.Id {
		m.c.Put(resp.Key.Id, resp)
	}
	m.c.Put(resp.Key.Path+VersionsKey+string(resp.Key.Version), resp)

	return resp, err
}

func (m *microVaultService) ExportKey(ctx context.Context, req *ExportKeyRequest) (*ExportKeyResponse, error) {
	resp := new(ExportKeyResponse)
	// get the response from the secure cache if exists
	if err := m.sc.Get(req.GetKeyRef(), resp); err == nil {
		return resp, nil
	}
	key, err := m.patronus.ExportKey(req.GetKeyRef())
	if err != nil {
		return nil, util.ServiceError(err)
	}
	resp.Key = new(KmsKey)
	resp.Key.CopyFromExportResponse(key)
	// add the result to cache. we can lookup the key by id, path, and path+version
	_ = m.sc.Put(req.GetKeyRef(), resp)
	if req.GetKeyRef() != resp.Key.Id {
		_ = m.sc.Put(resp.Key.Id, resp)
	}
	_ = m.sc.Put(resp.Key.Path+VersionsKey+string(resp.Key.Version), resp)
	return resp, err
}

func (m *microVaultService) findKmsKey(ctx context.Context, keyRef string) (*KmsKey, error) {
	keyReq := new(ExportKeyRequest)
	keyReq.KeyRef = keyRef
	if keyRes, err := m.ExportKey(ctx, keyReq); err != nil {
		return nil, err
	} else {
		// Validating the returned kmskey
		errs := validateKmsKey(keyRes.Key)
		if errs != nil {
			return nil, status.Error(codes.Internal, strings.Join(errs, "\n"))
		}
		return keyRes.Key, nil
	}
}
