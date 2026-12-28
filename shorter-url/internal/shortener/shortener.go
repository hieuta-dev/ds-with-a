// Package shortener holds the business rules for creating and resolving short
// links. It knows nothing about HTTP or AWS.
package shortener

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"golang.org/x/sync/singleflight"

	"shorturl/internal/base62"
	"shorturl/internal/cache"
	"shorturl/internal/domain"
	"shorturl/internal/idcache"
)

const (
	maxLongURL     = 2048
	createAttempts = 5
	readTimeout    = 3 * time.Second
)

// Errors returned by Service. Compare them with errors.Is.
var (
	ErrInvalidLongURL   = errors.New("invalid long URL")
	ErrInvalidCustomURL = errors.New("invalid custom URL")
	ErrAliasTaken       = errors.New("alias already taken")
	ErrNotFound         = errors.New("link not found")
	ErrUnavailable      = errors.New("temporarily unavailable") // wraps the cause
)

// Service creates and resolves links. It is safe for concurrent use.
type Service struct {
	store   domain.LinkStore
	ids     idcache.IDSource
	cache   cache.URLCache
	ownHost string
	reads   singleflight.Group
}

// New returns a Service. ownHost is the shortener's own hostname, without a
// port; links to it are refused because they could redirect in a loop.
func New(store domain.LinkStore, ids idcache.IDSource, urls cache.URLCache, ownHost string) *Service {
	return &Service{store: store, ids: ids, cache: urls, ownHost: normalizeHost(ownHost)}
}

// Create stores longURL and returns its short code. An empty customURL means
// that a code is generated.
func (s *Service) Create(ctx context.Context, longURL, customURL string) (code string, err error) {
	if !s.validLongURL(longURL) {
		return "", ErrInvalidLongURL
	}
	if customURL == "" {
		code, err = s.createGenerated(ctx, longURL)
	} else {
		code, err = customURL, s.createAlias(ctx, longURL, customURL)
	}
	if err != nil {
		return "", err
	}
	s.cache.Set(code, longURL)
	return code, nil
}

func (s *Service) createAlias(ctx context.Context, longURL, alias string) error {
	if !base62.Valid(alias) {
		return ErrInvalidCustomURL
	}
	err := s.store.Create(ctx, newLink(alias, longURL, true))
	switch {
	case errors.Is(err, domain.ErrCodeTaken):
		return ErrAliasTaken
	case err != nil:
		return fmt.Errorf("%w: create alias: %w", ErrUnavailable, err)
	}
	return nil
}

// createGenerated tries further IDs when a code is taken, because aliases share
// the same namespace.
func (s *Service) createGenerated(ctx context.Context, longURL string) (string, error) {
	for range createAttempts {
		id, err := s.ids.Next(ctx)
		if err != nil {
			return "", fmt.Errorf("%w: next ID: %w", ErrUnavailable, err)
		}
		code, err := base62.Encode(id)
		if err != nil {
			return "", fmt.Errorf("%w: %w", ErrUnavailable, err)
		}
		err = s.store.Create(ctx, newLink(code, longURL, false))
		if err == nil {
			return code, nil
		}
		if !errors.Is(err, domain.ErrCodeTaken) {
			return "", fmt.Errorf("%w: create link: %w", ErrUnavailable, err)
		}
	}
	return "", fmt.Errorf("%w: %d generated codes in a row were taken", ErrUnavailable, createAttempts)
}

func newLink(code, longURL string, custom bool) domain.Link {
	return domain.Link{ShortCode: code, LongURL: longURL, IsCustom: custom, CreatedAt: time.Now().UTC()}
}

// Resolve returns the long URL for code.
func (s *Service) Resolve(ctx context.Context, code string) (string, error) {
	if !base62.Valid(code) {
		return "", ErrNotFound
	}
	if longURL, ok := s.cache.Get(code); ok {
		return longURL, nil
	}
	// Concurrent misses share one read, which must outlive any single caller.
	read := s.reads.DoChan(code, func() (any, error) {
		return s.read(context.WithoutCancel(ctx), code)
	})
	select {
	case r := <-read:
		if r.Err != nil {
			return "", r.Err
		}
		return r.Val.(string), nil
	case <-ctx.Done():
		return "", fmt.Errorf("%w: get link: %w", ErrUnavailable, ctx.Err())
	}
}

func (s *Service) read(ctx context.Context, code string) (string, error) {
	// An earlier shared read may have finished since the caller's cache miss.
	if longURL, ok := s.cache.Get(code); ok {
		return longURL, nil
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	l, err := s.store.Get(ctx, code)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return "", ErrNotFound // never cached
	case err != nil:
		return "", fmt.Errorf("%w: get link: %w", ErrUnavailable, err)
	}
	s.cache.Set(code, l.LongURL)
	return l.LongURL, nil
}

// validLongURL applies the CreateRequest.longURL rules in openapi.yaml.
func (s *Service) validLongURL(raw string) bool {
	if len(raw) > maxLongURL {
		return false
	}
	for i := range len(raw) {
		if raw[i] < '!' || raw[i] > '~' {
			return false
		}
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	host := normalizeHost(u.Hostname())
	return host != "" && host != s.ownHost
}

// normalizeHost makes equal hostnames compare equal; "example.com." with the
// root dot is the same host as "example.com".
func normalizeHost(h string) string {
	return strings.TrimSuffix(strings.ToLower(h), ".")
}
