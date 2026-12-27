package cache

import (
	"errors"
	"google.golang.org/protobuf/proto"
	"sync"
	"time"
)

const (
	defaultCacheTtl = 5 * time.Minute
)

var (
	ErrEntryNotExist = errors.New("entry does not exist")
)

// Cache defines the caching component.
type Cache interface {
	Put(key string, value interface{})
	Get(key string) (interface{}, error)
	Peek(key string) (interface{}, bool, error)
	Remove(key string)
	setTtl(ttl time.Duration)
	setEvictFunction(evict EvictFunction)
}

// SecureCache defines a caching interface with the value is secured while in cache. Value is decrypted during Get operation.
type SecureCache interface {
	Put(key string, value interface{}) error
	Get(key string, val interface{}) error
	// Peek returns the cached data without evicting on expiry. It also returns the expiry state
	Peek(key string, val interface{}) (bool, error)
}

// SecurePbCache is similar to SecureCache, but works with protobuf messages.
type SecurePbCache interface {
	Put(key string, pb proto.Message) error
	Get(key string, pb proto.Message) error
	Peek(key string, pb proto.Message) (bool, error)
}

// LoaderFunc provides hook load the cache entries
type LoaderFunc func(string) (interface{}, error)

// ErrorFunc confirms if an error is expected or unexpected. if error is expected, cache get will return the error.
// for unexpected errors the previous cached entry will be returned, even if the entry is expired
type ErrorFunc func(error) bool

// EvictFunction hook to call when an entry in cache is removed or replaced
type EvictFunction func(value interface{})

// Option add options for cache creation.
type Option func(c interface{})

type entry struct {
	value  interface{}
	expiry time.Time
	lock   sync.RWMutex
}

// IsExpired specifies if the entry is past the expiry time
func (e *entry) IsExpired() bool {
	return e.expiry.Before(time.Now())
}

// IsValid specifies if the entry contains a valid Value
func (e *entry) IsValid() bool {
	return e.value != nil
}

type lockableEntry struct {
	entry
	lock sync.Mutex
}

// WithTtl sets the cache ttl
func WithTtl(ttl time.Duration) Option {
	return func(c interface{}) {
		if ch, ok := c.(Cache); ok {
			ch.setTtl(ttl)
		} else {
			panic("ttl not supported by the cache")
		}
	}
}

// WithEvictFunc sets the cache evict function
func WithEvictFunc(evict EvictFunction) Option {
	return func(c interface{}) {
		if ch, ok := c.(Cache); ok {
			ch.setEvictFunction(evict)
		} else {
			panic("evict function not supported by the cache")
		}
	}
}
