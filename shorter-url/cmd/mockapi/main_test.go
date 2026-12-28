package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"shorturl/web"
)

const testDelay = 50 * time.Millisecond

func newTestHandler(t *testing.T) http.Handler {
	t.Helper()
	s, err := newServer("http://localhost:8080", testDelay)
	if err != nil {
		t.Fatal(err)
	}
	return s.handler()
}

func do(h http.Handler, method, target, contentType, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func create(h http.Handler, longURL, customURL string) *httptest.ResponseRecorder {
	body, _ := json.Marshal(map[string]string{"longURL": longURL, "customURL": customURL})
	return do(h, "POST", "/urls", "application/json", string(body))
}

func checkHeader(t *testing.T, w *httptest.ResponseRecorder, name, want string) {
	t.Helper()
	if got := w.Header().Get(name); got != want {
		t.Errorf("%s = %q, want %q", name, got, want)
	}
}

func checkCreated(t *testing.T, w *httptest.ResponseRecorder, shortURL, longURL string) {
	t.Helper()
	if w.Code != 201 {
		t.Fatalf("status = %d, want 201; body %s", w.Code, w.Body)
	}
	checkHeader(t, w, "Content-Type", "application/json")
	checkHeader(t, w, "X-Content-Type-Options", "nosniff")
	var got struct{ ShortURL, LongURL string }
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.ShortURL != shortURL || got.LongURL != longURL {
		t.Errorf("got %+v, want %s and %s", got, shortURL, longURL)
	}
}

func checkError(t *testing.T, w *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	checkHeader(t, w, "Content-Type", "application/json")
	checkHeader(t, w, "X-Content-Type-Options", "nosniff")
	var got struct {
		Error struct{ Code, Message string }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("body %q: %v", w.Body, err)
	}
	if w.Code != status || got.Error.Code != code || got.Error.Message == "" {
		t.Errorf("got %d %+v, want %d %s with a message", w.Code, got.Error, status, code)
	}
}

func TestForcedAliases(t *testing.T) {
	h := newTestHandler(t)
	for _, tt := range []struct {
		alias  string
		status int
		code   string
	}{
		{"taken00", 409, "alias_taken"},
		{"limit00", 429, "rate_limited"},
		{"down000", 503, "code_unavailable"},
		{"error00", 500, "internal_error"},
	} {
		t.Run(tt.alias, func(t *testing.T) {
			checkError(t, create(h, "https://example.com/", tt.alias), tt.status, tt.code)
		})
	}
	t.Run("slow000", func(t *testing.T) {
		for range 2 { // the result does not change when it is used again
			start := time.Now()
			w := create(h, "https://example.com/", "slow000")
			if d := time.Since(start); d < testDelay {
				t.Errorf("replied after %v, want at least %v", d, testDelay)
			}
			checkCreated(t, w, "http://localhost:8080/r?shortUrl=slow000", "https://example.com/")
		}
	})
}

func TestCreateAndFollow(t *testing.T) {
	h := newTestHandler(t)
	const longURL = "HTTPS://Example.com/a/../b?x=1&y=%20<z>#frag"

	// The first generated code is taken by an alias, so it is skipped.
	checkCreated(t, create(h, longURL, "0000001"), "http://localhost:8080/r?shortUrl=0000001", longURL)
	checkCreated(t, create(h, longURL, ""), "http://localhost:8080/r?shortUrl=0000002", longURL)
	checkError(t, create(h, longURL, "0000001"), 409, "alias_taken")

	w := do(h, "GET", "/r?shortUrl=0000002", "", "")
	if w.Code != 302 {
		t.Errorf("status = %d, want 302", w.Code)
	}
	checkHeader(t, w, "Location", longURL)
	checkHeader(t, w, "Cache-Control", "no-store")
	checkHeader(t, w, "X-Content-Type-Options", "nosniff")
}

func TestCreateRejects(t *testing.T) {
	h := newTestHandler(t)
	longest := "https://example.com/" + strings.Repeat("a", maxLongURL-len("https://example.com/"))
	if w := create(h, longest, ""); w.Code != 201 {
		t.Errorf("a URL of %d characters: status %d, want 201", len(longest), w.Code)
	}
	for _, longURL := range []string{
		"", "example.com", "/path", "ftp://example.com", "javascript:alert(1)", "https://", "https:///path", "https://:80/",
		"https://example.com/a b", " https://example.com", "https://example.com/é",
		"http://localhost:8080/", "https://LOCALHOST/x", longest + "a",
	} {
		t.Run("longURL "+longURL[:min(len(longURL), 30)], func(t *testing.T) {
			checkError(t, create(h, longURL, ""), 400, "invalid_long_url")
		})
	}
	for _, alias := range []string{"short", "toolong1", "has-dash", "abc def", "abcdefé", "abcdefg\n"} {
		t.Run("customURL "+alias, func(t *testing.T) {
			checkError(t, create(h, "https://example.com", alias), 400, "invalid_custom_url")
		})
	}
	valid := `{"longURL":"https://example.com"}`
	for _, tt := range []struct{ name, contentType, body string }{
		{"no content type", "", valid},
		{"wrong content type", "text/plain", valid},
		{"not JSON", "application/json", "longURL"},
		{"empty", "application/json", ""},
		{"array", "application/json", "[]"},
		{"wrong type", "application/json", `{"longURL":1}`},
		{"two values", "application/json", valid + valid},
		{"over 8 KiB", "application/json", valid + strings.Repeat(" ", maxBody)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			checkError(t, do(h, "POST", "/urls", tt.contentType, tt.body), 400, "invalid_request")
		})
	}
	t.Run("unknown fields and a charset are fine", func(t *testing.T) {
		w := do(h, "POST", "/urls", "application/json; charset=utf-8", `{"longURL":"https://example.com","x":1}`)
		if w.Code != 201 {
			t.Errorf("status = %d, want 201", w.Code)
		}
	})
}

