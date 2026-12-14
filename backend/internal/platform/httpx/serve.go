package httpx

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"
)

// Serve runs srv on ln until ctx is cancelled (Ctrl+C or SIGTERM in
// production), then shuts down gracefully:
//
//  1. onShutdown runs (it marks the instance as draining, so /readyz fails);
//  2. the listener closes, so no new connections are accepted;
//  3. idle keep-alive connections close;
//  4. in-flight requests get up to shutdownTimeout to finish;
//  5. anything still running after that is cut off.
//
// It returns nil after a clean shutdown and an error if the server failed or
// the timeout expired. See docs/learn/graceful-shutdown.md.
func Serve(ctx context.Context, srv *http.Server, ln net.Listener, shutdownTimeout time.Duration, onShutdown func(), logger *slog.Logger) error {
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()

	select {
	case err := <-serveErr:
		// Serve only returns early on a real failure: Shutdown has not been called.
		return fmt.Errorf("http server stopped unexpectedly: %w", err)
	case <-ctx.Done():
	}

	logger.InfoContext(ctx, "shutting down", slog.Duration("timeout", shutdownTimeout))
	if onShutdown != nil {
		onShutdown()
	}

	// ctx is already cancelled; the shutdown deadline needs a live context.
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		_ = srv.Close()
		return fmt.Errorf("graceful shutdown did not finish within %s: %w", shutdownTimeout, err)
	}
	if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("http server: %w", err)
	}
	logger.InfoContext(ctx, "shutdown complete")
	return nil
}
