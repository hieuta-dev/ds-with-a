package domaintest

import (
	"errors"
	"testing"

	"shorturl/internal/domain"
)

func TestStore(t *testing.T) {
	RunLinkStore(t, func(*testing.T) domain.LinkStore { return NewStore() })
}

func TestReserver(t *testing.T) {
	RunBlockReserver(t, func(*testing.T) domain.BlockReserver { return NewReserver() })
}

func TestStoreSetErrorAndGetCalls(t *testing.T) {
	ctx, s, boom := t.Context(), NewStore(), errors.New("boom")
	s.SetError(boom)
	if err := s.Create(ctx, domain.Link{ShortCode: "abcdefg"}); !errors.Is(err, boom) {
		t.Errorf("Create: got %v, want %v", err, boom)
	}
	if _, err := s.Get(ctx, "abcdefg"); !errors.Is(err, boom) {
		t.Errorf("Get: got %v, want %v", err, boom)
	}
	s.SetError(nil)
	if _, err := s.Get(ctx, "abcdefg"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Get after a failed Create: got %v, want ErrNotFound", err)
	}
	if got := s.GetCalls(); got != 2 {
		t.Errorf("GetCalls = %d, want 2", got)
	}
}

func TestReserverSetErrorAndReserveCalls(t *testing.T) {
	ctx, r, boom := t.Context(), NewReserver(), errors.New("boom")
	r.SetError(boom)
	if _, err := r.Reserve(ctx, 10); !errors.Is(err, boom) {
		t.Errorf("Reserve: got %v, want %v", err, boom)
	}
	r.SetError(nil)
	b, err := r.Reserve(ctx, 10)
	if want := (domain.Block{First: 1, Step: 2, Count: 10}); err != nil || b != want {
		t.Errorf("Reserve = %+v, %v; want %+v", b, err, want)
	}
	if got := r.ReserveCalls(); got != 2 {
		t.Errorf("ReserveCalls = %d, want 2", got)
	}
}
