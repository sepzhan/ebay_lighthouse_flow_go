package microvault

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"github.corp.ebay.com/security-platform/microvault/pkg/util"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"hash"
	"strings"
)

const (
	SHA1   = "sha1"
	SHA256 = "sha256"
	SHA384 = "sha384"
	SHA512 = "sha512"
)

func (m *microVaultService) Sign(ctx context.Context, req *SignRequest) (*SignResponse, error) {
	key, err := m.findKmsKey(ctx, req.KeyRef)
	if err != nil {
		return nil, err
	}
	if err = validateSignInput(key, req); err != nil {
		return nil, err
	}
	switch key.Type {
	case KeyType_SYMMETRIC:
		return symmetricSign(req, key)
	default:
		return nil, status.Error(codes.Unimplemented, "Signing for key type "+key.Type.String()+" is not supported")
	}
}

func (m *microVaultService) Verify(ctx context.Context, req *VerifyRequest) (*VerifyResponse, error) {
	key, err := m.findKmsKey(ctx, req.KeyId)
	if err != nil {
		return nil, err
	}
	if err = validateVerifyInput(key, req); err != nil {
		return nil, err
	}
	switch key.Type {
	case KeyType_SYMMETRIC:
		return symmetricVerify(req, key)
	default:
		return nil, status.Error(codes.Unimplemented, "Verify signature for key type "+key.Type.String()+" is not supported")
	}
}

func symmetricSign(req *SignRequest, key *KmsKey) (*SignResponse, error) {
	material, err := base64.StdEncoding.DecodeString(key.Material)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	defer util.Wipe(material)
	h, err := hashFunc(key.Digest)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	mac := hmac.New(h, material)
	mac.Write(req.Data)
	macBytes := mac.Sum(nil)
	signResponse := new(SignResponse)
	signResponse.Signature = macBytes
	signResponse.KeyId = key.Id
	return signResponse, nil
}

func symmetricVerify(req *VerifyRequest, key *KmsKey) (*VerifyResponse, error) {
	material, err := base64.StdEncoding.DecodeString(key.Material)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	defer util.Wipe(material)
	h, err := hashFunc(key.Digest)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	mac := hmac.New(h, material)
	mac.Write(req.Data)
	expectedMAC := mac.Sum(nil)
	valid := hmac.Equal(req.Signature, expectedMAC)
	verifyResponse := new(VerifyResponse)
	verifyResponse.Valid = valid
	return verifyResponse, nil
}

func hashFunc(digest string) (func() hash.Hash, error) {
	var h func() hash.Hash
	switch strings.ToLower(digest) {
	case SHA1:
		h = sha1.New
	case SHA256:
		h = sha256.New
	case SHA384:
		h = sha512.New384
	case SHA512:
		h = sha512.New
	default:
		return nil, status.Error(codes.Unimplemented, "Invalid key digest "+digest+" for hmac")
	}
	return h, nil
}
