package httpx_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/httpx"
)

func ready(t *testing.T, h *httpx.Health) (int, httpx.ReadyBody) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.Ready(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	var body httpx.ReadyBody
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	return rec.Code, body
}

func ok(context.Context) error { return nil }

func TestHealth_LiveAlwaysOK(t *testing.T) {
	h := httpx.NewHealth(time.Second, httpx.Check{Name: "db", Run: func(context.Context) error { return errors.New("down") }})
	rec := httptest.NewRecorder()

	h.Live(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"status":"ok"}`, rec.Body.String())
}

func TestHealth_ReadyWithNoChecks(t *testing.T) {
	code, body := ready(t, httpx.NewHealth(time.Second))

	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "ready", body.Status)
}

func TestHealth_ReadyWhenAllChecksPass(t *testing.T) {
	h := httpx.NewHealth(time.Second, httpx.Check{Name: "db", Run: ok}, httpx.Check{Name: "redis", Run: ok})

	code, body := ready(t, h)

	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, map[string]string{"db": "ok", "redis": "ok"}, body.Checks)
}

func TestHealth_NotReadyWhenAnyCheckFails(t *testing.T) {
	h := httpx.NewHealth(time.Second,
		httpx.Check{Name: "db", Run: ok},
		httpx.Check{Name: "redis", Run: func(context.Context) error { return errors.New("connection refused") }},
	)

	code, body := ready(t, h)

	assert.Equal(t, http.StatusServiceUnavailable, code)
	assert.Equal(t, "not_ready", body.Status)
	assert.Equal(t, "ok", body.Checks["db"])
	assert.Equal(t, "connection refused", body.Checks["redis"])
}

func TestHealth_SlowCheckTimesOut(t *testing.T) {
	h := httpx.NewHealth(20*time.Millisecond, httpx.Check{Name: "slow", Run: func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}})

	start := time.Now()
	code, body := ready(t, h)

	assert.Less(t, time.Since(start), time.Second)
	assert.Equal(t, http.StatusServiceUnavailable, code)
	assert.Equal(t, context.DeadlineExceeded.Error(), body.Checks["slow"])
}

func TestHealth_DrainingIsNotReady(t *testing.T) {
	h := httpx.NewHealth(time.Second, httpx.Check{Name: "db", Run: ok})
	h.SetDraining()

	code, body := ready(t, h)

	assert.Equal(t, http.StatusServiceUnavailable, code)
	assert.Equal(t, "draining", body.Status)
}