func TestPages(t *testing.T) {
	h := newTestHandler(t)
	for _, tt := range []struct {
		target, file string
		status       int
	}{
		{"/", "index.html", 200},
		{"/r?shortUrl=missing", "not-found.html", 404},
		{"/r?shortUrl=bad", "not-found.html", 404},
		{"/r", "not-found.html", 404},
	} {
		t.Run(tt.target, func(t *testing.T) {
			w := do(h, "GET", tt.target, "", "")
			want, err := web.Files.ReadFile(tt.file)
			if err != nil {
				t.Fatal(err)
			}
			if w.Code != tt.status || w.Body.String() != string(want) {
				t.Errorf("status %d, want %d with %s", w.Code, tt.status, tt.file)
			}
			checkHeader(t, w, "Content-Type", "text/html; charset=utf-8")
			checkHeader(t, w, "Content-Security-Policy", csp)
			checkHeader(t, w, "X-Content-Type-Options", "nosniff")
			if tt.status == 404 {
				checkHeader(t, w, "Cache-Control", "no-store")
			}
		})
	}
}

func TestStaticAndHealth(t *testing.T) {
	h := newTestHandler(t)
	for _, tt := range []struct {
		target      string
		status      int
		contentType string
	}{
		{"/static/app.js", 200, "text/javascript; charset=utf-8"},
		{"/static/style.css", 200, "text/css; charset=utf-8"},
		{"/static/icon.svg", 200, "image/svg+xml"},
		{"/static/missing.js", 404, "text/plain; charset=utf-8"},
		{"/static/", 404, "text/plain; charset=utf-8"},
		{"/healthz", 200, "text/plain; charset=utf-8"},
	} {
		t.Run(tt.target, func(t *testing.T) {
			w := do(h, "GET", tt.target, "", "")
			if w.Code != tt.status {
				t.Errorf("status = %d, want %d", w.Code, tt.status)
			}
			checkHeader(t, w, "Content-Type", tt.contentType)
			checkHeader(t, w, "X-Content-Type-Options", "nosniff")
		})
	}
	if got := do(h, "GET", "/healthz", "", "").Body.String(); got != "ok" {
		t.Errorf("/healthz body = %q, want ok", got)
	}
}
