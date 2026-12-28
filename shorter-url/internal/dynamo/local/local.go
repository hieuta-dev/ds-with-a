// Package local creates the tables in DynamoDB Local, for cmd/localsetup and
// integration tests. The server must not import it: on AWS, Terraform creates
// the tables and the instance role does not allow it.
package local

import (
	"context"
	"errors"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"shorturl/internal/dynamo"
)

// CreateTables creates the tables that are missing and leaves existing ones
// alone. It fails if cfg.Endpoint is empty, so it cannot reach a real account.
func CreateTables(ctx context.Context, cfg dynamo.Config) error {
	if cfg.Endpoint == "" {
		return errors.New("local: a DynamoDB Local endpoint is required")
	}
	client, err := dynamo.NewClient(ctx, cfg)
	if err != nil {
		return err
	}
	for _, t := range []struct{ name, key string }{
		{cfg.URLsTable, "shortCode"},
		{cfg.TicketsTable, "ticketServer"},
	} {
		_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
			TableName:            &t.name,
			BillingMode:          types.BillingModePayPerRequest,
			AttributeDefinitions: []types.AttributeDefinition{{AttributeName: &t.key, AttributeType: types.ScalarAttributeTypeS}},
			KeySchema:            []types.KeySchemaElement{{AttributeName: &t.key, KeyType: types.KeyTypeHash}},
		})
		var exists *types.ResourceInUseException
		if err != nil && !errors.As(err, &exists) {
			return fmt.Errorf("local: create table %s: %w", t.name, err)
		}
	}
	return nil
}
