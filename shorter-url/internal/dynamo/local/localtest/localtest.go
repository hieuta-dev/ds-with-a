// Package localtest gives integration tests their own tables in DynamoDB Local.
package localtest

import (
	"context"
	"crypto/rand"
	"os"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"

	"shorturl/internal/dynamo"
	"shorturl/internal/dynamo/local"
)

// Config returns settings for tables with unique names that do not exist yet.
// They are deleted when the test ends.
func Config(t *testing.T) dynamo.Config {
	t.Helper()
	endpoint := os.Getenv("DYNAMODB_ENDPOINT")
	if endpoint == "" {
		t.Fatal("DYNAMODB_ENDPOINT is not set; use `make up` and `make test-integration`")
	}
	suffix := rand.Text()
	cfg := dynamo.Config{
		Region:       "us-east-1",
		Endpoint:     endpoint,
		URLsTable:    "test-urls-" + suffix,
		TicketsTable: "test-tickets-" + suffix,
	}
	client := Client(t, cfg)
	t.Cleanup(func() {
		for _, name := range []string{cfg.URLsTable, cfg.TicketsTable} {
			// The test may not have created them, so an error means nothing.
			_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: &name})
		}
	})
	return cfg
}

// Tables is Config with the tables created.
func Tables(t *testing.T) dynamo.Config {
	t.Helper()
	cfg := Config(t)
	if err := local.CreateTables(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

// Client returns a DynamoDB client for cfg.
func Client(t *testing.T, cfg dynamo.Config) *dynamodb.Client {
	t.Helper()
	client, err := dynamo.NewClient(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	return client
}
