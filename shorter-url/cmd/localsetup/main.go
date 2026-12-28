// Command localsetup creates the missing tables in DynamoDB Local. It is safe to
// repeat, and refuses to run without DYNAMODB_ENDPOINT.
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"shorturl/internal/dynamo"
	"shorturl/internal/dynamo/local"
)

func main() {
	if err := run(os.Getenv); err != nil {
		fmt.Fprintln(os.Stderr, "localsetup:", err)
		os.Exit(1)
	}
}

func run(getenv func(string) string) error {
	var cfg dynamo.Config
	for _, v := range []struct {
		name string
		dst  *string
	}{
		{"DYNAMODB_ENDPOINT", &cfg.Endpoint},
		{"AWS_REGION", &cfg.Region},
		{"URLS_TABLE", &cfg.URLsTable},
		{"TICKETS_TABLE", &cfg.TicketsTable},
	} {
		if *v.dst = getenv(v.name); *v.dst == "" {
			return fmt.Errorf("%s is required", v.name)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return local.CreateTables(ctx, cfg)
}
