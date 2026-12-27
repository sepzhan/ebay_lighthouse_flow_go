package microvault

import (
	"context"
	"google.golang.org/grpc/status"
)

func (m *microVaultService) BatchSeal(ctx context.Context, req *BatchSealRequest) (*BatchSealResponse, error) {
	res := &BatchSealResponse{}
	res.Response = make([]*SealResponse, len(req.GetRequest()))
	for i, sreq := range req.GetRequest() {
		if sreq.KeyRef == "" {
			sreq.KeyRef = req.KeyRef
		}
		sres, err := m.Seal(ctx, sreq)
		if err != nil {
			return nil, m.getGrpcError(err, i+1)
		}
		res.Response[i] = sres
	}
	return res, nil
}

func (m *microVaultService) BatchUnseal(ctx context.Context, req *BatchUnsealRequest) (*BatchUnsealResponse, error) {
	res := &BatchUnsealResponse{}
	res.Response = make([]*UnsealResponse, len(req.GetRequest()))
	for i, usreq := range req.GetRequest() {
		usres, err := m.Unseal(ctx, usreq)
		if err != nil {
			return nil, m.getGrpcError(err, i+1)
		}
		res.Response[i] = usres
	}
	return res, nil
}

func (m *microVaultService) getGrpcError(err error, index int) error {
	if s, ok := status.FromError(err); ok {
		return status.Errorf(s.Code(), "error while processing item %d :%v", index, s.Message())
	}
	return err
}
