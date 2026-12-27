package cache

import (
	"context"
	"sync"
	"time"
)

/*
cache provides a simple time based cache. The expired entries are purged during the read or write operations. The Get
and Put operations on the cache are synchronized and can be used concurrently.
*/

// Cache carries the cached data. Cache must be constructed using the cache builder
type simpleCache struct {
	ctx      context.Context
	data     map[string]*entry
	lock     sync.RWMutex
	cacheTtl time.Duration
	// evict will be called when an entry is evicted from the cache
	evict EvictFunction
}

// NewSimpleCache creates a simple cache with options
func NewSimpleCache(options ...Option) Cache {
	sc := &simpleCache{
		data: make(map[string]*entry),
	}
	sc.cacheTtl = defaultCacheTtl
	for _, opt := range options {
		opt(sc)
	}
	return sc
}

func (c *simpleCache) setTtl(ttl time.Duration) {
	c.cacheTtl = ttl
}

func (c *simpleCache) setEvictFunction(evict EvictFunction) {
	c.evict = evict
}

// Put adds a entry to the cache
func (c *simpleCache) Put(key string, val interface{}) {
	c.lock.Lock()
	// check if the item already exist. If exist evict it first and then replace
	if entry, ok := c.data[key]; ok {
		if c.evict != nil {
			c.evict(entry.value)
		}
	}
	c.data[key] = &entry{
		value:  val,
		expiry: time.Now().Add(c.cacheTtl),
	}
	c.lock.Unlock()
}

// Get returns the cached entry if it is not expired.
func (c *simpleCache) Get(key string) (interface{}, error) {
	c.lock.RLock()
	if entry, ok := c.data[key]; !ok {
		c.lock.RUnlock()
		return nil, ErrEntryNotExist
	} else if entry.IsExpired() {
		c.lock.RUnlock()
		c.Remove(key)
		return nil, ErrEntryNotExist
	} else {
		c.lock.RUnlock()
		return entry.value, nil
	}
}

// Peek returns the cached entry without removing even if it is expired.
func (c *simpleCache) Peek(key string) (interface{}, bool, error) {
	c.lock.RLock()
	if entry, ok := c.data[key]; !ok {
		c.lock.RUnlock()
		return nil, false, ErrEntryNotExist
	} else {
		c.lock.RUnlock()
		return entry.value, entry.IsExpired(), nil
	}
}

func (c *simpleCache) Remove(key string) {
	c.lock.Lock()
	defer c.lock.Unlock()
	if entry, ok := c.data[key]; ok {
		if c.evict != nil {
			c.evict(entry.value)
		}
		delete(c.data, key)
	}
}
