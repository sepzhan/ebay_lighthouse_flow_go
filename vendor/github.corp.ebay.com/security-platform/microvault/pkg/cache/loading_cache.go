package cache

import (
	"github.corp.ebay.com/security-platform/microvault/pkg/config"
	"sync"
	"time"
)

/*
Loading Cache provides improved local caching capabilities specifically focused on availability than accuracy
Loading Cache provides the following capabilities
 1. Load the item into the cache automatically if the item does not exist
 2. Have multiple layers of locks (global and at item level) to allow concurrent access. Global locks are used
    for short duration and item level locks are used for costly operations like loading the item.
 3. Synchronize loading of items from the remote source at item level so that only one thread is loading
    the item from remote, while others wait for it to finish
 4. Return expired item to the caller if it exists, when the remote loading has any issues. This ensures availability
    of expired cached items even when the remote source is inaccessible.
*/
type loadingCache struct {
	load          LoaderFunc
	evict         EvictFunction
	expectedError ErrorFunc
	cfg           *config.Config
	data          map[string]*lockableEntry
	lock          sync.RWMutex
	cacheTtl      time.Duration
}

func (lc *loadingCache) setTtl(ttl time.Duration) {
	lc.cacheTtl = ttl
}

func (lc *loadingCache) setEvictFunction(evict EvictFunction) {
	lc.evict = evict
}

// NewLoadingCache create a new loading cache with the provided options.
func NewLoadingCache(loader LoaderFunc, options ...Option) Cache {
	lc := &loadingCache{
		load: loader,
		data: make(map[string]*lockableEntry),
	}
	lc.cacheTtl = defaultCacheTtl
	lc.expectedError = func(err error) bool {
		return false
	}
	for _, opt := range options {
		opt(lc)
	}
	return lc
}

// WithErrorFunction sets the cache loader response error function
func WithErrorFunction(err ErrorFunc) Option {
	return func(c interface{}) {
		if ch, ok := c.(*loadingCache); ok {
			ch.expectedError = err
		} else {
			panic("error function not supported by the cache")
		}
	}
}

func (lc *loadingCache) Put(key string, val interface{}) {
	lc.lock.Lock()
	ent, cached := lc.data[key]
	if !cached {
		ent = &lockableEntry{}
		lc.data[key] = ent
	}
	lc.lock.Unlock()
	ent.lock.Lock()
	defer ent.lock.Unlock()
	if cached {
		if ent.IsValid() && lc.evict != nil {
			lc.evict(ent.value)
		}
	}
	ent.value = val
	ent.expiry = time.Now().Add(lc.cacheTtl)
}

func (lc *loadingCache) Remove(key string) {
	lc.lock.Lock()
	ent, exist := lc.data[key]
	if exist {
		delete(lc.data, key)
	}
	lc.lock.Unlock()
	// lock the entry and evict it
	if exist {
		ent.lock.Lock()
		defer ent.lock.Unlock()
		if ent.IsValid() && lc.evict != nil {
			lc.evict(ent.value)
		}
		ent.value = nil
	}
}

func (lc *loadingCache) loadOrRefresh(key string) (*lockableEntry, error) {
	// get the global cache lock
	lc.lock.Lock()
	// check the cache for the existing entry. if not exist create one
	ent, cached := lc.data[key]
	if !cached {
		ent = &lockableEntry{}
		lc.data[key] = ent
	}
	// release the global lock
	lc.lock.Unlock()

	// acquire the cache entry lock
	ent.lock.Lock()
	defer ent.lock.Unlock()

	// if the entry is valid (other thread might have updated) return it
	if ent.IsValid() && !ent.IsExpired() {
		return ent, nil
	}

	// try loading the new Value
	val, err := lc.load(key)

	// load fails and old entry is invalid
	if err != nil && (lc.expectedError(err) || !ent.IsValid()) {
		return nil, err
	}

	// if load is success update the new Value
	// else use the old Value until next refresh
	if err == nil {
		// evict the old Value if it exists
		if ent.value != nil && lc.evict != nil {
			lc.evict(ent.value)
		}
		ent.value = val
	}
	ent.expiry = time.Now().Add(lc.cacheTtl)
	return ent, nil
}

func (lc *loadingCache) Get(key string) (interface{}, error) {
	lc.lock.RLock()
	var err error
	ent, exist := lc.data[key]
	lc.lock.RUnlock()
	if !exist || !ent.IsValid() || ent.IsExpired() {
		if ent, err = lc.loadOrRefresh(key); err != nil {
			return nil, err
		}
	}
	return ent.value, nil
}

func (lc *loadingCache) Peek(key string) (interface{}, bool, error) {
	lc.lock.RLock()
	ent, exist := lc.data[key]
	lc.lock.RUnlock()
	if exist {
		return ent.value, ent.IsExpired(), nil
	}
	return nil, false, ErrEntryNotExist
}
