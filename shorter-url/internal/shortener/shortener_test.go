package shortener

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"shorturl/internal/cache"
	"shorturl/internal/domain"
	"shorturl/internal/domain/domaintest"
	"shorturl/internal/idcache"
)

const longURL = "https://example.com/a?b=c&d=%20#e"

func newService(t *testing.T, store domain.LinkStore, r domain.BlockReserver) *Service {
	t.Helper()
	ids, err := idcache.New(r, 1000, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	urls, err := cache.NewLRU(100, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return New(store, ids, urls, "Short.example")
}

func TestLongURLValidation(t *testing.T) {
	s := newService(t, domaintest.NewStore(), domaintest.NewReserver())
	atLimit := "https://example.com/" + strings.Repeat("a", 2048-len("https://example.com/"))
	for _, raw := range []string{
		longURL,
		atLimit,
		"http://example.com",
		"HTTPS://EXAMPLE.com:8443/x",
		"http://user:pass@example.com/",
		"http://[2001:db8::1]/",
		"https://example.com/?next=http://short.example/",
		"https://notshort.example/",
		"https://sub.short.example/",
	} {
		if _, err := s.Create(t.Context(), raw, ""); err != nil {
			t.Errorf("Create(%q) = %v", raw, err)
		}
	}
	for _, raw := range []string{
		"",
		atLimit + "a",
		"example.com",
		"/path",
		"//example.com/",
		"ftp://example.com/",
		"javascript:alert(1)",
		"http:example.com",
		"http://",
		"http:///path",
		"http://:80/",
		"http://?q",
		" https://example.com/",
		"https://example.com/a b",
		"https://example.com/\r\nX: y",
		"https://example.com/é",
		"https://example.com/\x7f",
		"https://short.example/",
		"http://SHORT.example:9000/r?shortUrl=0000001",
		"http://short.example./",
		"http://user@short.example/",
	} {
		if _, err := s.Create(t.Context(), raw, ""); !errors.Is(err, ErrInvalidLongURL) {
			t.Errorf("Create(%q) = %v, want ErrInvalidLongURL", raw, err)
		}
	}
}

func TestCreateAlias(t *testing.T) {
	store, ids := domaintest.NewStore(), domaintest.NewReserver()
	s := newService(t, store, ids)
	for _, alias := range []string{"short", "toolong8", "my-link", "my link"} {
		if _, err := s.Create(t.Context(), longURL, alias); !errors.Is(err, ErrInvalidCustomURL) {
			t.Errorf("alias %q: %v, want ErrInvalidCustomURL", alias, err)
		}
	}
	if code, err := s.Create(t.Context(), longURL, "myLink1"); err != nil || code != "myLink1" {
		t.Fatalf("Create = %q, %v", code, err)
	}
	if _, err := s.Create(t.Context(), "https://example.com/other", "myLink1"); !errors.Is(err, ErrAliasTaken) {
		t.Errorf("second Create = %v, want ErrAliasTaken", err)
	}
	if store.GetCalls() != 0 || ids.ReserveCalls() != 0 {
		t.Error("creating an alias must not look it up or use an ID")
	}
	l, err := store.Get(t.Context(), "myLink1")
	if err != nil || l.LongURL != longURL || !l.IsCustom || l.CreatedAt.IsZero() || l.CreatedAt.Location() != time.UTC {
		t.Errorf("stored link = %+v, %v", l, err)
	}
	// The refused request must not have replaced the cached link.
	if got, err := s.Resolve(t.Context(), "myLink1"); err != nil || got != longURL {
		t.Errorf("Resolve = %q, %v", got, err)
	}
}

func TestCreateGeneratedSkipsTakenCodes(t *testing.T) {
	store := domaintest.NewStore()
	s := newService(t, store, domaintest.NewReserver())
	// The fake issues 1, 3, 5, ...
	if _, err := s.Create(t.Context(), "https://example.com/alias", "0000001"); err != nil {
		t.Fatal(err)
	}
	code, err := s.Create(t.Context(), longURL, "")
	if err != nil || code != "0000003" {
		t.Fatalf("Create = %q, %v; want 0000003", code, err)
	}
	if l, _ := store.Get(t.Context(), code); l.IsCustom {
		t.Error("generated link stored as custom")
	}
	if got, _ := s.Resolve(t.Context(), "0000001"); got != "https://example.com/alias" {
		t.Errorf("the alias now leads to %q", got)
	}
}

func TestCreateGivesUpAfterFiveCollisions(t *testing.T) {
	s := newService(t, domaintest.NewStore(), domaintest.NewReserver())
	for _, code := range []string{"0000001", "0000003", "0000005", "0000007", "0000009"} {
		if _, err := s.Create(t.Context(), longURL, code); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Create(t.Context(), longURL, ""); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Create = %v, want ErrUnavailable", err)
	}
	if code, err := s.Create(t.Context(), longURL, ""); err != nil || code != "000000B" {
		t.Fatalf("next Create = %q, %v; want 000000B", code, err)
	}
}

func TestCreateUnavailable(t *testing.T) {
	down := errors.New("down")
	store := domaintest.NewStore()
	store.SetError(down)
	s := newService(t, store, domaintest.NewReserver())
	for _, alias := range []string{"", "myLink1"} {
		if _, err := s.Create(t.Context(), longURL, alias); !errors.Is(err, ErrUnavailable) || !errors.Is(err, down) {
			t.Errorf("store down, alias %q: %v", alias, err)
		}
	}
	ids := domaintest.NewReserver()
	ids.SetError(down)
	s = newService(t, domaintest.NewStore(), ids)
	if _, err := s.Create(t.Context(), longURL, ""); !errors.Is(err, ErrUnavailable) || !errors.Is(err, down) {
		t.Errorf("tickets down: %v", err)
	}
}

func TestResolve(t *testing.T) {
	store := domaintest.NewStore()
	creator := newService(t, store, domaintest.NewReserver())
	other := newService(t, store, domaintest.NewReserver()) // another instance

	if _, err := other.Resolve(t.Context(), "bad"); !errors.Is(err, ErrNotFound) {
		t.Errorf("malformed code: %v", err)
	}
	if n := store.GetCalls(); n != 0 {
		t.Errorf("a malformed code caused %d reads", n)
	}
	if _, err := other.Resolve(t.Context(), "myLink1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown code: %v", err)
	}

	// "Not found" must not have been cached.
	if _, err := creator.Create(t.Context(), longURL, "myLink1"); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		if got, err := other.Resolve(t.Context(), "myLink1"); err != nil || got != longURL {
			t.Fatalf("Resolve = %q, %v", got, err)
		}
	}
	if n := store.GetCalls(); n != 2 { // one not found, one found
		t.Errorf("%d reads, want 2", n)
	}

	// Creating fills the cache, so a database outage does not matter.
	store.SetError(errors.New("down"))
	if got, err := creator.Resolve(t.Context(), "myLink1"); err != nil || got != longURL {
		t.Errorf("cached Resolve = %q, %v", got, err)
	}
	if _, err := creator.Resolve(t.Context(), "myLink2"); !errors.Is(err, ErrUnavailable) {
		t.Errorf("uncached Resolve = %v, want ErrUnavailable", err)
	}
}

