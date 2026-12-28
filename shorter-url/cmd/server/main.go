// Command server runs the URL shortener: web pages, API and redirects.
// Its settings are described in specs/contracts/config.md.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"shorturl/internal/cache"
	"shorturl/internal/domain"
	"shorturl/internal/dynamo"
	"shorturl/internal/httpapi"
	"shorturl/internal/idcache"
	"shorturl/internal/shortener"
	"shorturl/web"
)

const shutdownTimeout = 20 * time.Second

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	if err := run(ctx, log); err != nil {
		log.Error("server failed", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, log *slog.Logger) error {
	cfg, err := loadConfig(os.Getenv)
	if err != nil {
		return fmt.Errorf("invalid settings: %w", err)
	}
	store, reserver, err := dynamo.Open(ctx, cfg.dynamo)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	handler, err := newHandler(cfg, store, reserver, log)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", ":"+strconv.Itoa(cfg.port))
	if err != nil {
		return err
	}
	return serve(ctx, ln, handler, log)
}

// newHandler connects the parts.
func newHandler(cfg config, store domain.LinkStore, reserver domain.BlockReserver, log *slog.Logger) (http.Handler, error) {
	ids, err := idcache.New(reserver, cfg.idBlockSize, log)
	if err != nil {
		return nil, err
	}
	urls, err := cache.NewLRU(cfg.urlCacheSize, cfg.urlCacheTTL)
	if err != nil {
		return nil, err
	}
	return httpapi.New(shortener.New(store, ids, urls, cfg.ownHost), cfg.baseURL, web.Files, log)
}

// serve handles requests on ln until ctx ends, then finishes the current ones.
func serve(ctx context.Context, ln net.Listener, handler http.Handler, log *slog.Logger) error {
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second, // below shutdownTimeout, so requests can always finish
		IdleTimeout:       90 * time.Second, // above the ALB's 60 seconds, so it never reuses a closed connection
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(ln) }()
	log.Info("listening", "address", ln.Addr().String())

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	log.Info("stopped")
	return nil
}
