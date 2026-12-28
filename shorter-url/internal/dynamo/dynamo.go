// Package dynamo opens the DynamoDB implementations of the domain interfaces.
package dynamo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/retry"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"

	"shorturl/internal/domain"
	"shorturl/internal/store"
	"shorturl/internal/ticket"
)

// maxBackoff keeps SDK retries well inside the 3 seconds the backend allows for
// a request's database work. The SDK's default is 20 seconds.
const maxBackoff = 200 * time.Millisecond

type Config struct {
	Region       string
	Endpoint     string // DynamoDB Local URL; empty means real AWS
	URLsTable    string
	TicketsTable string
}

// Open returns ready-to-use implementations. It does not create tables.
// With Endpoint set it always uses dummy credentials, never the user's own.
func Open(ctx context.Context, cfg Config) (domain.LinkStore, domain.BlockReserver, error) {
	client, err := NewClient(ctx, cfg)
	if err != nil {
		return nil, nil, err
	}
	return store.New(client, cfg.URLsTable), ticket.New(client, cfg.TicketsTable), nil
}

// NewClient returns the client that Open uses. Only database code calls it.
func NewClient(ctx context.Context, cfg Config) (*dynamodb.Client, error) {
	if cfg.Region == "" || cfg.URLsTable == "" || cfg.TicketsTable == "" {
		return nil, errors.New("dynamo: Region, URLsTable and TicketsTable are required")
	}

	var awsCfg aws.Config
	if cfg.Endpoint != "" {
		// Built by hand, so the user's AWS profile and environment are never read.
		awsCfg = aws.Config{
			Region:       cfg.Region,
			BaseEndpoint: &cfg.Endpoint,
			Credentials:  credentials.NewStaticCredentialsProvider("dummy", "dummy", ""),
		}
	} else {
		var err error
		awsCfg, err = config.LoadDefaultConfig(ctx, config.WithRegion(cfg.Region))
		if err != nil {
			return nil, fmt.Errorf("dynamo: load AWS configuration: %w", err)
		}
	}
	return dynamodb.NewFromConfig(awsCfg, func(o *dynamodb.Options) {
		o.Retryer = retry.NewStandard(func(o *retry.StandardOptions) { o.MaxBackoff = maxBackoff })
	}), nil
}
