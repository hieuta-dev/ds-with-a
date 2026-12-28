package domaintest

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"shorturl/internal/domain"
)

// RunLinkStore checks a domain.LinkStore. open returns an empty instance.
func RunLinkStore(t *testing.T, open func(t *testing.T) domain.LinkStore) {
	link := func(code, longURL string) domain.Link {
		return domain.Link{
			ShortCode: code,
			LongURL:   longURL,
			IsCustom:  true,
			CreatedAt: time.Date(2026, 1, 2, 3, 4, 5, 123456789, time.UTC),
		}
	}
	mustGet := func(t *testing.T, s domain.LinkStore, want domain.Link) {
		t.Helper()
		got, err := s.Get(t.Context(), want.ShortCode)
		if err != nil {
			t.Fatalf("Get(%q): %v", want.ShortCode, err)
		}
		if got.ShortCode != want.ShortCode || got.LongURL != want.LongURL ||
			got.IsCustom != want.IsCustom || !got.CreatedAt.Equal(want.CreatedAt) {
			t.Fatalf("Get(%q) = %+v, want %+v", want.ShortCode, got, want)
		}
	}

	t.Run("create then get", func(t *testing.T) {
		s := open(t)
		custom := link("myLink1", "https://example.com/a?b=c&d=%20#e")
		generated := link("0000001", "https://example.com/")
		generated.IsCustom = false
		for _, l := range []domain.Link{custom, generated} {
			if err := s.Create(t.Context(), l); err != nil {
				t.Fatal(err)
			}
			mustGet(t, s, l)
		}
	})

	t.Run("second create is refused", func(t *testing.T) {
		s := open(t)
		first := link("myLink1", "https://example.com/first")
		if err := s.Create(t.Context(), first); err != nil {
			t.Fatal(err)
		}
		err := s.Create(t.Context(), link("myLink1", "https://example.com/second"))
		if !errors.Is(err, domain.ErrCodeTaken) {
			t.Fatalf("second Create = %v, want ErrCodeTaken", err)
		}
		mustGet(t, s, first)
	})

	t.Run("missing code", func(t *testing.T) {
		if _, err := open(t).Get(t.Context(), "missing"); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("Get = %v, want ErrNotFound", err)
		}
	})

	t.Run("codes are case-sensitive", func(t *testing.T) {
		s := open(t)
		lower, upper := link("abcdefg", "https://example.com/lower"), link("ABCDEFG", "https://example.com/upper")
		for _, l := range []domain.Link{lower, upper} {
			if err := s.Create(t.Context(), l); err != nil {
				t.Fatal(err)
			}
		}
		mustGet(t, s, lower)
		mustGet(t, s, upper)
	})

	t.Run("concurrent creates have one winner", func(t *testing.T) {
		s := open(t)
		var wins atomic.Int32
		var wg sync.WaitGroup
		for range 50 {
			wg.Go(func() {
				switch err := s.Create(t.Context(), link("myLink1", "https://example.com/")); {
				case err == nil:
					wins.Add(1)
				case !errors.Is(err, domain.ErrCodeTaken):
					t.Errorf("Create = %v, want nil or ErrCodeTaken", err)
				}
			})
		}
		wg.Wait()
		if got := wins.Load(); got != 1 {
			t.Fatalf("%d creates succeeded, want 1", got)
		}
	})
}

// RunBlockReserver checks a domain.BlockReserver. open returns an empty instance.
func RunBlockReserver(t *testing.T, open func(t *testing.T) domain.BlockReserver) {
	t.Run("concurrent blocks never overlap", func(t *testing.T) {
		r := open(t)
		var mu sync.Mutex
		seen := make(map[uint64]bool)
		var wg sync.WaitGroup
		for i := range 40 {
			count := []int{1, 2, 7, 100}[i%4]
			wg.Go(func() {
				b, err := r.Reserve(t.Context(), count)
				if err != nil {
					t.Errorf("Reserve(%d): %v", count, err)
					return
				}
				if b.Count != count || b.First < 1 || b.Step < 1 {
					t.Errorf("Reserve(%d) = %+v", count, b)
					return
				}
				mu.Lock()
				defer mu.Unlock()
				for n := range uint64(b.Count) {
					id := b.First + n*b.Step
					if seen[id] {
						t.Errorf("ID %d issued twice", id)
					}
					seen[id] = true
				}
			})
		}
		wg.Wait()
	})

	t.Run("count below 1 fails", func(t *testing.T) {
		r := open(t)
		for _, count := range []int{0, -1} {
			if b, err := r.Reserve(t.Context(), count); err == nil {
				t.Errorf("Reserve(%d) = %+v, want an error", count, b)
			}
		}
	})
}
