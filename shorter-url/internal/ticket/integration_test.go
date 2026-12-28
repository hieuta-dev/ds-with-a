//go:build integration

package ticket_test

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"shorturl/internal/domain"
	"shorturl/internal/dynamo/local/localtest"
	"shorturl/internal/ticket"
)

// flakyAPI passes calls to DynamoDB Local, except for the counters in fail.
type flakyAPI struct {
	ticket.API
	fail   map[string]error
	writes int
}

func (f *flakyAPI) UpdateItem(ctx context.Context, in *dynamodb.UpdateItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
	if err := f.fail[in.Key["ticketServer"].(*types.AttributeValueMemberS).Value]; err != nil {
		return nil, err
	}
	f.writes++
	return f.API.UpdateItem(ctx, in, opts...)
}

func open(t *testing.T, fail map[string]error) (*ticket.Reserver, *flakyAPI) {
	t.Helper()
	cfg := localtest.Tables(t)
	api := &flakyAPI{API: localtest.Client(t, cfg), fail: fail}
	return ticket.New(api, cfg.TicketsTable), api
}

// With one counter failing, every block comes from the other: this covers
// failover, the first IDs, and parity across block sizes.
func TestFailoverAndParity(t *testing.T) {
	for _, tc := range []struct {
		failing string
		first   uint64
	}{{"B", 1}, {"A", 2}} {
		t.Run(tc.failing+"Fails", func(t *testing.T) {
			r, _ := open(t, map[string]error{tc.failing: errors.New("boom")})
			next := tc.first
			for _, count := range []int{1000, 1, 2, 7, 1000, 3, 1, 1, 50, 9} {
				got, err := r.Reserve(t.Context(), count)
				want := domain.Block{First: next, Step: 2, Count: count}
				if err != nil || got != want {
					t.Fatalf("Reserve(%d) = %+v, %v; want %+v", count, got, err, want)
				}
				next += 2 * uint64(count)
			}
		})
	}
}

func TestBothCountersFail(t *testing.T) {
	boomA, boomB := errors.New("boom A"), errors.New("boom B")
	r, _ := open(t, map[string]error{"A": boomA, "B": boomB})
	if _, err := r.Reserve(t.Context(), 10); !errors.Is(err, boomA) || !errors.Is(err, boomB) {
		t.Errorf("got %v, want both causes", err)
	}
}

func TestOneWritePerBlock(t *testing.T) {
	r, api := open(t, nil)
	for range 5 {
		if _, err := r.Reserve(t.Context(), 1000); err != nil {
			t.Fatal(err)
		}
	}
	if api.writes != 5 {
		t.Errorf("5,000 IDs took %d writes, want 5", api.writes)
	}
}
