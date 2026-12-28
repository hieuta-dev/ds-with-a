package domaintest

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"shorturl/internal/domain"
)

const suiteTimeout = 30 * time.Second

func suiteContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), suiteTimeout)
	t.Cleanup(cancel)
	return ctx
}

// RunLinkStore checks the domain.LinkStore contract. open returns an empty store.
func RunLinkStore(t *testing.T, open func(t *testing.T) domain.LinkStore) {
	link := func(code string) domain.Link {
		return domain.Link{
			ShortCode: code,
			LongURL:   "https://example.com/a%20b?x=1&y=%C3%A9#frag",
			CreatedAt: time.Date(2026, 1, 2, 3, 4, 5, 123456789, time.UTC),
		}
	}

	t.Run("CreateThenGet", func(t *testing.T) {
		ctx, s := suiteContext(t), open(t)
		for _, custom := range []bool{false, true} {
			want := link(map[bool]string{false: "0000001", true: "myLink1"}[custom])
			want.IsCustom = custom
			if err := s.Create(ctx, want); err != nil {
				t.Fatalf("Create: %v", err)
			}
			assertLink(ctx, t, s, want)
		}
	})

	t.Run("SecondCreateChangesNothing", func(t *testing.T) {
		ctx, s := suiteContext(t), open(t)
		first := link("myLink1")
		if err := s.Create(ctx, first); err != nil {
			t.Fatalf("Create: %v", err)
		}
		second := domain.Link{
			ShortCode: "myLink1",
			LongURL:   "https://other.example/",
			IsCustom:  true,
			CreatedAt: first.CreatedAt.Add(time.Hour),
		}
		if err := s.Create(ctx, second); !errors.Is(err, domain.ErrCodeTaken) {
			t.Fatalf("second Create: got %v, want ErrCodeTaken", err)
		}
		assertLink(ctx, t, s, first)
	})

	t.Run("MissingCode", func(t *testing.T) {
		ctx, s := suiteContext(t), open(t)
		if _, err := s.Get(ctx, "missing"); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("Get: got %v, want ErrNotFound", err)
		}
	})

	t.Run("CodesAreCaseSensitive", func(t *testing.T) {
		ctx, s := suiteContext(t), open(t)
		lower, upper := link("abcdefg"), link("ABCDEFG")
		upper.LongURL = "https://upper.example/"
		for _, l := range []domain.Link{lower, upper} {
			if err := s.Create(ctx, l); err != nil {
				t.Fatalf("Create %s: %v", l.ShortCode, err)
			}
		}
		assertLink(ctx, t, s, lower)
		assertLink(ctx, t, s, upper)
	})

	t.Run("ConcurrentCreatesOfOneCode", func(t *testing.T) {
		ctx, s := suiteContext(t), open(t)
		const n = 50
		links := make([]domain.Link, n)
		errs := make([]error, n)
		var wg sync.WaitGroup
		for i := range n {
			links[i] = link("popular")
			links[i].LongURL = fmt.Sprintf("https://example.com/%d", i)
			wg.Go(func() { errs[i] = s.Create(ctx, links[i]) })
		}
		wg.Wait()

		winner := -1
		for i, err := range errs {
			switch {
			case err == nil && winner >= 0:
				t.Fatalf("creates %d and %d both succeeded", winner, i)
			case err == nil:
				winner = i
			case !errors.Is(err, domain.ErrCodeTaken):
				t.Errorf("create %d: got %v, want ErrCodeTaken", i, err)
			}
		}
		if winner < 0 {
			t.Fatal("no create succeeded")
		}
		assertLink(ctx, t, s, links[winner])
	})
}

func assertLink(ctx context.Context, t *testing.T, s domain.LinkStore, want domain.Link) {
	t.Helper()
	got, err := s.Get(ctx, want.ShortCode)
	if err != nil {
		t.Fatalf("Get %s: %v", want.ShortCode, err)
	}
	if !got.CreatedAt.Equal(want.CreatedAt) || got.CreatedAt.Location() != time.UTC {
		t.Errorf("CreatedAt: got %v, want %v in UTC", got.CreatedAt, want.CreatedAt)
	}
	got.CreatedAt, want.CreatedAt = time.Time{}, time.Time{}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// RunBlockReserver checks the domain.BlockReserver contract. open returns a
// reserver that has issued nothing.
func RunBlockReserver(t *testing.T, open func(t *testing.T) domain.BlockReserver) {
	t.Run("BlockShape", func(t *testing.T) {
		ctx, r := suiteContext(t), open(t)
		for _, count := range []int{1, 2, 1000} {
			b, err := r.Reserve(ctx, count)
			if err != nil {
				t.Fatalf("Reserve(%d): %v", count, err)
			}
			if b.Count != count || b.First < 1 || b.Step < 1 {
				t.Errorf("Reserve(%d) = %+v", count, b)
			}
		}
	})

	t.Run("ConcurrentBlocksNeverOverlap", func(t *testing.T) {
		ctx, r := suiteContext(t), open(t)
		sizes := []int{1, 2, 7, 100, 1000}
		const n = 50
		blocks := make([]domain.Block, n)
		errs := make([]error, n)
		var wg sync.WaitGroup
		for i := range n {
			wg.Go(func() { blocks[i], errs[i] = r.Reserve(ctx, sizes[i%len(sizes)]) })
		}
		wg.Wait()

		owner := make(map[uint64]int)
		for i, b := range blocks {
			if errs[i] != nil {
				t.Fatalf("Reserve %d: %v", i, errs[i])
			}
			if want := sizes[i%len(sizes)]; b.Count != want {
				t.Fatalf("Reserve %d: got Count %d, want %d", i, b.Count, want)
			}
			for k := range b.Count {
				id := b.First + uint64(k)*b.Step
				if other, ok := owner[id]; ok {
					t.Fatalf("ID %d is in both %+v and %+v", id, blocks[other], b)
				}
				owner[id] = i
			}
		}
	})

	t.Run("CountBelowOneFails", func(t *testing.T) {
		ctx, r := suiteContext(t), open(t)
		for _, count := range []int{0, -1} {
			if b, err := r.Reserve(ctx, count); err == nil {
				t.Errorf("Reserve(%d) = %+v, want an error", count, b)
			}
		}
	})
}
