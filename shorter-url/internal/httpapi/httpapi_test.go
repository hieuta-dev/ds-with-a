package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"shorturl/internal/cache"
	"shorturl/internal/domain/domaintest"
	"shorturl/internal/idcache"
	"shorturl/internal/shortener"
	"shorturl/web"
)

const base = "http://localhost:8080"

type fixture struct {
	http.Handler
	store *domaintest.Store
	ids   *domaintest.Reserver
	logs  *bytes.Buffer
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	f := fixture{store: domaintest.NewStore(), ids: domaintest.NewReserver(), logs: new(bytes.Buffer)}
	ids, err := idcache.New(f.ids, 1000, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	urls, err := cache.NewLRU(100, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	f.Handler, err = New(shortener.New(f.store, ids, urls, "localhost"), base, web.Files, slog.New(slog.NewJSONHandler(f.logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func do(t *testing.T, h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("%s %s: X-Content-Type-Options = %q", r.Method, r.URL, got)
	}
	if strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		if got := w.Header().Get("Content-Security-Policy"); got != contentSecurityPolicy {
			t.Errorf("%s %s: Content-Security-Policy = %q", r.Method, r.URL, got)
		}
	}
	return w
}

func get(t *testing.T, h http.Handler, target string) *httptest.ResponseRecorder {
	t.Helper()
	return do(t, h, httptest.NewRequest("GET", target, nil))
}

func post(t *testing.T, h http.Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("POST", "/urls", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	return do(t, h, r)
}

func wantError(t *testing.T, w *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	var got errorResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Errorf("body %q: %v", w.Body, err)
	}
	if w.Code != status || got.Error.Code != code || got.Error.Message == "" || w.Header().Get("Content-Type") != "application/json" {
		t.Errorf("got %d %s %q, want %d %s", w.Code, w.Header().Get("Content-Type"), w.Body, status, code)
	}
}

func TestCreateAndFollowReturnURLUnchanged(t *testing.T) {
	f := newFixture(t)
	for _, longURL := range []string{
		"https://example.com/a/../b//c?x=1&y=%2F%20<>#frag?z",
		"HTTPS://Example.com",
	} {
		body, _ := json.Marshal(map[string]any{"longURL": longURL, "customURL": "", "extra": 1})
		w := post(t, f, string(body))
		var got map[string]string
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if w.Code != 201 || w.Header().Get("Content-Type") != "application/json" || len(got) != 2 || got["longURL"] != longURL {
			t.Fatalf("got %d %q", w.Code, w.Body)
		}
		path, ok := strings.CutPrefix(got["shortURL"], base+"/r?shortUrl=")
		if !ok || len(path) != 7 {
			t.Fatalf("shortURL = %q", got["shortURL"])
		}
		w = get(t, f, "/r?shortUrl="+path)
		if w.Code != 302 || w.Header().Get("Location") != longURL || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("redirect: %d %v, want Location %q", w.Code, w.Header(), longURL)
		}
	}
}

func TestCreateBadRequests(t *testing.T) {
	f := newFixture(t)
	const ok = "https://example.com/"
	for body, code := range map[string]string{
		``:                                       "invalid_request",
		`{`:                                      "invalid_request",
		`null`:                                   "invalid_request",
		`[]`:                                     "invalid_request",
		`{"longURL":"` + ok + `"} extra`:         "invalid_request",
		`{"longURL":1}`:                          "invalid_request",
		`{"longURL":"` + ok + `","customURL":1}`: "invalid_request",
		`{"longURL":"` + ok + `","pad":"` + strings.Repeat("a", 8<<10) + `"}`: "invalid_request",
		`{}`:                                        "invalid_long_url",
		`{"longurl":"` + ok + `"}`:                  "invalid_long_url",
		`{"longURL":"example.com"}`:                 "invalid_long_url",
		`{"longURL":"http://LOCALHOST:1/"}`:         "invalid_long_url",
		`{"longURL":"` + ok + `","customURL":"no"}`: "invalid_custom_url",
	} {
		t.Run(body[:min(len(body), 40)], func(t *testing.T) {
			wantError(t, post(t, f, body), 400, code)
		})
	}

	for _, contentType := range []string{"", "text/plain", "application/x-www-form-urlencoded"} {
		r := httptest.NewRequest("POST", "/urls", strings.NewReader(`{"longURL":"`+ok+`"}`))
		r.Header.Set("Content-Type", contentType)
		wantError(t, do(t, f, r), 400, "invalid_request")
	}
	r := httptest.NewRequest("POST", "/urls", strings.NewReader(`{"longURL":"`+ok+`"}`))
	r.Header.Set("Content-Type", "application/json; charset=utf-8")
	if w := do(t, f, r); w.Code != 201 {
		t.Errorf("Content-Type with charset: %d %q", w.Code, w.Body)
	}
}

func TestBodyLimitIsInclusive(t *testing.T) {
	f := newFixture(t)
	const head, tail = `{"longURL":"https://example.com/","pad":"`, `"}`
	body := head + strings.Repeat("a", 8<<10-len(head)-len(tail)) + tail
	if w := post(t, f, body); w.Code != 201 {
		t.Errorf("8 KiB body: %d %q", w.Code, w.Body)
	}
	wantError(t, post(t, f, body+" "), 400, "invalid_request")
}

func TestAliasTaken(t *testing.T) {
	f := newFixture(t)
	const body = `{"longURL":"https://example.com/","customURL":"myLink1"}`
	if w := post(t, f, body); w.Code != 201 || !strings.Contains(w.Body.String(), base+"/r?shortUrl=myLink1") {
		t.Fatalf("got %d %q", w.Code, w.Body)
	}
	wantError(t, post(t, f, body), 409, "alias_taken")
}

func TestDatabaseDown(t *testing.T) {
	f := newFixture(t)
	if w := post(t, f, `{"longURL":"https://example.com/","customURL":"cached1"}`); w.Code != 201 {
		t.Fatal(w.Code)
	}
	f.store.SetError(errors.New("secret cause"))

	w := post(t, f, `{"longURL":"https://example.com/private"}`)
	wantError(t, w, 503, "code_unavailable")
	if strings.Contains(w.Body.String(), "secret") {
		t.Error("the cause was sent to the client")
	}
	w = get(t, f, "/r?shortUrl=unknown")
	if w.Code != 503 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/plain") || strings.Contains(w.Body.String(), "secret") {
		t.Errorf("uncached redirect: %d %q", w.Code, w.Body)
	}
	if n := strings.Count(f.logs.String(), "secret cause"); n != 2 {
		t.Errorf("cause logged %d times, want 2", n)
	}
	if strings.Contains(f.logs.String(), "example.com") {
		t.Error("a long URL was logged")
	}

	if w := get(t, f, "/r?shortUrl=cached1"); w.Code != 302 {
		t.Errorf("cached redirect: %d", w.Code)
	}
	if w := get(t, f, "/healthz"); w.Code != 200 || w.Body.String() != "ok" {
		t.Errorf("healthz: %d %q", w.Code, w.Body)
	}
}

func TestFollowNotFound(t *testing.T) {
	f := newFixture(t)
	page, err := web.Files.ReadFile("not-found.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"/r", "/r?shortUrl=", "/r?shortUrl=bad", "/r?shortUrl=unknown", "/r?shorturl=unknown"} {
		w := get(t, f, target)
		if w.Code != 404 || !bytes.Equal(w.Body.Bytes(), page) ||
			!strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %d %v", target, w.Code, w.Header())
		}
	}
}

// brokenLinks fails in ways the real service never should.
type brokenLinks struct{ fail func() error }

func (b brokenLinks) Create(context.Context, string, string) (string, error) { return "", b.fail() }
func (b brokenLinks) Resolve(context.Context, string) (string, error)        { return "", b.fail() }

func TestInternalError(t *testing.T) {
	for name, fail := range map[string]func() error{
		"unexpected error": func() error { return errors.New("secret cause") },
		"panic":            func() error { panic("secret cause") },
	} {
		t.Run(name, func(t *testing.T) {
			var logs bytes.Buffer
			h, err := New(brokenLinks{fail}, base, web.Files, slog.New(slog.NewJSONHandler(&logs, nil)))
			if err != nil {
				t.Fatal(err)
			}
			w := post(t, h, `{}`)
			wantError(t, w, 500, "internal_error")
			if strings.Contains(w.Body.String(), "secret") || !strings.Contains(logs.String(), "secret cause") {
				t.Errorf("body %q, logs %q", w.Body, &logs)
			}
		})
	}
}

func TestPages(t *testing.T) {
	pages := fstest.MapFS{
		"index.html":       {Data: []byte("home")},
		"not-found.html":   {Data: []byte("not found")},
		"static/app.js":    {Data: []byte("js")},
		"static/style.css": {Data: []byte("css")},
		"static/img/a.svg": {Data: []byte("svg")},
	}
	h, err := New(brokenLinks{}, base, pages, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	for target, want := range map[string]struct{ contentType, body string }{
		"/":                 {"text/html", "home"},
		"/static/app.js":    {"text/javascript", "js"},
		"/static/style.css": {"text/css", "css"},
		"/static/img/a.svg": {"image/svg+xml", "svg"},
	} {
		w := get(t, h, target)
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), want.contentType) || w.Body.String() != want.body {
			t.Errorf("%s: %d %q %q", target, w.Code, w.Header().Get("Content-Type"), w.Body)
		}
	}
	for _, target := range []string{"/nope", "/index.html", "/static/", "/static/img", "/static/img/", "/static/nope.js", "/static/..%2findex.html"} {
		if w := get(t, h, target); w.Code != 404 {
			t.Errorf("%s: %d, want 404", target, w.Code)
		}
	}
	if w := get(t, h, "/urls"); w.Code != 405 {
		t.Errorf("GET /urls: %d, want 405", w.Code)
	}
	if _, err := New(brokenLinks{}, base, fstest.MapFS{}, slog.New(slog.DiscardHandler)); err == nil {
		t.Error("New accepted missing pages")
	}
}
