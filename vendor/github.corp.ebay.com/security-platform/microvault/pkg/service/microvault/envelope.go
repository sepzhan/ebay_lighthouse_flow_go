package microvault

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	EnvelopeMarshallingVersion = 4
)

type envelope struct {
	marshallingVersion int32
	envelopeType       EnvelopeType
	keyIdLen           int32
	keyId              []byte
	ivLen              int32
	iv                 []byte
	digestLen          int32
	digest             []byte
	contentLen         int32
	content            []byte
}

func newEnvelope(envType EnvelopeType) *envelope {
	env := new(envelope)
	env.marshallingVersion = EnvelopeMarshallingVersion
	env.envelopeType = envType
	return env
}

func (e *envelope) setKeyId(keyId []byte) {
	e.keyId = keyId
	e.keyIdLen = int32(len(keyId))
}
func (e *envelope) setContent(content []byte) {
	e.content = content
	e.contentLen = int32(len(content))
}
func (e *envelope) setDigest(digest []byte) {
	e.digest = digest
	e.digestLen = int32(len(digest))
}
func (e *envelope) setIv(iv []byte) {
	e.iv = iv
	e.ivLen = int32(len(iv))
}

func (m *microVaultService) Seal(ctx context.Context, req *SealRequest) (*SealResponse, error) {
	key, err := m.findKmsKey(ctx, req.KeyRef)
	if err != nil {
		return nil, err
	}
	if err = validateSealInput(key, req); err != nil {
		return nil, err
	}
	sealRes := new(SealResponse)
	switch req.EnvelopeType {
	case EnvelopeType_ENCRYPT_ONLY:
		encReq := new(EncryptRequest)
		encReq.Data = req.Data
		encReq.KeyRef = req.KeyRef
		encRes, err := m.Encrypt(ctx, encReq)
		if err != nil {
			return nil, err
		}
		env := newEnvelope(EnvelopeType_ENCRYPT_ONLY)
		env.setKeyId([]byte(encRes.KeyId))
		env.setIv(encRes.Iv)
		env.setContent(encRes.Data)
		if sealRes.Envelope, err = packBase64(env); err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
		return sealRes, nil
	case EnvelopeType_SIGN_ONLY, EnvelopeType_SIGN_AND_EMBED:
		env := newEnvelope(req.EnvelopeType)
		env.setKeyId([]byte(key.Id))
		env.setContent(req.Data)
		hashData, err := packForHashing(env)
		if err != nil {
			return nil, err
		}
		signReq := new(SignRequest)
		signReq.KeyRef = req.KeyRef
		signReq.Data = hashData
		signRes, err := m.Sign(ctx, signReq)
		if err != nil {
			return nil, err
		}
		env.setDigest(signRes.Signature)
		if sealRes.Envelope, err = packBase64(env); err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
		return sealRes, nil
	default:
		return nil, status.Errorf(codes.Unimplemented, "envelope type %v is not implemented", req.EnvelopeType.String())
	}
}
func (m *microVaultService) Unseal(ctx context.Context, req *UnsealRequest) (*UnsealResponse, error) {
	env, err := unpackBase64(req.Envelope)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	if err = validateUnsealInput(req); err != nil {
		return nil, err
	}
	switch env.envelopeType {
	case EnvelopeType_ENCRYPT_ONLY:
		decReq := new(DecryptRequest)
		decReq.Data = env.content
		decReq.Iv = env.iv
		decReq.KeyId = string(env.keyId)
		decRes, err := m.Decrypt(ctx, decReq)
		if err != nil {
			return nil, err
		}
		unsealRes := new(UnsealResponse)
		unsealRes.Data = decRes.Data
		return unsealRes, nil

	case EnvelopeType_SIGN_ONLY:
		if len(req.Contents) == 0 {
			return nil, status.Error(codes.InvalidArgument, "Content should be specified in the request for a Sign only envelope")
		}
		env.setContent(req.Contents)
		hashData, err := packForHashing(env)
		if err != nil {
			return nil, err
		}
		verifyReq := new(VerifyRequest)
		verifyReq.KeyId = string(env.keyId)
		verifyReq.Data = hashData
		verifyReq.Signature = env.digest
		response, err := m.Verify(ctx, verifyReq)
		if err != nil {
			return nil, err
		}
		unsealRes := new(UnsealResponse)
		if !response.Valid {
			return nil, status.Error(codes.Internal, "Signature verification failed for sign only envelope")
		}
		unsealRes.Data = env.content
		return unsealRes, nil

	case EnvelopeType_SIGN_AND_EMBED:
		hashData, err := packForHashing(env)
		if err != nil {
			return nil, err
		}
		verifyReq := new(VerifyRequest)
		verifyReq.KeyId = string(env.keyId)
		verifyReq.Data = hashData
		verifyReq.Signature = env.digest
		response, err := m.Verify(ctx, verifyReq)
		if err != nil {
			return nil, err
		}
		unsealRes := new(UnsealResponse)
		if !response.Valid {
			return nil, status.Error(codes.Internal, "Signature verification failed for sign only envelope")
		}
		unsealRes.Data = env.content
		return unsealRes, nil
	}
	return nil, status.Error(codes.Unimplemented, "method unseal not implemented")

}

