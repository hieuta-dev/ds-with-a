// Package httpapi serves the HTTP API described in specs/contracts/openapi.yaml.
package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"runtime/debug"
	"time"

	"shorturl/internal/shortener"
)

const (
	maxBody         = 8 << 10
	databaseTimeout = 3 * time.Second

	contentSecurityPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'"
)

// Links is the business logic behind the API. *shortener.Service implements it.
type Links interface {
	Create(ctx context.Context, longURL, customURL string) (code string, err error)
	Resolve(ctx context.Context, code string) (longURL string, err error)
}

type server struct {
	links    Links
	baseURL  string
	pages    fs.FS
	home     []byte
	notFound []byte
	log      *slog.Logger
}

// New returns the handler for every route. baseURL is the public origin without
// a trailing slash; pages is web.Files.
func New(links Links, baseURL string, pages fs.FS, log *slog.Logger) (http.Handler, error) {
	home, err := fs.ReadFile(pages, "index.html")
	if err != nil {
		return nil, fmt.Errorf("httpapi: %w", err)
	}
	notFound, err := fs.ReadFile(pages, "not-found.html")
	if err != nil {
		return nil, fmt.Errorf("httpapi: %w", err)
	}
	s := &server{links: links, baseURL: baseURL, pages: pages, home: home, notFound: notFound, log: log}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.getHome)
	mux.HandleFunc("GET /static/{file...}", s.getStatic)
	mux.HandleFunc("POST /urls", s.createLink)
	mux.HandleFunc("GET /r", s.followLink)
	mux.HandleFunc("GET /healthz", getHealth)
	return s.middleware(mux), nil
}

// middleware adds the security headers and turns a panic into a 500. The
// Content-Security-Policy is required on HTML and harmless on everything else.
func (s *server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", contentSecurityPolicy)
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if v == http.ErrAbortHandler {
				panic(v)
			}
			s.log.Error("panic", "method", r.Method, "path", r.URL.Path, "error", fmt.Sprint(v), "stack", string(debug.Stack()))
			writeError(w, http.StatusInternalServerError, "internal_error", "internal error")
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *server) getHome(w http.ResponseWriter, _ *http.Request) {
	writeBody(w, http.StatusOK, "text/html; charset=utf-8", s.home)
}

func (s *server) getStatic(w http.ResponseWriter, r *http.Request) {
	name := "static/" + r.PathValue("file")
	// Directories are "not found" rather than listed.
	if info, err := fs.Stat(s.pages, name); err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	http.ServeFileFS(w, r, s.pages, name)
}

func getHealth(w http.ResponseWriter, _ *http.Request) {
	writeBody(w, http.StatusOK, "text/plain; charset=utf-8", []byte("ok"))
}

func (s *server) createLink(w http.ResponseWriter, r *http.Request) {
	longURL, customURL, err := readCreateRequest(w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), databaseTimeout)
	defer cancel()
	code, err := s.links.Create(ctx, longURL, customURL)
	switch {
	case err == nil:
		writeJSON(w, http.StatusCreated, createResponse{
			ShortURL: s.baseURL + "/r?shortUrl=" + code,
			LongURL:  longURL,
		})
	case errors.Is(err, shortener.ErrInvalidLongURL):
		writeError(w, http.StatusBadRequest, "invalid_long_url",
			"longURL must be an absolute http or https URL of at most 2048 printable ASCII characters, and not on this site")
	case errors.Is(err, shortener.ErrInvalidCustomURL):
		writeError(w, http.StatusBadRequest, "invalid_custom_url", "customURL must be exactly 7 letters or digits")
	case errors.Is(err, shortener.ErrAliasTaken):
		writeError(w, http.StatusConflict, "alias_taken", "customURL is already in use")
	case errors.Is(err, shortener.ErrUnavailable):
		s.log.Error("could not create link", "error", err)
		writeError(w, http.StatusServiceUnavailable, "code_unavailable", "could not create a link right now")
	default:
		s.log.Error("unexpected error creating link", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "internal error")
	}
}

// readCreateRequest returns the two fields, "" for a missing one. Its errors are
// safe to show to the client.
func readCreateRequest(w http.ResponseWriter, r *http.Request) (longURL, customURL string, err error) {
	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mediaType != "application/json" {
		return "", "", errors.New("Content-Type must be application/json")
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		if tooLarge := (*http.MaxBytesError)(nil); errors.As(err, &tooLarge) {
			return "", "", errors.New("body must be at most 8 KiB")
		}
		return "", "", errors.New("could not read the body")
	}
	// A map, because decoding into a struct would also match "longurl".
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil || fields == nil {
		return "", "", errors.New("body must be a JSON object")
	}
	for name, dst := range map[string]*string{"longURL": &longURL, "customURL": &customURL} {
		if raw, ok := fields[name]; ok && json.Unmarshal(raw, dst) != nil {
			return "", "", fmt.Errorf("%s must be a string", name)
		}
	}
	return longURL, customURL, nil
}

func (s *server) followLink(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), databaseTimeout)
	defer cancel()
	longURL, err := s.links.Resolve(ctx, r.URL.Query().Get("shortUrl"))
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case err == nil:
		// Not http.Redirect, which can rewrite the URL.
		w.Header().Set("Location", longURL)
		w.WriteHeader(http.StatusFound)
	case errors.Is(err, shortener.ErrNotFound):
		writeBody(w, http.StatusNotFound, "text/html; charset=utf-8", s.notFound)
	default:
		s.log.Error("could not resolve link", "error", err)
		writeBody(w, http.StatusServiceUnavailable, "text/plain; charset=utf-8",
			[]byte("This link can't be opened right now. Please try again in a moment.\n"))
	}
}

type createResponse struct {
	ShortURL string `json:"shortURL"`
	LongURL  string `json:"longURL"`
}

type errorResponse struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, errorResponse{errorDetail{code, message}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false) // keep "&" in URLs readable
	if err := enc.Encode(v); err != nil {
		panic(err) // only structs of strings are passed in
	}
	writeBody(w, status, "application/json", buf.Bytes())
}

func writeBody(w http.ResponseWriter, status int, contentType string, body []byte) {
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(status)
	w.Write(body) // an error means the client has gone
}
