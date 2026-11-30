package ghctx

import (
	"sync"
	"time"
)

// ttlCache is a small TTL cache using the client's (injectable) clock --
// shared by the repo-inference cache (60s TTL) and the Search/Get result
// cache (client TTL). Errors are never stored: only successful results
// are cached, so a transient gh failure never sticks.
type ttlCache struct {
	mu         sync.Mutex
	ttl        time.Duration
	maxEntries int
	now        func() time.Time
	entry      map[string]cacheEntry
}

type cacheEntry struct {
	val any
	at  time.Time
}

func newTTLCache(ttl time.Duration, now func() time.Time) *ttlCache {
	return &ttlCache{ttl: ttl, now: now, entry: map[string]cacheEntry{}}
}

func newBoundedTTLCache(ttl time.Duration, maxEntries int, now func() time.Time) *ttlCache {
	return &ttlCache{ttl: ttl, maxEntries: maxEntries, now: now, entry: map[string]cacheEntry{}}
}

func (c *ttlCache) get(key string) (any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entry[key]
	if !ok {
		return nil, false
	}
	if c.now().Sub(e.at) > c.ttl {
		delete(c.entry, key)
		return nil, false
	}
	return e.val, true
}

func (c *ttlCache) set(key string, val any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if c.maxEntries > 0 {
		for k, e := range c.entry {
			if now.Sub(e.at) > c.ttl {
				delete(c.entry, k)
			}
		}
		if _, exists := c.entry[key]; !exists {
			for len(c.entry) >= c.maxEntries {
				var oldestKey string
				var oldestAt time.Time
				first := true
				for k, e := range c.entry {
					if first || e.at.Before(oldestAt) {
						oldestKey, oldestAt, first = k, e.at, false
					}
				}
				delete(c.entry, oldestKey)
			}
		}
	}
	c.entry[key] = cacheEntry{val: val, at: now}
}

func (c *ttlCache) len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entry)
}
