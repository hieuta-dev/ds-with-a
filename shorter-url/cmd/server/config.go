package main

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"shorturl/internal/dynamo"
)

// config holds the settings listed in specs/contracts/config.md.
type config struct {
	baseURL      string
	ownHost      string // hostname of baseURL
	port         int
	idBlockSize  int
	urlCacheSize int
	urlCacheTTL  time.Duration
	dynamo       dynamo.Config
}

// loadConfig reads every setting and reports all problems at once.
func loadConfig(getenv func(string) string) (config, error) {
	var errs []error
	required := func(name string) string {
		v := getenv(name)
		if v == "" {
			errs = append(errs, fmt.Errorf("%s is required", name))
		}
		return v
	}
	integer := func(name string, def, low, high int) int {
		v := getenv(name)
		if v == "" {
			return def
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < low || n > high {
			errs = append(errs, fmt.Errorf("%s must be a whole number from %d to %d, got %q", name, low, high, v))
		}
		return n
	}

	const maxInt32 = 1<<31 - 1
	cfg := config{
		baseURL:      required("BASE_URL"),
		port:         integer("PORT", 8080, 1, 65535),
		idBlockSize:  integer("ID_BLOCK_SIZE", 1000, 1, 100_000),
		urlCacheSize: integer("URL_CACHE_SIZE", 50_000, 1, maxInt32),
		urlCacheTTL:  time.Hour,
		dynamo: dynamo.Config{
			Region:       required("AWS_REGION"),
			Endpoint:     getenv("DYNAMODB_ENDPOINT"),
			URLsTable:    required("URLS_TABLE"),
			TicketsTable: required("TICKETS_TABLE"),
		},
	}
	if cfg.baseURL != "" {
		u, err := parseOrigin(cfg.baseURL)
		if err != nil {
			errs = append(errs, fmt.Errorf("BASE_URL %w", err))
		} else {
			cfg.ownHost = u.Hostname()
		}
	}
	if cfg.dynamo.Endpoint != "" {
		if _, err := parseOrigin(cfg.dynamo.Endpoint); err != nil {
			errs = append(errs, fmt.Errorf("DYNAMODB_ENDPOINT %w", err))
		}
	}
	if v := getenv("URL_CACHE_TTL"); v != "" {
		ttl, err := time.ParseDuration(v)
		if err != nil || ttl <= 0 {
			errs = append(errs, fmt.Errorf("URL_CACHE_TTL must be a duration greater than 0, such as 1h, got %q", v))
		}
		cfg.urlCacheTTL = ttl
	}
	return cfg, errors.Join(errs...)
}

// parseOrigin accepts only scheme://host[:port], with nothing after it.
func parseOrigin(s string) (*url.URL, error) {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.Scheme+"://"+u.Host != s {
		return nil, fmt.Errorf("must look like http://localhost:8080, without a trailing slash or path, got %q", s)
	}
	return u, nil
}
