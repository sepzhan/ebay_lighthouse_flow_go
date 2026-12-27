package cache

import (
	"errors"
	"github.corp.ebay.com/security-platform/microvault/pkg/rand"
	"github.corp.ebay.com/security-platform/microvault/pkg/util"
	"sync"
)

// sealedObject holds the data to be protected as a byte array.
type sealedObject struct {
	value     []byte
	r1        []byte
	r2        []byte
	destroyed bool
	l         sync.RWMutex
}

// NewSealedObject creates a new SealedObject
func NewSealedObject(value []byte) *sealedObject {
	s := sealedObject{}
	l := len(value)
	s.value = make([]byte, l)
	s.r1 = rand.NewBytes(l)
	s.r2 = rand.NewBytes(l)
	for i := 0; i < l; i++ {
		s.value[i] = value[i] ^ s.r1[i] ^ s.r2[i]
	}
	return &s
}

//Unseal unscrambles the protected byte array and returns a copy of the unscrambled data. The caller of this method should
// wipe the returned byte array once the data is used.
func (s *sealedObject) Unseal() ([]byte, error) {
	s.l.RLock()
	defer s.l.RUnlock()
	if s.destroyed {
		return nil, errors.New("object destroyed")
	}
	r := make([]byte, len(s.value))
	for i := 0; i < len(s.value); i++ {
		r[i] = s.value[i] ^ s.r1[i] ^ s.r2[i]
	}
	return r, nil
}

// Destroy clears the sensitive data which is held in the sealedObject
func (s *sealedObject) Destroy() {
	s.l.Lock()
	defer s.l.Unlock()
	if s.value != nil {
		util.Wipe(s.value)
		s.value = nil
	}
	if s.r1 != nil {
		util.Wipe(s.r1)
		s.r1 = nil
	}
	if s.r2 != nil {
		util.Wipe(s.r2)
		s.r2 = nil
	}
	s.destroyed = true
}
