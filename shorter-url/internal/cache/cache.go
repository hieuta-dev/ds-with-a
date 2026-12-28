// Package cache keeps popular links in memory.
//
// Each server instance has its own cache, which is safe only because links never
// change. Editing or deleting links would need a way to invalidate entries.
package cache

import (
	"errors"
	"time"

	lru "github.com/hashicorp/golang-lru/v2"
)

// URLCache maps short codes to long URLs. It never holds "not found": an alias
// created on another instance must work at once. Implementations are safe for
// concurrent use.
type URLCache interface {
	Get(code string) (longURL string, ok bool)
	Set(code, longURL string)
}

// LRU is an in-memory URLCache that drops the least recently used entry when
// full, and any entry older than its TTL.
type LRU struct {
	entries *lru.Cache[string, entry]
	ttl     time.Duration
}

type entry struct {
	longURL string
	expires time.Time
}

// NewLRU returns a cache for at most size links.
func NewLRU(size int, ttl time.Duration) (*LRU, error) {
	if ttl <= 0 {
		return nil, errors.New("cache: TTL must be greater than 0")
	}
	entries, err := lru.New[string, entry](size)
	if err != nil {
		return nil, err
	}
	return &LRU{entries: entries, ttl: ttl}, nil
}

// Get leaves an expired entry in place: the caller's next Set replaces it, and
// otherwise it ages out of the LRU.
func (c *LRU) Get(code string) (string, bool) {
	e, ok := c.entries.Get(code)
	if !ok || !time.Now().Before(e.expires) {
		return "", false
	}
	return e.longURL, true
}

func (c *LRU) Set(code, longURL string) {
	c.entries.Add(code, entry{longURL: longURL, expires: time.Now().Add(c.ttl)})
}
