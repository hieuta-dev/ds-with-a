package dynamo

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"shorturl/internal/domain"
)

func testConfig(endpoint string) Config {
	return Config{Region: "us-east-1", Endpoint: endpoint, URLsTable: "urls", TicketsTable: "tickets"}
}

func TestOpenRejectsIncompleteConfig(t *testing.T) {
	for name, clear := range map[string]func(*Config){
		"Region":       func(c *Config) { c.Region = "" },
		"URLsTable":    func(c *Config) { c.URLsTable = "" },
		"TicketsTable": func(c *Config) { c.TicketsTable = "" },
	} {
		cfg := testConfig("http://localhost:8000")
		clear(&cfg)
		if _, _, err := Open(t.Context(), cfg); err == nil {
			t.Errorf("Open without %s succeeded", name)
		}
	}
}

func TestEndpointUsesDummyCredentials(t *testing.T) {
	t.Setenv("AWS_ACCESS_KEY_ID", "REALKEY")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "real")
	t.Setenv("AWS_PROFILE", "no-such-profile")

	client, err := NewClient(t.Context(), testConfig("http://localhost:8000"))
	if err != nil {
		t.Fatal(err)
	}
	creds, err := client.Options().Credentials.Retrieve(t.Context())
	if err != nil || creds.AccessKeyID != "dummy" {
		t.Errorf("got access key %q, error %v; want dummy", creds.AccessKeyID, err)
	}
}

// The backend maps any error except the two in domain to a 503, and gives up
// after 3 seconds.
func TestDatabaseDown(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	endpoint := "http://" + l.Addr().String()
	l.Close() // nothing listens there now

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	links, blocks, err := Open(ctx, testConfig(endpoint))
	if err != nil {
		t.Fatal(err)
	}
	_, getErr := links.Get(ctx, "abcdefg")
	_, reserveErr := blocks.Reserve(ctx, 1000)
	for name, err := range map[string]error{
		"Create":  links.Create(ctx, domain.Link{ShortCode: "abcdefg", LongURL: "https://example.com/"}),
		"Get":     getErr,
		"Reserve": reserveErr,
	} {
		if err == nil || errors.Is(err, domain.ErrCodeTaken) || errors.Is(err, domain.ErrNotFound) {
			t.Errorf("%s: got %v, want an unavailable error", name, err)
		}
	}
	if ctx.Err() != nil {
		t.Error("the calls used up the whole 3 seconds")
	}
}
