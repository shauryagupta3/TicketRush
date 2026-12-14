# Module: platform

Shared infrastructure with no business rules. Every other module builds on it.

| Package | Purpose | Added |
|---|---|---|
| `platform/apperr` | Error type business code returns | step 02 |
| `platform/config` | Settings from environment variables | step 02 |
| `platform/logging` | slog logger + per-request log attributes | step 02 |
| `platform/httpx` | HTTP middleware, router, JSON, errors, health, shutdown | step 02 |
| `platform/db` | Postgres pool, transactions | step 03 |

---

## apperr — errors clients may see

An `*apperr.Error` has:

| Field | Meaning |
|---|---|
| `Kind` | What sort of failure (Invalid, NotFound, Conflict, Unavailable, ...). Decides the HTTP status |
| `Code` | Stable name from spec 16.3, e.g. `SEAT_UNAVAILABLE`. Clients branch on this |
| `Message` | Safe to show a user |
| `Details` | Structured extras, e.g. `{"seats": [41, 42]}` |
| `RetryAfter` | Sent as the `Retry-After` header when positive |
| cause (private) | The underlying error, for logs only; never sent |

**Defining a module error** (in the module's `errors.go`, from step 05 on):

```go
var ErrSeatUnavailable = apperr.New(apperr.Conflict, "SEAT_UNAVAILABLE", "Some seats are no longer available.")
```

**Returning it with details:**

```go
return ErrSeatUnavailable.WithDetails(map[string]any{"seats": taken})
```

**Checking it** works after copies and wrapping, because `Is` compares codes:

```go
if errors.Is(err, inventory.ErrSeatUnavailable) { ... }
```

Shared errors: `ErrValidation`, `ErrUnauthenticated`, `ErrForbidden`, `ErrNotFound`, `ErrMethodNotAllowed`, `ErrTooLarge`, `ErrUnsupportedMediaType`, `ErrRateLimited`, `ErrServiceBusy`, `ErrInternal`, and `FieldErrors(map)` for per-field validation messages.

Why a separate package from `httpx`: business code must not know about HTTP. The same errors will be returned by worker jobs, which have no HTTP at all.

## config — settings

`config.Load()` reads environment variables into a `Config` struct (library: caarlos0/env), applies defaults, then `Validate()` reports **every** invalid setting at once. Every variable with its default is in `.env.example`.

Behaviour worth knowing:
- An empty variable (`HTTP_ADDR=`) counts as unset, so its default applies.
- `LOG_FORMAT` empty means text in development and JSON elsewhere.
- Tests use `config.LoadFrom(map)` instead of touching real environment variables.

## logging — structured logs

- `logging.New(w, level, format)` returns a `*slog.Logger` (JSON or text).
- `logging.With(ctx, attrs...)` stores attributes in a context; every record logged with that context (`logger.InfoContext(ctx, ...)`) gets them automatically. This is how `request_id` reaches every line of a request without being passed by hand; later steps add `user_id`, `hold_id`, `order_id` the same way.
- Loggers are passed into constructors; there is no global logger.

## httpx — HTTP plumbing

| File | What it gives you |
|---|---|
| `middleware.go` | `Middleware` type, `Chain(h, mws...)` (first = outermost) |
| `requestid.go` | `RequestID()` middleware, `RequestIDFrom(ctx)` |
| `accesslog.go` | `AccessLog(logger, quietRoutes...)`, `RouteFrom(ctx)` |
| `recover.go` | `Recover(logger)` |
| `router.go` | `NewRouter`, `Group(prefix, mws...)`, `Handle`, `HandleFunc` |
| `json.go` | `DecodeJSON(w, r, maxBytes, &dst)`, `WriteJSON(w, status, v)` |
| `errors.go` | `WriteError(w, r, logger, err)`, `StatusOf(kind)`, `ErrorBody` |
| `health.go` | `NewHealth(timeout, checks...)`, `Live`, `Ready`, `SetDraining` |
| `serve.go` | `Serve(ctx, srv, ln, timeout, onShutdown, logger)` |

### Writing a handler (pattern for every later step)

```go
func (h *Handler) createThing(w http.ResponseWriter, r *http.Request) {
    var req createThingRequest
    if err := httpx.DecodeJSON(w, r, h.maxBody, &req); err != nil {
        httpx.WriteError(w, r, h.logger, err)
        return
    }
    thing, err := h.svc.CreateThing(r.Context(), req.Name)
    if err != nil {
        httpx.WriteError(w, r, h.logger, err)
        return
    }
    _ = httpx.WriteJSON(w, http.StatusCreated, thing)
}
```

### Rules the package enforces

| Rule | Where |
|---|---|
| Error kinds become HTTP statuses in one place only | `StatusOf` |
| A non-`apperr` error is always sent as `500 INTERNAL`; its text never reaches the client | `WriteError` |
| An unexpected error is logged exactly once, where it becomes a response | `WriteError` logs 5xx errors that carry a cause; `Recover` logs panics |
| Request bodies are JSON, at most `HTTP_MAX_BODY_BYTES`, one value, no unknown fields | `DecodeJSON` |
| Unknown routes and wrong methods answer in the API error format | `Router.ServeHTTP` |
| Logs and (later) metrics use the route pattern, not the raw path | `RouteFrom` |
| Client-supplied request IDs are kept only if 1–64 safe characters | `RequestID` |

### Router details

The standard library `ServeMux` (Go 1.22+) matches `"GET /events/{id}"` patterns and fills `r.PathValue("id")`. `Router` adds:
- **Groups:** `api := router.Group("/api/v1", auth)`; `org := api.Group("/org", requireOrganizer)`. Middleware stacks: parent's first.
- **Route recording** for `RouteFrom` and the access log.
- **JSON 404/405:** when nothing matches, the router asks `ServeMux` what it would do (it knows the allowed methods), captures that, and answers with the API error format, keeping the `Allow` header. Redirects (e.g. `/docs` → `/docs/`) pass through unchanged.

### Health endpoints

| Endpoint | Answers 200 when | Used by |
|---|---|---|
| `GET /healthz` | The process is serving HTTP | Restart decisions (liveness) |
| `GET /readyz` | Every check passes and the instance is not shutting down | Load balancer routing (readiness) |

Checks run concurrently, each with a 2 s timeout. The database check is added in step 03, Redis later. Both endpoints log at debug level only.

## Known limits

- On Windows the monotonic clock advances once per timer tick, so very fast requests log `duration_ms: 0`. Linux (CI, deployment) has nanosecond resolution.
- `http.Server.WriteTimeout` (30 s) also applies to long-lived connections; the WebSocket step (25) must clear deadlines on upgraded connections.
- `Shutdown` does not end long-lived WebSocket connections by itself; step 25 registers a shutdown hook for them.
