# Go contracts

The module path is `shorturl`.

## 1. `internal/domain`: backend and database
Provider: database. User: backend. The package uses only the standard library.

```go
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
```

Rules:
- Compare errors with `errors.Is`. Any error other than the two above means "temporarily unavailable"; the backend maps it to 503.
- No AWS type or AWS error appears in this package. An implementation may wrap an AWS error for logging.
- The store saves what it is given. Checking URLs and codes is the backend's job.
- `Create` may retry inside the AWS SDK. If a first attempt succeeded but its reply was lost, the retry returns `ErrCodeTaken`. This rare case is accepted: a generated link simply uses the next ID, and an alias request gets a 409.
- The backend uses only `First`, `Step` and `Count`. It must not assume odd/even counters.

## 2. `internal/dynamo`: opening the real database
Provider: database. User: only `cmd/server`.

```go
package dynamo

import (
	"context"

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
func Open(ctx context.Context, cfg Config) (domain.LinkStore, domain.BlockReserver, error)
```

## 3. `internal/domain/domaintest`: fakes and shared tests
Provider: database. Users: backend tests and database tests.

```go
package domaintest

import (
	"testing"

	"shorturl/internal/domain"
)

// In-memory fakes. SetError makes every call fail with err until SetError(nil).
func NewStore() *Store       // implements domain.LinkStore
func NewReserver() *Reserver // implements domain.BlockReserver

func (s *Store) SetError(err error)
func (s *Store) GetCalls() int
func (r *Reserver) SetError(err error)
func (r *Reserver) ReserveCalls() int

// Shared suites. Both the fakes and the DynamoDB versions must pass them.
// open returns an empty instance.
func RunLinkStore(t *testing.T, open func(t *testing.T) domain.LinkStore)
func RunBlockReserver(t *testing.T, open func(t *testing.T) domain.BlockReserver)
```

`NewReserver` returns blocks with `Step` 2, so backend code that wrongly assumes consecutive IDs fails early.

## 4. `web`: backend and frontend
Provider: frontend. Users: backend and `cmd/mockapi`.

```go
package web

import "embed"

//go:embed index.html not-found.html static
var Files embed.FS
```

| Path in `web.Files` | Served as |
|---|---|
| `index.html` | `GET /` |
| `not-found.html` | body of a 404 from `GET /r` |
| `static/*` | `GET /static/*` |

- Files are sent as they are: no templates and no server-side values.
- Pages use absolute paths such as `/static/app.js`.
