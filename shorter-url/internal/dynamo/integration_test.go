//go:build integration

package dynamo_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"shorturl/internal/domain"
	"shorturl/internal/domain/domaintest"
	"shorturl/internal/dynamo"
	"shorturl/internal/dynamo/local/localtest"
)

func open(t *testing.T, cfg dynamo.Config) (domain.LinkStore, domain.BlockReserver) {
	t.Helper()
	links, blocks, err := dynamo.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	return links, blocks
}

func TestLinkStoreSuite(t *testing.T) {
	domaintest.RunLinkStore(t, func(t *testing.T) domain.LinkStore {
		links, _ := open(t, localtest.Tables(t))
		return links
	})
}

func TestBlockReserverSuite(t *testing.T) {
	domaintest.RunBlockReserver(t, func(t *testing.T) domain.BlockReserver {
		_, blocks := open(t, localtest.Tables(t))
		return blocks
	})
}

// Two servers share the tables. They must never both win an alias, and each sees
// what the other created.
func TestTwoInstancesOneAlias(t *testing.T) {
	cfg := localtest.Tables(t)
	one, _ := open(t, cfg)
	two, _ := open(t, cfg)
	servers := []domain.LinkStore{one, two}

	errs := make([]error, 50)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() {
			errs[i] = servers[i%2].Create(t.Context(), domain.Link{
				ShortCode: "myLink1", LongURL: "https://example.com/", IsCustom: true, CreatedAt: time.Now(),
			})
		})
	}
	wg.Wait()

	created := 0
	for _, err := range errs {
		if err == nil {
			created++
		} else if !errors.Is(err, domain.ErrCodeTaken) {
			t.Errorf("Create: %v", err)
		}
	}
	if created != 1 {
		t.Errorf("%d creates succeeded, want 1", created)
	}
	for i, s := range servers {
		if _, err := s.Get(t.Context(), "myLink1"); err != nil {
			t.Errorf("server %d: Get: %v", i, err)
		}
	}
}

func TestTwoInstancesNeverShareIDs(t *testing.T) {
	cfg := localtest.Tables(t)
	_, one := open(t, cfg)
	_, two := open(t, cfg)

	blocks := make([]domain.Block, 40)
	errs := make([]error, len(blocks))
	var wg sync.WaitGroup
	for i := range blocks {
		wg.Go(func() { blocks[i], errs[i] = []domain.BlockReserver{one, two}[i%2].Reserve(t.Context(), 50) })
	}
	wg.Wait()

	seen := make(map[uint64]bool)
	for i, b := range blocks {
		if errs[i] != nil {
			t.Fatalf("Reserve: %v", errs[i])
		}
		for k := range b.Count {
			seen[b.First+uint64(k)*b.Step] = true
		}
	}
	if want := 40 * 50; len(seen) != want {
		t.Errorf("got %d different IDs, want %d", len(seen), want)
	}
}