// slowStore delays each Get, or fails when its context ends first.
type slowStore struct {
	*domaintest.Store
	delay time.Duration
}

func (s slowStore) Get(ctx context.Context, code string) (domain.Link, error) {
	select {
	case <-time.After(s.delay):
		return s.Store.Get(ctx, code)
	case <-ctx.Done():
		return domain.Link{}, ctx.Err()
	}
}

func TestConcurrentMissesShareOneRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := slowStore{domaintest.NewStore(), 2 * time.Second}
		if err := store.Create(t.Context(), domain.Link{ShortCode: "myLink1", LongURL: longURL}); err != nil {
			t.Fatal(err)
		}
		s := newService(t, store, domaintest.NewReserver())

		var wg sync.WaitGroup
		wg.Go(func() { // starts the read, then gives up
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			if _, err := s.Resolve(ctx, "myLink1"); !errors.Is(err, ErrUnavailable) {
				t.Errorf("cancelled caller got %v", err)
			}
		})
		synctest.Wait()
		for range 50 {
			wg.Go(func() {
				if got, err := s.Resolve(t.Context(), "myLink1"); err != nil || got != longURL {
					t.Errorf("Resolve = %q, %v", got, err)
				}
			})
		}
		wg.Wait()
		if n := store.GetCalls(); n != 1 {
			t.Errorf("%d reads, want 1", n)
		}
	})
}

func TestReadTimesOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newService(t, slowStore{domaintest.NewStore(), time.Minute}, domaintest.NewReserver())
		start := time.Now()
		if _, err := s.Resolve(t.Context(), "myLink1"); !errors.Is(err, ErrUnavailable) {
			t.Errorf("Resolve = %v, want ErrUnavailable", err)
		}
		if d := time.Since(start); d != 3*time.Second {
			t.Errorf("waited %v, want 3s", d)
		}
	})
}
