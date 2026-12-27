package microvault

import (
	"errors"
	"github.corp.ebay.com/security-platform/microvault/pkg/util"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"strings"
	"time"
)

func validateEncryptInput(key *KmsKey, req *EncryptRequest) (err error) {
	var errStrings []string
	errStrings = append(errStrings, validateEncryptRequest(req)...)
	encryptOk := canEncryptAndDecrypt(key.Usages)
	if !encryptOk {
		errStrings = append(errStrings, "Key Usage does not permit encrypt operation")
	}
	if err := checkInvalidOrExpired(key.Expiry); err != nil {
		errStrings = append(errStrings, err.Error())
	}
	if errStrings != nil {
		return status.Error(codes.InvalidArgument, strings.Join(errStrings, "\n"))
	}

	if key.Type != KeyType_SYMMETRIC {
		return status.Error(codes.Unimplemented, "asymmetric crypto is not implemented")
	}
	switch strings.ToLower(key.Padding) {
	case NoPadding, Pkcs7Padding:
		break
	default:
		return status.Error(codes.Unimplemented, "padding "+key.Padding+" is not supported")
	}
	switch strings.ToLower(key.Mode) {
	default:
		return status.Error(codes.Unimplemented, "mode "+key.Mode+" is not supported")
	case GCM, CBC:
		break
	}
	if strings.EqualFold(key.Algorithm, AES) && strings.EqualFold(key.Mode, GCM) {
		if key.AuthTagLen != 0 && key.AuthTagLen != 16 {
			return status.Error(codes.Unimplemented, "aes gcm with auth tag len "+string(key.AuthTagLen)+" is not supported")
		}
	}
	return err
}

func validateDecryptInput(key *KmsKey, req *DecryptRequest) (err error) {
	var errStrings []string
	errStrings = append(errStrings, validateDecryptRequest(req)...)
	decryptOk := canEncryptAndDecrypt(key.Usages)
	if !decryptOk {
		errStrings = append(errStrings, "Key Usage does not permit decrypt operation")
	}
	if errStrings != nil {
		return status.Error(codes.InvalidArgument, strings.Join(errStrings, "\n"))
	}
	if key.Type != KeyType_SYMMETRIC {
		return status.Error(codes.Unimplemented, "asymmetric crypto is not implemented")
	}
	return err
}

func validateSignInput(key *KmsKey, req *SignRequest) (err error) {
	var errStrings []string
	errStrings = append(errStrings, validateSignRequest(req)...)
	signOk := canSignAndVerify(key.Usages)
	if !signOk {
		errStrings = append(errStrings, "Key Usage does not permit sign operation")
	}
	if len(strings.TrimSpace(key.Digest)) == 0 {
		errStrings = append(errStrings, "Digest is empty")
	}
	if err := checkInvalidOrExpired(key.Expiry); err != nil {
		errStrings = append(errStrings, err.Error())
	}
	if errStrings != nil {
		return status.Error(codes.InvalidArgument, strings.Join(errStrings, "\n"))
	}
	if key.Type != KeyType_SYMMETRIC {
		return status.Error(codes.Unimplemented, "asymmetric sign is not implemented")
	}
	return err
}

func validateVerifyInput(key *KmsKey, req *VerifyRequest) (err error) {
	var errStrings []string
	errStrings = append(errStrings, validateVerifyRequest(req)...)
	verifyOk := canSignAndVerify(key.Usages)
	if !verifyOk {
		errStrings = append(errStrings, "Key Usage does not permit verify operation")
	}
	if len(strings.TrimSpace(key.Digest)) == 0 {
		errStrings = append(errStrings, "Digest is empty")
	}
	if errStrings != nil {
		return status.Error(codes.InvalidArgument, strings.Join(errStrings, "\n"))
	}
	return nil
}

func validateSealInput(key *KmsKey, req *SealRequest) (err error) {
	var errStrings []string
	if len(req.Data) == 0 {
		errStrings = append(errStrings, "Data bytes to seal is null or empty")
	}
	if len(req.KeyRef) == 0 {
		errStrings = append(errStrings, "Key ref of the key for seal is null or empty")
	}
	if errStrings != nil {
		return status.Error(codes.InvalidArgument, strings.Join(errStrings, "\n"))
	}
	if key.Type != KeyType_SYMMETRIC {
		return status.Error(codes.Unimplemented, "Asymmetric seal is not implemented")
	}
	return err
}

func validateUnsealInput(req *UnsealRequest) (err error) {
	if len(req.Envelope) == 0 {
		return status.Error(codes.InvalidArgument, "Envelope bytes to unseal is null or empty")
	}
	return err
}

func validateKmsKey(key *KmsKey) (err []string) {
	var errStrings []string
	if len(key.Id) == 0 {
		errStrings = append(errStrings, "Key Id is null or empty")
	}
	if len(key.Algorithm) == 0 {
		errStrings = append(errStrings, "Key Algorithm is null or empty")
	}
	if key.Size == 0 {
		errStrings = append(errStrings, "Key Size is null or empty")
	}
	if key.Type == KeyType_SYMMETRIC && key.Material == "" {
		errStrings = append(errStrings, "Key Material is null or empty for a symmetric key")
	}
	return errStrings
}

func validateEncryptRequest(req *EncryptRequest) (err []string) {
	var errStrings []string
	if len(req.Data) == 0 {
		errStrings = append(errStrings, "Data bytes to encrypt is null or empty")
	}
	if len(req.KeyRef) == 0 {
		errStrings = append(errStrings, "Key ref of the key for encryption is null or empty")
	}
	return errStrings
}

func validateDecryptRequest(req *DecryptRequest) (err []string) {
	var errStrings []string
	if len(req.Data) == 0 {
		errStrings = append(errStrings, "Data bytes to encrypt is null or empty")
	}
	if len(req.KeyId) == 0 {
		errStrings = append(errStrings, "Key id of the key for encryption is null or empty")
	}
	if len(req.Iv) == 0 {
		errStrings = append(errStrings, "Iv bytes is null or empty")
	}
	return errStrings
}

func validateSignRequest(req *SignRequest) (err []string) {
	var errStrings []string
	if len(req.Data) == 0 {
		errStrings = append(errStrings, "Data bytes to sign is null or empty")
	}
	if len(req.KeyRef) == 0 {
		errStrings = append(errStrings, "Key ref of the key for sign is null or empty")
	}
	return errStrings
}

func validateVerifyRequest(req *VerifyRequest) (err []string) {
	var errStrings []string
	if len(req.Data) == 0 {
		errStrings = append(errStrings, "Data bytes to verify is null or empty")
	}
	if len(req.Signature) == 0 {
		errStrings = append(errStrings, "Signature to verify is null or empty")
	}
	return errStrings
}

func canSignAndVerify(usages []KeyUsage) bool {
	for _, usage := range usages {
		if usage == KeyUsage_ALL || usage == KeyUsage_SIGN {
			return true
		}
	}
	return false
}

func canEncryptAndDecrypt(usages []KeyUsage) bool {
	for _, usage := range usages {
		if usage == KeyUsage_ALL || usage == KeyUsage_ENCRYPT {
			return true
		}
	}
	return false
}

func checkInvalidOrExpired(expiryDate string) error {
	if expiryDate == "" {
		return errors.New("expiry date is invalid")
	}
	if expiry, err := util.ParseDateTime(expiryDate); err == nil {
		if expiry.Before(time.Now()) {
			return errors.New("key is expired")
		}
		return nil
	}
	return errors.New("error parsing key expiry datetime")
}
