package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/config"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/dbtest"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/httpx"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/logging"
)

// syncBuffer is a bytes.Buffer safe to write from the server goroutine while
// the test reads it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// TestAPI boots the real API on a random port, calls it over HTTP, then shuts
// it down the way Ctrl+C would.
func TestAPI(t *testing.T) {
	cfg, err := config.LoadFrom(map[string]string{
		"APP_ENV":      "test",
		"HTTP_ADDR":    "127.0.0.1:0",
		"DATABASE_URL": dbtest.URL(t),
	})
	require.NoError(t, err)

	var logs syncBuffer
	logger := logging.New(&logs, cfg.Log.Level, cfg.Log.Format)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	addrCh := make(chan net.Addr, 1)
	done := make(chan error, 1)
	go func() { done <- serve(ctx, cfg, logger, func(a net.Addr) { addrCh <- a }) }()

	var base string
	select {
	case a := <-addrCh:
		base = "http://" + a.String()
	case err := <-done:
		t.Fatalf("server did not start: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("server did not start in time")
	}

	t.Run("healthz", func(t *testing.T) {
		res := call(t, base+"/healthz", "")
		assert.Equal(t, http.StatusOK, res.status)
		assert.NotEmpty(t, res.header.Get(httpx.HeaderRequestID))
	})

	t.Run("readyz checks postgres", func(t *testing.T) {
		res := call(t, base+"/readyz", "")
		assert.Equal(t, http.StatusOK, res.status)
		assert.JSONEq(t, `{"status":"ready","checks":{"postgres":"ok"}}`, string(res.body))
	})

	t.Run("unknown API route is a JSON 404 with the request ID", func(t *testing.T) {
		res := call(t, base+"/api/v1/does-not-exist", "req-from-test")
		assert.Equal(t, http.StatusNotFound, res.status)
		assert.Equal(t, "req-from-test", res.header.Get(httpx.HeaderRequestID))

		var body httpx.ErrorBody
		require.NoError(t, json.Unmarshal(res.body, &body))
		assert.Equal(t, "NOT_FOUND", body.Error.Code)
		assert.Equal(t, "req-from-test", body.Error.RequestID)
	})

	cancel()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("server did not shut down")
	}

	out := logs.String()
	assert.Contains(t, out, `"msg":"api listening"`)
	assert.Contains(t, out, `"request_id":"req-from-test"`)
	assert.Contains(t, out, `"route":"unmatched"`)
	assert.Contains(t, out, `"msg":"shutdown complete"`)
}

func TestAPI_RefusesToStartWithoutDatabase(t *testing.T) {
	cfg, err := config.LoadFrom(map[string]string{
		"APP_ENV":      "test",
		"HTTP_ADDR":    "127.0.0.1:0",
		"DATABASE_URL": "postgres://u:p@127.0.0.1:1/none?sslmode=disable&connect_timeout=2",
	})
	require.NoError(t, err)

	started := false
	err = serve(context.Background(), cfg, logging.Discard(), func(net.Addr) { started = true })

	assert.ErrorContains(t, err, "connect to database")
	assert.False(t, started, "must not listen when the database is down")
}

type response struct {
	status int
	header http.Header
	body   []byte
}

// call sends a GET and returns the whole response, body already read and closed.
func call(t *testing.T, url, requestID string) response {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	require.NoError(t, err)
	if requestID != "" {
		req.Header.Set(httpx.HeaderRequestID, requestID)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return response{status: resp.StatusCode, header: resp.Header, body: body}
}
