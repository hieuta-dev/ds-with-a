package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"shorturl/internal/domain/domaintest"
	"shorturl/internal/dynamo"
)

var minimalEnv = map[string]string{
	"BASE_URL":      "http://localhost:8080",
	"AWS_REGION":    "us-east-1",
	"URLS_TABLE":    "urls",
	"TICKETS_TABLE": "tickets",
}

func load(overrides map[string]string) (config, error) {
	env := maps.Clone(minimalEnv)
	maps.Copy(env, overrides)
	return loadConfig(func(name string) string { return env[name] })
}

func TestLoadConfig(t *testing.T) {
	want := config{
		baseURL: "http://localhost:8080", ownHost: "localhost", port: 8080,
		idBlockSize: 1000, urlCacheSize: 50_000, urlCacheTTL: time.Hour,
		dynamo: dynamo.Config{Region: "us-east-1", URLsTable: "urls", TicketsTable: "tickets"},
	}
	if got, err := load(nil); err != nil || got != want {
		t.Errorf("defaults: %+v, %v; want %+v", got, err, want)
	}

	want.baseURL, want.ownHost, want.port = "https://s.example.com", "s.example.com", 9000
	want.idBlockSize, want.urlCacheSize, want.urlCacheTTL = 100_000, 1, 90*time.Second
	want.dynamo.Endpoint = "http://localhost:8000"
	got, err := load(map[string]string{
		"BASE_URL": "https://s.example.com", "PORT": "9000", "ID_BLOCK_SIZE": "100000",
		"URL_CACHE_SIZE": "1", "URL_CACHE_TTL": "90s", "DYNAMODB_ENDPOINT": "http://localhost:8000",
	})
	if err != nil || got != want {
		t.Errorf("all set: %+v, %v; want %+v", got, err, want)
	}
}

func TestLoadConfigRejects(t *testing.T) {
	for name, values := range map[string][]string{
		"BASE_URL":          {"", "localhost:8080", "ftp://a", "http://", "http://a/", "http://a/b", "http://a?b", "http://a#b", "http://u@a"},
		"AWS_REGION":        {""},
		"URLS_TABLE":        {""},
		"TICKETS_TABLE":     {""},
		"DYNAMODB_ENDPOINT": {"localhost:8000"},
		"PORT":              {"0", "65536", "http"},
		"ID_BLOCK_SIZE":     {"0", "100001", "1.5"},
		"URL_CACHE_SIZE":    {"0", "-1"},
		"URL_CACHE_TTL":     {"0", "-1h", "60"},
	} {
		for _, v := range values {
			if _, err := load(map[string]string{name: v}); err == nil || !strings.Contains(err.Error(), name) {
				t.Errorf("%s=%q: error %v, want one that names it", name, v, err)
			}
		}
	}
}

// start runs a server on a free port until the test ends or stop is called.
func start(t *testing.T, handler http.Handler) (origin string, stop func() error) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, ln, handler, slog.New(slog.DiscardHandler)) }()
	stop = sync.OnceValue(func() error { cancel(); return <-done })
	t.Cleanup(func() { stop() })
	return "http://" + ln.Addr().String(), stop
}

// Two servers share one database, as two instances do on AWS.
func TestTwoInstances(t *testing.T) {
	cfg, err := load(nil)
	if err != nil {
		t.Fatal(err)
	}
	store, reserver := domaintest.NewStore(), domaintest.NewReserver()
	var origins [2]string
	for i := range origins {
		h, err := newHandler(cfg, store, reserver, slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatal(err)
		}
		origins[i], _ = start(t, h)
	}
	client := &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	// Runs before the servers stop: Shutdown waits 5 seconds for a connection
	// that was opened but never used.
	t.Cleanup(client.CloseIdleConnections)
	create := func(origin, body string) (status int, code string) {
		resp, err := client.Post(origin+"/urls", "application/json", strings.NewReader(body))
		if err != nil {
			t.Error(err)
			return 0, ""
		}
		defer resp.Body.Close()
		var out struct{ ShortURL string }
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Error(err)
		}
		u, err := url.Parse(out.ShortURL)
		if err != nil {
			t.Error(err)
			return resp.StatusCode, ""
		}
		return resp.StatusCode, u.Query().Get("shortUrl")
	}

	const longURL = "https://example.com/a//b?x=1&y=%2F#frag"
	_, code := create(origins[0], `{"longURL":"`+longURL+`"}`)
	resp, err := client.Get(origins[1] + "/r?shortUrl=" + code)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 302 || resp.Header.Get("Location") != longURL {
		t.Errorf("redirect on the other server: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}

	var mu sync.Mutex
	codes, statuses := make(map[string]bool), make(map[int]int)
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Go(func() {
			for n := range 20 {
				_, code := create(origins[i%2], fmt.Sprintf(`{"longURL":"https://example.com/%d/%d"}`, i, n))
				mu.Lock()
				codes[code] = true
				mu.Unlock()
			}
			status, _ := create(origins[i%2], `{"longURL":"https://example.com/","customURL":"sameOne"}`)
			mu.Lock()
			statuses[status]++
			mu.Unlock()
		})
	}
	wg.Wait()
	if len(codes) != 1000 {
		t.Errorf("1000 links have %d different codes", len(codes))
	}
	if statuses[201] != 1 || statuses[409] != 49 {
		t.Errorf("50 requests for one alias gave %v, want one 201 and 49 409s", statuses)
	}
}

func TestShutdownFinishesCurrentRequests(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	origin, stop := start(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(entered)
		<-release
		io.WriteString(w, "finished")
	}))
	body := make(chan string, 1)
	go func() {
		resp, err := http.Get(origin)
		if err != nil {
			body <- err.Error()
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		body <- string(b)
	}()
	<-entered
	stopped := make(chan error, 1)
	go func() { stopped <- stop() }()

	// Wait until new connections are refused.
	addr := strings.TrimPrefix(origin, "http://")
	for deadline := time.Now().Add(5 * time.Second); ; {
		conn, err := net.Dial("tcp", addr)
		if err != nil {
			break
		}
		conn.Close()
		if time.Now().After(deadline) {
			t.Fatal("still accepting connections after the signal")
		}
		time.Sleep(time.Millisecond)
	}
	close(release)
	if got := <-body; got != "finished" {
		t.Errorf("request in progress got %q", got)
	}
	if err := <-stopped; err != nil {
		t.Errorf("serve = %v", err)
	}
}
