package httpx

import (
	"context"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

// Check is one readiness check, such as "can we reach Postgres".
type Check struct {
	Name string
	Run  func(ctx context.Context) error
}

// Health serves the liveness and readiness endpoints.
//
//   - /healthz (Live) answers 200 while the process can serve HTTP at all.
//     An orchestrator restarts the process when it fails.
//   - /readyz (Ready) answers 200 only when every dependency check passes
//     and the server is not shutting down. A load balancer stops sending
//     traffic while it fails.
type Health struct {
	checks   []Check
	timeout  time.Duration
	draining atomic.Bool
}

// NewHealth returns a Health whose checks each get timeout to finish.
// Checks are added at startup, before the server starts.
func NewHealth(timeout time.Duration, checks ...Check) *Health {
	return &Health{checks: checks, timeout: timeout}
}

// SetDraining makes Ready fail from now on, so traffic moves away from an
// instance that is shutting down. Safe to call from any goroutine.
func (h *Health) SetDraining() {
	h.draining.Store(true)
}

// Live always answers 200: if this handler runs, the process is serving.
func (h *Health) Live(w http.ResponseWriter, _ *http.Request) {
	_ = WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// ReadyBody is the JSON shape returned by Ready.
type ReadyBody struct {
	Status string            `json:"status"`
	Checks map[string]string `json:"checks,omitempty"`
}

// Ready runs every check concurrently and answers 200 if all pass, 503
// otherwise. Each check result is "ok" or its error text. The endpoint is
// internal (not under /api), so error text is acceptable here.
func (h *Health) Ready(w http.ResponseWriter, r *http.Request) {
	if h.draining.Load() {
		_ = WriteJSON(w, http.StatusServiceUnavailable, ReadyBody{Status: "draining"})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()

	results := make(map[string]string, len(h.checks))
	var (
		mu sync.Mutex
		wg sync.WaitGroup
	)
	ready := true
	for _, c := range h.checks {
		wg.Go(func() {
			result := "ok"
			if err := c.Run(ctx); err != nil {
				result = err.Error()
			}
			mu.Lock()
			defer mu.Unlock()
			results[c.Name] = result
			if result != "ok" {
				ready = false
			}
		})
	}
	wg.Wait()

	status, body := http.StatusOK, ReadyBody{Status: "ready", Checks: results}
	if !ready {
		status, body.Status = http.StatusServiceUnavailable, "not_ready"
	}
	_ = WriteJSON(w, status, body)
}
