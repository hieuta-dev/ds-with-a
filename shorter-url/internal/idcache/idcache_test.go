package idcache

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"shorturl/internal/domain"
	"shorturl/internal/domain/domaintest"
)

func newCache(t *testing.T, r domain.BlockReserver, blockSize int) *Cache {
	t.Helper()
	c, err := New(r, blockSize, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func mustNext(t *testing.T, c *Cache) uint64 {
	t.Helper()
	id, err := c.Next(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// slowReserver delays each call, or fails when its context ends first.
type slowReserver struct {
	*domaintest.Reserver
	delay time.Duration
}

func (r slowReserver) Reserve(ctx context.Context, count int) (domain.Block, error) {
	select {
	case <-time.After(r.delay):
		return r.Reserver.Reserve(ctx, count)
	case <-ctx.Done():
		return domain.Block{}, ctx.Err()
	}
}

func TestConcurrentCallersGetDistinctIDs(t *testing.T) {
	r := domaintest.NewReserver()
	c := newCache(t, r, 1000)
	var mu sync.Mutex
	seen := make(map[uint64]bool)
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			for range 100 {
				id, err := c.Next(t.Context())
				if err != nil {
					t.Error(err)
					return
				}
				mu.Lock()
				if seen[id] {
					t.Errorf("ID %d issued twice", id)
				}
				seen[id] = true
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if len(seen) != 5000 {
		t.Errorf("got %d IDs, want 5000", len(seen))
	}
	if n := r.ReserveCalls(); n > 6 {
		t.Errorf("%d reservations, want at most 6", n)
	}
}

func TestReservesNextBlockAtTwentyPercent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := domaintest.NewReserver()
		c := newCache(t, r, 10)
		for range 7 {
			mustNext(t, c)
		}
		synctest.Wait()
		if n := r.ReserveCalls(); n != 1 {
			t.Fatalf("%d reservations with 3 of 10 IDs left, want 1", n)
		}
		mustNext(t, c)
		synctest.Wait()
		if n := r.ReserveCalls(); n != 2 {
			t.Fatalf("%d reservations with 2 of 10 IDs left, want 2", n)
		}
	})
}

func TestBlockSizeOne(t *testing.T) {
	c := newCache(t, domaintest.NewReserver(), 1)
	for want := uint64(1); want < 20; want += 2 {
		if got := mustNext(t, c); got != want {
			t.Fatalf("Next = %d, want %d", got, want)
		}
	}
}

func TestBackgroundFailureKeepsHeldIDsAndRecovers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := domaintest.NewReserver()
		c := newCache(t, r, 10)
		mustNext(t, c)
		down := errors.New("down")
		r.SetError(down)
		for range 9 {
			mustNext(t, c)
			synctest.Wait()
		}
		if _, err := c.Next(t.Context()); !errors.Is(err, down) {
			t.Fatalf("Next on an empty cache = %v, want %v", err, down)
		}
		r.SetError(nil)
		if got := mustNext(t, c); got != 21 {
			t.Fatalf("Next after recovery = %d, want 21", got)
		}
	})
}

func TestCancelledCallerDoesNotStopReservation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := slowReserver{domaintest.NewReserver(), 2 * time.Second}
		c := newCache(t, r, 10)
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()

		var wg sync.WaitGroup
		wg.Go(func() { // starts the reservation
			if _, err := c.Next(ctx); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("cancelled caller got %v", err)
			}
		})
		synctest.Wait()
		for range 5 {
			wg.Go(func() {
				if _, err := c.Next(t.Context()); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if n := r.ReserveCalls(); n != 1 {
			t.Errorf("%d reservations, want 1", n)
		}
	})
}

func TestReservationTimesOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newCache(t, slowReserver{domaintest.NewReserver(), time.Minute}, 10)
		start := time.Now()
		if _, err := c.Next(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("Next = %v, want a timeout", err)
		}
		if d := time.Since(start); d != 3*time.Second {
			t.Errorf("waited %v, want 3s", d)
		}
	})
}

func TestNewRejectsBadBlockSize(t *testing.T) {
	if _, err := New(domaintest.NewReserver(), 0, slog.New(slog.DiscardHandler)); err == nil {
		t.Error("New accepted block size 0")
	}
}
