// Package domain holds the types and interfaces shared by the backend and the
// database code. It is specified in specs/contracts/interfaces.md; change that
// file first.
package domain

import (
	"context"
	"errors"
	"time"
)

var (
	ErrCodeTaken = errors.New("short code already exists")
	ErrNotFound  = errors.New("short code not found")
)

// Link is one short code and its destination. Links never change once created.
type Link struct {
	ShortCode string
	LongURL   string
	IsCustom  bool
	CreatedAt time.Time // UTC
}

// LinkStore stores links. Implementations are safe for concurrent use.
type LinkStore interface {
	// Create saves l, or returns ErrCodeTaken and changes nothing if
	// l.ShortCode exists. The check and the write are one atomic step.
	Create(ctx context.Context, l Link) error

	// Get returns the link for code, or ErrNotFound. It sees every Create
	// that has already returned, on any instance.
	Get(ctx context.Context, code string) (Link, error)
}

// Block is a set of reserved IDs: First, First+Step, ..., Count values in all.
type Block struct {
	First uint64 // at least 1
	Step  uint64 // at least 1; may differ from 1
	Count int    // equal to the count requested
}

// BlockReserver hands out IDs. Implementations are safe for concurrent use.
type BlockReserver interface {
	// Reserve returns count IDs that no other call, on any instance, has
	// received or will receive. A count below 1 is an error. Unused IDs are
	// lost, so gaps are normal and blocks need not arrive in order.
	Reserve(ctx context.Context, count int) (Block, error)
}
