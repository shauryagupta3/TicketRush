// Command api runs the TicketRush HTTP server (and, from step 25, the
// WebSocket endpoint). It reads its settings from environment variables
// (see .env.example), refuses to start if the database is unreachable, and
// stops gracefully on Ctrl+C or SIGTERM.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/shauryagupta3/TicketRush/backend/internal/apigen"
	"github.com/shauryagupta3/TicketRush/backend/internal/auth"
	"github.com/shauryagupta3/TicketRush/backend/internal/events"
	"github.com/shauryagupta3/TicketRush/backend/internal/inventory"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/config"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/db"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/httpx"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/logging"
	"github.com/shauryagupta3/TicketRush/backend/internal/venues"
)

const (
	// readinessTimeout bounds each /readyz dependency check.
	readinessTimeout = 2 * time.Second
	// passwordQueueWait is how long a login waits for a free password-hashing
	// slot before answering SERVICE_BUSY.
	passwordQueueWait = 2 * time.Second
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "api:", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("invalid configuration:\n%w", err)
	}
	logger := logging.New(os.Stdout, cfg.Log.Level, cfg.Log.Format)

	return serve(ctx, cfg, logger, nil)
}

// serve builds the API and serves it until ctx is cancelled. onListen, if not
// nil, receives the bound address; tests listen on port 0 and need to know
// which port they got.
func serve(ctx context.Context, cfg config.Config, logger *slog.Logger, onListen func(net.Addr)) error {
	database, err := db.Open(ctx, cfg.DB, "ticketrush-api")
	if err != nil {
		return err
	}
	// Runs after Serve returns, i.e. after in-flight requests have finished.
	defer database.Close()

	health := httpx.NewHealth(readinessTimeout,
		httpx.Check{Name: "postgres", Run: database.Ping},
	)

	doc, err := apigen.GetSpec()
	if err != nil {
		return fmt.Errorf("load embedded OpenAPI spec: %w", err)
	}
	authSvc := auth.NewService(database,
		auth.NewHasher(auth.DefaultPasswordParams, 2*runtime.GOMAXPROCS(0), passwordQueueWait),
		auth.NewTokenIssuer(cfg.Auth.JWTSecret, cfg.Auth.AccessTokenTTL, time.Now),
		cfg.Auth, logger)
	// No SeatAvailability yet: the inventory module provides it in step 09.
	// Until then no event is reported SOLD_OUT.
	eventsSvc := events.NewService(database, nil, logger)

	api := server{
		metaHandler:   metaHandler{environment: cfg.Env, now: time.Now},
		authHandler:   auth.NewHandler(authSvc, cfg.Auth.CookieSecure),
		venuesHandler: venues.NewHandler(venues.NewService(database, logger)),
		eventsHandler: events.NewHandler(eventsSvc),
		// The publish response is rendered by an interim reader until the
		// events handler (step 08) is merged; then pass the events handler
		// here and delete events/publish_detail.go.
		publishHandler:   events.NewPublishHandler(events.NewPublishService(database, logger), events.NewInterimEventDetails(database)),
		inventoryHandler: inventory.NewHandler(inventory.NewService(database)),
	}
	handler, err := newHandler(handlerDeps{
		logger:       logger,
		health:       health,
		doc:          doc,
		api:          api,
		verifier:     authSvc,
		maxBodyBytes: cfg.HTTP.MaxBodyBytes,
	})
	if err != nil {
		return err
	}

	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: cfg.HTTP.ReadHeaderTimeout,
		ReadTimeout:       cfg.HTTP.ReadTimeout,
		WriteTimeout:      cfg.HTTP.WriteTimeout,
		IdleTimeout:       cfg.HTTP.IdleTimeout,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}

	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", cfg.HTTP.Addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.HTTP.Addr, err)
	}
	logger.InfoContext(ctx, "api listening",
		slog.String("addr", ln.Addr().String()),
		slog.String("env", cfg.Env))
	if onListen != nil {
		onListen(ln.Addr())
	}

	return httpx.Serve(ctx, srv, ln, cfg.HTTP.ShutdownTimeout, health.SetDraining, logger)
}
