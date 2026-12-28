// Package domaintest provides in-memory fakes of the domain interfaces, and
// test suites that every implementation of them must pass.
package domaintest

import (
	"context"
	"fmt"
	"sync"

	"shorturl/internal/domain"
)

var (
	_ domain.LinkStore     = (*Store)(nil)
	_ domain.BlockReserver = (*Reserver)(nil)
)

// Store is an in-memory domain.LinkStore.
type Store struct {
	mu       sync.Mutex
	links    map[string]domain.Link
	err      error
	getCalls int
}

func NewStore() *Store {
	return &Store{links: make(map[string]domain.Link)}
}

// SetError makes every call fail with err until SetError(nil).
func (s *Store) SetError(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.err = err
}

// GetCalls returns how often Get was called, including failed calls.
func (s *Store) GetCalls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getCalls
}

func (s *Store) Create(ctx context.Context, l domain.Link) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, ok := s.links[l.ShortCode]; ok {
		return domain.ErrCodeTaken
	}
	l.CreatedAt = l.CreatedAt.Round(0).UTC() // as after a database round trip
	s.links[l.ShortCode] = l
	return nil
}

func (s *Store) Get(ctx context.Context, code string) (domain.Link, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.getCalls++
	if s.err != nil {
		return domain.Link{}, s.err
	}
	if err := ctx.Err(); err != nil {
		return domain.Link{}, err
	}
	l, ok := s.links[code]
	if !ok {
		return domain.Link{}, domain.ErrNotFound
	}
	return l, nil
}

// Reserver is an in-memory domain.BlockReserver. It issues 1, 3, 5, ... so that
// code assuming consecutive IDs fails early.
type Reserver struct {
	mu           sync.Mutex
	next         uint64
	err          error
	reserveCalls int
}

func NewReserver() *Reserver {
	return &Reserver{next: 1}
}

// SetError makes every call fail with err until SetError(nil).
func (r *Reserver) SetError(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.err = err
}

// ReserveCalls returns how often Reserve was called, including failed calls.
func (r *Reserver) ReserveCalls() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reserveCalls
}

func (r *Reserver) Reserve(ctx context.Context, count int) (domain.Block, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reserveCalls++
	if r.err != nil {
		return domain.Block{}, r.err
	}
	if err := ctx.Err(); err != nil {
		return domain.Block{}, err
	}
	if count < 1 {
		return domain.Block{}, fmt.Errorf("domaintest: count must be at least 1, got %d", count)
	}
	b := domain.Block{First: r.next, Step: 2, Count: count}
	r.next += 2 * uint64(count)
	return b, nil
}
