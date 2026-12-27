package cache

import (
	"bytes"
	"encoding/gob"
	"errors"
	"github.corp.ebay.com/security-platform/microvault/pkg/util"
	"google.golang.org/protobuf/proto"
)

type secureCache struct {
	c Cache
}

// NewLoadingSecureCache creates a new Secure Loading Cache with the provided options
func NewLoadingSecureCache(loader LoaderFunc, options ...Option) SecureCache {
	s := secureCache{}
	op := append(options, WithEvictFunc(evict))
	s.c = NewLoadingCache(s.wrap(loader), op...)
	return &s
}

// NewSimpleSecureCache creates a new Secure Simple Cache with the provided options
func NewSimpleSecureCache(options ...Option) SecureCache {
	s := secureCache{}
	op := append(options, WithEvictFunc(evict))
	s.c = NewSimpleCache(op...)
	return &s
}

// Put stores the provided object to the secure cache.
func (s *secureCache) Put(key string, val interface{}) (err error) {
	var so *sealedObject
	if so, err = s.encode(val); err == nil {
		s.c.Put(key, so)
	}
	return err
}

// Get returns the data held in the secure cache.
func (s *secureCache) Get(key string, val interface{}) error {
	value, err := s.c.Get(key)
	if err != nil {
		return err
	}
	so := value.(*sealedObject)
	so.l.RLock()
	defer so.l.RUnlock()
	if !so.destroyed {
		b, err := so.Unseal()
		if err != nil {
			return err
		}
		defer util.Wipe(b)
		buf := bytes.NewReader(b)
		dec := gob.NewDecoder(buf)
		err = dec.Decode(val)
		if err != nil {
			return err
		}
		return nil
	}
	return ErrEntryNotExist
}

// Peek returns the data held in the secure cache.
func (s *secureCache) Peek(key string, val interface{}) (bool, error) {
	value, expired, err := s.c.Peek(key)
	if err != nil {
		return false, err
	}
	so := value.(*sealedObject)
	so.l.RLock()
	defer so.l.RUnlock()
	if !so.destroyed {
		b, err := so.Unseal()
		if err != nil {
			return expired, err
		}
		defer util.Wipe(b)
		buf := bytes.NewReader(b)
		dec := gob.NewDecoder(buf)
		err = dec.Decode(val)
		if err != nil {
			return expired, err
		}
		return expired, nil
	}
	return false, ErrEntryNotExist
}

func evict(val interface{}) {
	if so, ok := val.(*sealedObject); ok {
		so.Destroy()
	}
}

func (s *secureCache) encode(val interface{}) (*sealedObject, error) {
	var buf bytes.Buffer
	enc := gob.NewEncoder(&buf)
	err := enc.Encode(val)
	if err != nil {
		return nil, err
	}
	return NewSealedObject(buf.Bytes()), nil
}

func (s *secureCache) wrap(loader LoaderFunc) LoaderFunc {
	return func(key string) (interface{}, error) {
		if val, err := loader(key); err == nil {
			return s.encode(val)
		} else {
			return nil, err
		}
	}
}

// SecurePbCache provides a secured cache for the Protobuf messages. The cached entries are scrambled in memory and
// wiped safely when the entries are evicted from the cache.
type securePbCache struct {
	c Cache
}

// NewSimpleSecurePbCache creates a new Secure Simple protobuf Cache with the provided options
func NewSimpleSecurePbCache(options ...Option) SecurePbCache {
	s := securePbCache{}
	op := append(options, WithEvictFunc(evict))
	s.c = NewSimpleCache(op...)
	return &s
}

// NewLoadingSecurePbCache creates a new Secure Loading protobuf Cache with the provided options
func NewLoadingSecurePbCache(loader LoaderFunc, options ...Option) SecurePbCache {
	s := securePbCache{}
	op := append(options, WithEvictFunc(evict))
	s.c = NewLoadingCache(s.wrap(loader), op...)
	return &s
}

// Get returns the data held in the secure cache. The data is written to the provided protobuf message pb.
func (s *securePbCache) Get(key string, pb proto.Message) error {
	val, err := s.c.Get(key)
	if err != nil {
		return err
	}
	so := val.(*sealedObject)
	so.l.RLock()
	defer so.l.RUnlock()
	if !so.destroyed {
		b, err := so.Unseal()
		if err != nil {
			return err
		}
		err = proto.Unmarshal(b, pb)
		if err != nil {
			return err
		}
		util.Wipe(b)
		return nil
	}
	return ErrEntryNotExist
}

// Peek returns the data held in the secure cache. The data is written to the provided protobuf message pb.
// Expired data will not be evicted
func (s *securePbCache) Peek(key string, pb proto.Message) (bool, error) {
	val, expired, err := s.c.Peek(key)
	if err != nil {
		return expired, err
	}
	so := val.(*sealedObject)
	so.l.RLock()
	defer so.l.RUnlock()
	if !so.destroyed {
		b, err := so.Unseal()
		if err != nil {
			return expired, err
		}
		err = proto.Unmarshal(b, pb)
		if err != nil {
			return expired, err
		}
		util.Wipe(b)
		return expired, nil
	}
	return false, ErrEntryNotExist
}

// Put stores the provided protobuf message to the secure cache.
func (s *securePbCache) Put(key string, pb proto.Message) (err error) {
	var b []byte
	if b, err = proto.Marshal(pb); err == nil {
		s.c.Put(key, NewSealedObject(b))
	}
	return err
}

func (s *securePbCache) wrap(loader LoaderFunc) LoaderFunc {
	return func(key string) (interface{}, error) {
		if val, err := loader(key); err == nil {
			m, ok := val.(proto.Message)
			if !ok {
				return nil, errors.New("invalid protobuf message loaded")
			}
			b, err := proto.Marshal(m)
			if err != nil {
				return nil, err
			}
			return NewSealedObject(b), nil
		} else {
			return nil, err
		}
	}
}