func packBase64(env *envelope) (string, error) {
	if data, err := pack(env); err == nil {
		return base64.StdEncoding.EncodeToString(data), nil
	} else {
		return "", err
	}
}

func pack(env *envelope) (data []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	buf := new(bytes.Buffer)
	BinaryWrite := func(data interface{}) {
		if writeErr := binary.Write(buf, binary.BigEndian, data); writeErr != nil {
			panic(writeErr)
		}
	}
	// write common segments
	BinaryWrite(env.marshallingVersion) // Marshalling version
	BinaryWrite(env.envelopeType)       // Envelope type
	BinaryWrite(env.keyIdLen)           // KeyId length
	BinaryWrite(env.keyId)              // KeyId

	switch env.envelopeType {
	case EnvelopeType_ENCRYPT_ONLY:
		BinaryWrite(env.ivLen)      // IV length
		BinaryWrite(env.iv)         // IV
		BinaryWrite(env.contentLen) // Content Length
		BinaryWrite(env.content)    // Content
	case EnvelopeType_SIGN_ONLY:
		BinaryWrite(env.digestLen) // Digest length
		BinaryWrite(env.digest)    // Digest
	case EnvelopeType_SIGN_AND_EMBED:
		BinaryWrite(env.digestLen)  // Digest length
		BinaryWrite(env.digest)     // Digest
		BinaryWrite(env.contentLen) // Content Length
		BinaryWrite(env.content)    // Content
	default:
		return nil, errors.New("unknown envelope type: " + env.envelopeType.String())
	}
	return buf.Bytes(), nil
}

func unpackBase64(data string) (*envelope, error) {
	if d, err := base64.StdEncoding.DecodeString(data); err == nil {
		return unpack(d)
	} else {
		return nil, err
	}
}

func unpack(data []byte) (env *envelope, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	buf := bytes.NewBuffer(data)
	BinaryRead := func(data interface{}) {
		if readErr := binary.Read(buf, binary.BigEndian, data); readErr != nil {
			panic(readErr)
		}
	}
	ValidateSegmentLength := func(len int32, segName string) {
		if int(len) > buf.Len() {
			panic("corrupted envelope: invalid segment length for " + segName)
		}
	}
	env = new(envelope)
	// read common segments
	BinaryRead(&env.marshallingVersion) // Marshalling version
	BinaryRead(&env.envelopeType)       // Envelope type
	BinaryRead(&env.keyIdLen)           // KeyId length
	ValidateSegmentLength(env.keyIdLen, "KeyId Length")
	env.keyId = make([]byte, env.keyIdLen)
	BinaryRead(env.keyId) // KeyId

	switch env.envelopeType {
	case EnvelopeType_ENCRYPT_ONLY:
		BinaryRead(&env.ivLen) // IV length
		ValidateSegmentLength(env.ivLen, "IV Length")
		env.iv = make([]byte, env.ivLen)
		BinaryRead(env.iv)          // IV
		BinaryRead(&env.contentLen) // Content Length
		ValidateSegmentLength(env.contentLen, "Content Length")
		env.content = make([]byte, env.contentLen)
		BinaryRead(env.content) // Content
	case EnvelopeType_SIGN_ONLY:
		BinaryRead(&env.digestLen) // Digest length
		ValidateSegmentLength(env.digestLen, "Digest Length")
		env.digest = make([]byte, env.digestLen)
		BinaryRead(env.digest) // Digest
	case EnvelopeType_SIGN_AND_EMBED:
		BinaryRead(&env.digestLen) // Digest length
		ValidateSegmentLength(env.digestLen, "Digest Length")
		env.digest = make([]byte, env.digestLen)
		BinaryRead(env.digest)      // Digest
		BinaryRead(&env.contentLen) // Content Length
		ValidateSegmentLength(env.contentLen, "Content Length")
		env.content = make([]byte, env.contentLen)
		BinaryRead(env.content) // Content
	default:
		return nil, errors.New("unknown envelope type: " + env.envelopeType.String())
	}
	return env, nil
}

// Marshalling Version + Envelope Type + Key Id length + Key Id + Content length + Content
func packForHashing(env *envelope) (data []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	buf := new(bytes.Buffer)
	BinaryWrite := func(data interface{}) {
		if writeErr := binary.Write(buf, binary.BigEndian, data); writeErr != nil {
			panic(writeErr)
		}
	}
	BinaryWrite(env.marshallingVersion)
	BinaryWrite(env.envelopeType)
	BinaryWrite(env.keyIdLen)
	BinaryWrite(env.keyId)
	BinaryWrite(env.contentLen)
	BinaryWrite(env.content)
	return buf.Bytes(), nil
}
