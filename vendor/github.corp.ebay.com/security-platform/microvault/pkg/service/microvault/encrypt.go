package microvault

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"github.corp.ebay.com/security-platform/microvault/pkg/rand"
	"github.corp.ebay.com/security-platform/microvault/pkg/util"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"strings"
)

const (
	AesBlockSize = 16
	GCM          = "gcm"
	AES          = "aes"
	CBC          = "cbc"
	Pkcs7Padding = "pkcs7padding"
	NoPadding    = "nopadding"
)

func (m *microVaultService) Encrypt(ctx context.Context, req *EncryptRequest) (*EncryptResponse, error) {
	key, err := m.findKmsKey(ctx, req.KeyRef)
	if err != nil {
		return nil, err
	}
	if err = validateEncryptInput(key, req); err != nil {
		return nil, err
	}
	switch strings.ToLower(key.Algorithm) {
	case AES:
		return aesEncrypt(req, key)
	}
	return nil, status.Errorf(codes.Unimplemented, "encryption using %v not implemented", key.Algorithm)
}

func (m *microVaultService) Decrypt(ctx context.Context, req *DecryptRequest) (*DecryptResponse, error) {
	key, err := m.findKmsKey(ctx, req.KeyId)
	if err != nil {
		return nil, err
	}
	if err = validateDecryptInput(key, req); err != nil {
		return nil, err
	}
	switch strings.ToLower(key.Algorithm) {
	case AES:
		return aesDecrypt(req, key)
	}
	return nil, status.Errorf(codes.Unimplemented, "decryption using %v not implemented", key.Algorithm)
}

func aesEncrypt(req *EncryptRequest, key *KmsKey) (*EncryptResponse, error) {
	material, err := base64.StdEncoding.DecodeString(key.Material)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	defer util.Wipe(material)
	block, err := aes.NewCipher(material)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	res := new(EncryptResponse)
	res.KeyId = key.Id
	switch strings.ToLower(key.Mode) {
	case CBC:
		res.Iv = getIV(req.Iv, AesBlockSize)
		enc := cipher.NewCBCEncrypter(block, res.Iv)
		data := getPaddedData(key.Padding, req.Data, AesBlockSize)
		res.Data = make([]byte, len(data))
		enc.CryptBlocks(res.Data, data)
	case GCM:
		res.Iv = getIV(req.Iv, AesBlockSize)
		enc, err := cipher.NewGCMWithNonceSize(block, len(res.Iv))
		if err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
		data := getPaddedData(key.Padding, req.Data, AesBlockSize)
		res.Data = enc.Seal(nil, res.Iv, data, req.Aad)
	default:
		return nil, status.Errorf(codes.Unimplemented, "encryption using %v not implemented", key.Mode)
	}
	return res, nil
}

func aesDecrypt(req *DecryptRequest, key *KmsKey) (*DecryptResponse, error) {
	material, err := base64.StdEncoding.DecodeString(key.Material)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	defer util.Wipe(material)
	block, err := aes.NewCipher(material)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	res := new(DecryptResponse)
	switch strings.ToLower(key.Mode) {
	case CBC:
		dec := cipher.NewCBCDecrypter(block, req.Iv)
		data := make([]byte, len(req.Data))
		dec.CryptBlocks(data, req.Data)
		res.Data = getUnPaddedData(key.Padding, data)
	case GCM:
		dec, err := cipher.NewGCMWithNonceSize(block, len(req.Iv))
		if err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
		if data, err := dec.Open(nil, req.Iv, req.Data, req.Aad); err != nil {
			return nil, status.Error(codes.InvalidArgument, err.Error())
		} else {
			res.Data = getUnPaddedData(key.Padding, data)
		}
	default:
		return nil, status.Errorf(codes.Unimplemented, "decryption using %v not implemented", key.Mode)
	}
	return res, nil
}

func getPaddedData(padding string, data []byte, blockSize int) []byte {
	switch strings.ToLower(padding) {
	case Pkcs7Padding:
		return PKCS7Pad(data, blockSize)
	}
	return data
}

func getUnPaddedData(padding string, data []byte) []byte {
	switch strings.ToLower(padding) {
	case Pkcs7Padding:
		return PKCS7UnPad(data)
	}
	return data
}

func getIV(iv []byte, len int) []byte {
	if iv != nil {
		return iv
	}
	return rand.NewBytes(len)
}

func PKCS7Pad(input []byte, blockSize int) []byte {
	padding := blockSize - len(input)%blockSize
	pad := bytes.Repeat([]byte{byte(padding)}, padding)
	return append(input, pad...)
}

func PKCS7UnPad(input []byte) []byte {
	length := len(input)
	pad := int(input[length-1])
	return input[:(length - pad)]
}
