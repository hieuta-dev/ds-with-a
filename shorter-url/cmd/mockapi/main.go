// Command mockapi serves the web pages with a mock of the API in
// specs/contracts/openapi.yaml. It is for development only: links live in
// memory, and some aliases force a result (see specs/frontend.md).
package main

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"shorturl/web"
)

const (
	maxBody    = 8 << 10
	maxLongURL = 2048
	csp        = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'"
)

var (
	codePattern    = regexp.MustCompile(`^[0-9A-Za-z]{7}$`)
	longURLPattern = regexp.MustCompile(`^[!-~]+$`)
)

type apiError struct {
	status        int
	code, message string
}

var (
	errInvalidRequest   = apiError{400, "invalid_request", "the request must be a JSON object of at most 8 KiB"}
	errInvalidLongURL   = apiError{400, "invalid_long_url", "longURL must be an absolute http or https URL"}
	errInvalidCustomURL = apiError{400, "invalid_custom_url", "customURL must be exactly 7 letters or numbers"}
	errAliasTaken       = apiError{409, "alias_taken", "customURL is already in use"}
)

// forcedErrors and slowAlias are the aliases listed in specs/frontend.md.
var forcedErrors = map[string]apiError{
	"taken00": errAliasTaken,
	"limit00": {429, "rate_limited", "too many requests"},
	"down000": {503, "code_unavailable", "could not create a link right now"},
	"error00": {500, "internal_error", "internal error"},
}

const slowAlias = "slow000"

type server struct {
	baseURL   string // public origin, without a trailing slash
	ownHost   string // hostname of baseURL
	slowDelay time.Duration

	mu     sync.Mutex
	links  map[string]string // short code to long URL
	lastID uint64
}

func newServer(baseURL string, slowDelay time.Duration) (*server, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, err
	}
	return &server{baseURL: baseURL, ownHost: u.Hostname(), slowDelay: slowDelay, links: map[string]string{}}, nil
}

func (s *server) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		servePage(w, http.StatusOK, "index.html")
	})
	mux.HandleFunc("GET /static/{file}", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFileFS(w, r, web.Files, "static/"+r.PathValue("file"))
	})
	mux.HandleFunc("POST /urls", s.createLink)
	mux.HandleFunc("GET /r", s.followLink)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		io.WriteString(w, "ok")
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		mux.ServeHTTP(w, r)
	})
}

func servePage(w http.ResponseWriter, status int, name string) {
	page, err := web.Files.ReadFile(name)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", csp)
	w.WriteHeader(status)
	w.Write(page)
}

func (s *server) createLink(w http.ResponseWriter, r *http.Request) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeError(w, errInvalidRequest)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		writeError(w, errInvalidRequest)
		return
	}
	var req struct {
		LongURL   string `json:"longURL"`
		CustomURL string `json:"customURL"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, errInvalidRequest)
		return
	}
	if !s.validLongURL(req.LongURL) {
		writeError(w, errInvalidLongURL)
		return
	}
	if req.CustomURL != "" && !codePattern.MatchString(req.CustomURL) {
		writeError(w, errInvalidCustomURL)
		return
	}
	if e, ok := forcedErrors[req.CustomURL]; ok {
		writeError(w, e)
		return
	}
	if req.CustomURL == slowAlias {
		select {
		case <-time.After(s.slowDelay):
		case <-r.Context().Done():
			return
		}
	}

	code, ok := s.save(req.CustomURL, req.LongURL)
	if !ok {
		writeError(w, errAliasTaken)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{
		"shortURL": s.baseURL + "/r?shortUrl=" + code,
		"longURL":  req.LongURL,
	})
}

func (s *server) validLongURL(raw string) bool {
	if len(raw) > maxLongURL || !longURLPattern.MatchString(raw) {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") &&
		u.Hostname() != "" && !strings.EqualFold(u.Hostname(), s.ownHost)
}

// save stores a link under alias, or under the next free code if alias is
// empty. It reports false if the alias is taken. slowAlias is never taken, so
// that it can be used again and again.
func (s *server) save(alias, longURL string) (code string, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	code = alias
	if alias == "" {
		for taken := true; taken; _, taken = s.links[code] {
			s.lastID++
			code = encode(s.lastID)
		}
	} else if _, taken := s.links[alias]; taken && alias != slowAlias {
		return "", false
	}
	s.links[code] = longURL
	return code, true
}

// encode returns id in base62, padded to 7 characters.
func encode(id uint64) string {
	const alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	var code [7]byte
	for i := len(code) - 1; i >= 0; i-- {
		code[i] = alphabet[id%62]
		id /= 62
	}
	return string(code[:])
}

func (s *server) followLink(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	longURL, ok := s.links[r.URL.Query().Get("shortUrl")]
	s.mu.Unlock()

	w.Header().Set("Cache-Control", "no-store")
	if !ok {
		servePage(w, http.StatusNotFound, "not-found.html")
		return
	}
	// Not http.Redirect, which can rewrite the URL.
	w.Header().Set("Location", longURL)
	w.WriteHeader(http.StatusFound)
}

func writeError(w http.ResponseWriter, e apiError) {
	writeJSON(w, e.status, map[string]any{
		"error": map[string]string{"code": e.code, "message": e.message},
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	// Reachable from this computer only.
	addr := net.JoinHostPort("localhost", port)
	s, err := newServer("http://"+addr, 3*time.Second)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("mock API and web pages at %s", s.baseURL)
	if err := http.ListenAndServe(addr, s.handler()); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
