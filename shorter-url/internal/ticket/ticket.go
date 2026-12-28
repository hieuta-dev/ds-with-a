// Package ticket reserves blocks of unique IDs from the DynamoDB tickets table.
//
// It follows Flickr's ticket servers: counter A issues odd IDs and counter B even
// ones. Every increment is a multiple of 2, which keeps each counter's parity.
package ticket

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"shorturl/internal/domain"
)

// Attributes of the tickets table; see specs/database.md.
const (
	attrTicketServer = "ticketServer"
	attrLastID       = "lastId"
)

// step is the distance between two IDs of one counter.
const step = 2

type counter struct {
	name   string
	start  string // lastId before the counter's first ID
	parity uint64 // lastId % step, always
}

var (
	counterA = counter{name: "A", start: "-1", parity: 1}
	counterB = counter{name: "B", start: "0", parity: 0}
)

// API is the part of the DynamoDB client the reserver uses. The instance role
// allows only this action on the table (specs/contracts/config.md).
type API interface {
	UpdateItem(context.Context, *dynamodb.UpdateItemInput, ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error)
}

// Reserver implements domain.BlockReserver.
type Reserver struct {
	api   API
	table string
}

var _ domain.BlockReserver = (*Reserver)(nil)

func New(api API, table string) *Reserver {
	return &Reserver{api: api, table: table}
}

// Reserve picks a counter at random and tries the other once if it fails.
func (r *Reserver) Reserve(ctx context.Context, count int) (domain.Block, error) {
	if count < 1 {
		return domain.Block{}, fmt.Errorf("ticket: count must be at least 1, got %d", count)
	}
	first, second := counterA, counterB
	if rand.IntN(2) == 0 {
		first, second = second, first
	}

	firstCtx, cancel := halfTime(ctx)
	b, err := r.reserveFrom(firstCtx, first, count)
	cancel()
	if err == nil {
		return b, nil
	}
	if ctx.Err() != nil {
		return domain.Block{}, err
	}
	slog.WarnContext(ctx, "ticket counter failed, trying the other", "counter", first.name, "error", err)

	b, err2 := r.reserveFrom(ctx, second, count)
	if err2 != nil {
		return domain.Block{}, errors.Join(err, err2)
	}
	return b, nil
}

// halfTime limits the first attempt to half the time left, so that a counter
// that hangs, rather than fails, leaves time to try the other.
func halfTime(ctx context.Context) (context.Context, context.CancelFunc) {
	deadline, ok := ctx.Deadline()
	if !ok {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, time.Until(deadline)/2)
}

func (r *Reserver) reserveFrom(ctx context.Context, c counter, count int) (domain.Block, error) {
	// The SDK may retry an update that was applied but whose reply was lost.
	// That only skips a block, which the contract allows.
	out, err := r.api.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:        &r.table,
		Key:              map[string]types.AttributeValue{attrTicketServer: &types.AttributeValueMemberS{Value: c.name}},
		UpdateExpression: aws.String("SET " + attrLastID + " = if_not_exists(" + attrLastID + ", :start) + :inc"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":start": &types.AttributeValueMemberN{Value: c.start},
			":inc":   &types.AttributeValueMemberN{Value: strconv.FormatUint(step*uint64(count), 10)},
		},
		ReturnValues: types.ReturnValueUpdatedNew,
	})
	if err != nil {
		return domain.Block{}, fmt.Errorf("ticket: counter %s: %w", c.name, err)
	}

	n, ok := out.Attributes[attrLastID].(*types.AttributeValueMemberN)
	if !ok {
		return domain.Block{}, fmt.Errorf("ticket: counter %s: no %s in reply", c.name, attrLastID)
	}
	last, err := strconv.ParseUint(n.Value, 10, 64)
	if err != nil {
		return domain.Block{}, fmt.Errorf("ticket: counter %s: %w", c.name, err)
	}
	// Only a manual change, such as a bad restore, can cause this. IDs of the
	// wrong parity would repeat those of the other counter.
	span := step * uint64(count-1)
	if last%step != c.parity || last <= span {
		return domain.Block{}, fmt.Errorf("ticket: counter %s is corrupt: %s is %d", c.name, attrLastID, last)
	}
	return domain.Block{First: last - span, Step: step, Count: count}, nil
}
