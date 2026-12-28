package domaintest

import (
	"testing"

	"shorturl/internal/domain"
)

func TestStore(t *testing.T) {
	RunLinkStore(t, func(*testing.T) domain.LinkStore { return NewStore() })
}

func TestReserver(t *testing.T) {
	RunBlockReserver(t, func(*testing.T) domain.BlockReserver { return NewReserver() })
}
