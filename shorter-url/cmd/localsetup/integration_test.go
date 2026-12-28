//go:build integration

package main

import (
	"testing"
	"time"

	"shorturl/internal/domain"
	"shorturl/internal/dynamo"
	"shorturl/internal/dynamo/local/localtest"
)

func TestRunTwiceKeepsData(t *testing.T) {
	cfg := localtest.Config(t)
	env := map[string]string{
		"DYNAMODB_ENDPOINT": cfg.Endpoint,
		"AWS_REGION":        cfg.Region,
		"URLS_TABLE":        cfg.URLsTable,
		"TICKETS_TABLE":     cfg.TicketsTable,
	}
	getenv := func(name string) string { return env[name] }

	if err := run(getenv); err != nil {
		t.Fatalf("first run: %v", err)
	}
	links, _, err := dynamo.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	l := domain.Link{ShortCode: "abcdefg", LongURL: "https://example.com/", CreatedAt: time.Now()}
	if err := links.Create(t.Context(), l); err != nil {
		t.Fatal(err)
	}
	if err := run(getenv); err != nil {
		t.Fatalf("second run: %v", err)
	}
	if _, err := links.Get(t.Context(), l.ShortCode); err != nil {
		t.Errorf("link lost after the second run: %v", err)
	}
}
