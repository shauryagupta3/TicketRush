package httpx_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/httpx"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/logging"
)

// startServer runs Serve on a random local port with handler h.
func startServer(t *testing.T, ctx context.Context, h http.Handler, timeout time.Duration, onShutdown func()) (addr string, done <-chan error) {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
	require.NoError(t, err)

	srv := &http.Server{Handler: h, ReadHeaderTimeout: time.Second}
	errCh := make(chan error, 1)
	go func() { errCh <- httpx.Serve(ctx, srv, ln, timeout, onShutdown, logging.Discard()) }()
	return "http://" + ln.Addr().String(), errCh
}

func get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	return http.DefaultClient.Do(req)
}

func TestServe_FinishesInFlightRequestBeforeReturning(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	started := make(chan struct{})
	release := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
		_, _ = io.WriteString(w, "finished")
	})
	drained := make(chan struct{})
	addr, done := startServer(t, ctx, h, 5*time.Second, func() { close(drained) })

	type result struct {
		body string
		err  error
	}
	resCh := make(chan result, 1)
	go func() {
		resp, err := get(context.Background(), addr+"/slow")
		if err != nil {
			resCh <- result{err: err}
			return
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		resCh <- result{body: string(b), err: err}
	}()
	<-started

	cancel() // like Ctrl+C while a request is running

	select {
	case <-drained:
	case <-time.After(2 * time.Second):
		t.Fatal("onShutdown was not called")
	}
	select {
	case err := <-done:
		t.Fatalf("Serve returned before the in-flight request finished: %v", err)
	case <-time.After(100 * time.Millisecond):
	}

	close(release)

	res := <-resCh
	require.NoError(t, res.err)
	assert.Equal(t, "finished", res.body)
	assert.NoError(t, <-done)

	resp, err := get(context.Background(), addr+"/after")
	if err == nil {
		_ = resp.Body.Close()
	}
	assert.Error(t, err, "no new connections after shutdown")
}

func TestServe_ReturnsErrorWhenShutdownTimesOut(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	started := make(chan struct{})
	stuck := make(chan struct{})
	defer close(stuck)
	h := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		close(started)
		<-stuck
	})
	addr, done := startServer(t, ctx, h, 50*time.Millisecond, nil)

	go func() {
		resp, err := get(context.Background(), addr+"/stuck")
		if err == nil {
			_ = resp.Body.Close()
		}
	}()
	<-started
	cancel()

	select {
	case err := <-done:
		assert.ErrorContains(t, err, "graceful shutdown did not finish")
	case <-time.After(2 * time.Second):
		t.Fatal("Serve did not give up after the shutdown timeout")
	}
}

func TestServe_ReturnsErrorWhenListenerFails(t *testing.T) {
	var lc net.ListenConfig
	ln, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	require.NoError(t, ln.Close()) // Serve on a closed listener fails at once

	srv := &http.Server{ReadHeaderTimeout: time.Second}
	err = httpx.Serve(context.Background(), srv, ln, time.Second, nil, logging.Discard())

	assert.ErrorContains(t, err, "http server stopped unexpectedly")
}
