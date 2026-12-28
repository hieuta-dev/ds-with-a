package ticket

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// fakeAPI replies with a fixed lastId per counter. A counter without one hangs.
type fakeAPI struct {
	lastID map[string]string
	calls  int
}

func (f *fakeAPI) UpdateItem(ctx context.Context, in *dynamodb.UpdateItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
	f.calls++
	v, ok := f.lastID[in.Key[attrTicketServer].(*types.AttributeValueMemberS).Value]
	if !ok {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return &dynamodb.UpdateItemOutput{Attributes: map[string]types.AttributeValue{
		attrLastID: &types.AttributeValueMemberN{Value: v},
	}}, nil
}

func TestHangingCounterLeavesTimeForTheOther(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		api := &fakeAPI{lastID: map[string]string{"B": "20"}}
		for range 20 { // the first choice is random
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			b, err := New(api, "tickets").Reserve(ctx, 10)
			cancel()
			if err != nil || b.First != 2 {
				t.Fatalf("Reserve = %+v, %v", b, err)
			}
		}
	})
}

func TestEndedContextSkipsTheOtherCounter(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	api := &fakeAPI{}
	if _, err := New(api, "tickets").Reserve(ctx, 10); err == nil {
		t.Error("Reserve succeeded")
	}
	if api.calls != 1 {
		t.Errorf("got %d calls, want 1", api.calls)
	}
}

func TestCorruptCounterFails(t *testing.T) {
	// Wrong parity, below the first ID, negative.
	for _, lastID := range []map[string]string{
		{"A": "100", "B": "101"},
		{"A": "1", "B": "2"},
		{"A": "-5", "B": "-4"},
	} {
		if b, err := New(&fakeAPI{lastID: lastID}, "tickets").Reserve(t.Context(), 10); err == nil {
			t.Errorf("lastId %v: Reserve = %+v, want an error", lastID, b)
		}
	}
}
