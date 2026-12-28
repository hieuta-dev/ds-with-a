// Package idcache hands out unique IDs from blocks reserved in advance, so that
// most new links need no ticket write.
package idcache

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"shorturl/internal/domain"
)

const reserveTimeout = 3 * time.Second

// IDSource issues unique IDs. Implementations are safe for concurrent use.
type IDSource interface {
	Next(ctx context.Context) (uint64, error)
}

// Cache is an in-memory IDSource on top of a domain.BlockReserver.
type Cache struct {
	reserver  domain.BlockReserver
	blockSize int
	log       *slog.Logger

	mu      sync.Mutex
	blocks  []domain.Block // unused IDs; a block is removed once empty
	left    int            // unused IDs in all blocks
	pending *reservation   // the running reservation, if any
}

// reservation is one call to Reserve. err may be read once done is closed.
type reservation struct {
	done chan struct{}
	err  error
}

// New returns a Cache that reserves blockSize IDs at a time.
func New(r domain.BlockReserver, blockSize int, log *slog.Logger) (*Cache, error) {
	if blockSize < 1 {
		return nil, errors.New("idcache: block size must be at least 1")
	}
	return &Cache{reserver: r, blockSize: blockSize, log: log}, nil
}

// Next returns an ID that has never been returned before. It waits only when no
// unused ID is held, and then until the running reservation or ctx ends.
func (c *Cache) Next(ctx context.Context) (uint64, error) {
	for {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		id, ok, pending := c.take()
		if ok {
			return id, nil
		}
		select {
		case <-pending.done:
			if pending.err != nil {
				return 0, pending.err
			}
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
}

// take removes one unused ID. When 20% of a block or less remains it makes sure
// a reservation is running; if there is no ID at all, that is the one to wait for.
func (c *Cache) take() (id uint64, ok bool, pending *reservation) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.left > 0 {
		b := &c.blocks[0]
		id, ok = b.First, true
		b.First += b.Step
		b.Count--
		c.left--
		if b.Count == 0 {
			c.blocks = c.blocks[1:]
		}
	}
	if c.left*5 <= c.blockSize && c.pending == nil {
		c.pending = &reservation{done: make(chan struct{})}
		go c.reserve(c.pending)
	}
	return id, ok, c.pending
}

// reserve has its own timeout rather than a caller's context, because the
// result serves every caller.
func (c *Cache) reserve(r *reservation) {
	ctx, cancel := context.WithTimeout(context.Background(), reserveTimeout)
	defer cancel()
	b, err := c.reserver.Reserve(ctx, c.blockSize)
	if err == nil && (b.First < 1 || b.Step < 1 || b.Count != c.blockSize) {
		err = fmt.Errorf("invalid block %+v", b)
	}
	if err != nil {
		r.err = fmt.Errorf("reserve IDs: %w", err)
		c.log.Warn("could not reserve IDs", "error", err)
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if err == nil {
		c.blocks = append(c.blocks, b)
		c.left += b.Count
	}
	c.pending = nil
	close(r.done)
}
