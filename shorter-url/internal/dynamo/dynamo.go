// Package dynamo opens the DynamoDB implementations of the domain interfaces.
// See specs/contracts/interfaces.md, section 2.
package dynamo

import (
	"context"
	"errors"

	"shorturl/internal/domain"
)

type Config struct {
	Region       string
	Endpoint     string // DynamoDB Local URL; empty means real AWS
	URLsTable    string
	TicketsTable string
}

// Open returns ready-to-use implementations. It does not create tables.
// With Endpoint set it always uses dummy credentials, never the user's own.
//
// TODO(database): placeholder so that cmd/server compiles. The database team
// replaces the body; the signature is the contract.
func Open(ctx context.Context, cfg Config) (domain.LinkStore, domain.BlockReserver, error) {
	return nil, nil, errors.New("internal/dynamo is not implemented yet (see specs/database.md)")
}
