# Module: platform

Shared infrastructure with no business rules. Every other module builds on it.

| Package | Purpose | Added |
|---|---|---|
| `platform/apperr` | Error type business code returns | step 02 |
| `platform/config` | Settings from environment variables | step 02 |
| `platform/logging` | slog logger + per-request log attributes | step 02 |
| `platform/httpx` | HTTP middleware, router, JSON, errors, health, shutdown | step 02 |
| `platform/db` | Postgres pool, session timeouts, transactions, constraint helpers | step 03 |
| `platform/dbtest` | A fresh migrated Postgres database per integration test | step 03 |
| `platform/oapi` | Request validation against the OpenAPI spec, strict-server error handlers, response checks for contract tests | step 04 |
| `platform/buildinfo` | Version, git commit and Go version of the running binary | step 04 |
| `platform/identity` | The authenticated caller (principal) in the request context; role checks | step 05 |

Related, outside `internal/platform`: `backend/db/migrations` (SQL files + runner), `backend/db/queries` (sqlc input), `backend/cmd/migrate`.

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
| `gzip.go` | `Gzip(minBytes)`: response compression (step 09) |
| `etag.go` | `ETagMatch(ifNoneMatch, etag)`: weak comparison for conditional GETs (step 09) |
| `router.go` | `NewRouter`, `Group(prefix, mws...)`, `Handle`, `HandleFunc` |
| `json.go` | `DecodeJSON(w, r, maxBytes, &dst)`, `WriteJSON(w, status, v)` |
| `errors.go` | `WriteError(w, r, logger, err)`, `StatusOf(kind)`, `ErrorBody` |
| `health.go` | `NewHealth(timeout, checks...)`, `Live`, `Ready`, `SetDraining` |
| `serve.go` | `Serve(ctx, srv, ln, timeout, onShutdown, logger)` |

### Writing a handler

**API operations (everything under `/api/v1`)** are strict handlers generated from the OpenAPI spec (step 04, [learn/contract-first-api.md](../learn/contract-first-api.md)): the request arrives validated and typed, the handler returns a typed response or an error.

```go
func (h *Handler) GetThing(ctx context.Context, req apigen.GetThingRequestObject) (apigen.GetThingResponseObject, error) {
    thing, err := h.svc.GetThing(ctx, req.Id)
    if err != nil {
        return nil, err // httpx.WriteError picks the status from the error kind
    }
    return apigen.GetThing200JSONResponse(toAPI(thing)), nil
}
```

**Routes outside the contract** (health checks, the payment webhook in step 19) are plain `http.HandlerFunc`s registered by hand and use the helpers directly:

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

### Response compression and ETags

`Gzip(1024)` sits in the global chain between `AccessLog` and `Recover` (`cmd/api/routes.go`). It compresses text and JSON bodies of 1 KB or more for clients that send `Accept-Encoding: gzip` (level 1: on a 63 KB seat snapshot, 20 KB in 0.3 ms), and leaves alone HEAD, upgrade requests, 204/206/304, bodies with their own `Content-Encoding` and non-text types. Every response gets `Vary: Accept-Encoding`. Handlers need do nothing; they must not set `Content-Length` themselves on bodies they want compressed (a declared small length is left uncompressed). Streaming handlers can flush through `http.ResponseController` as usual.

A strong `ETag` on a compressed response becomes weak (`W/"..."`), because the bytes differ. Compare `If-None-Match` with `httpx.ETagMatch`, which uses the weak comparison RFC 9110 requires, so both forms match.

### Health endpoints

| Endpoint | Answers 200 when | Used by |
|---|---|---|
| `GET /healthz` | The process is serving HTTP | Restart decisions (liveness) |
| `GET /readyz` | Every check passes and the instance is not shutting down | Load balancer routing (readiness) |

Checks run concurrently, each with a 2 s timeout. The database check is added in step 03, Redis later. Both endpoints log at debug level only.

## db — the connection pool and transactions

```go
database, err := db.Open(ctx, cfg.DB, "ticketrush-api") // pool + timeouts + ping
defer database.Close()
```

What `Open` sets on every connection: `lock_timeout`, `statement_timeout`, `idle_in_transaction_session_timeout` (from `DB_*` settings), `application_name` (visible in `pg_stat_activity`), `TimeZone=UTC`, and UTC decoding of `timestamptz` in Go.

**Single statements** go straight to the pool through the module's sqlc package:

```go
q := authdb.New(database.Pool)
user, err := q.GetUserByEmail(ctx, email)
```

**Several statements that must succeed or fail together** go through `WithTx`:

```go
err := database.WithTx(ctx, func(tx pgx.Tx) error {
    q := authdb.New(tx)        // same generated queries, inside the transaction
    // ... several q.X(ctx, ...) calls
    return nil                 // commit; any error (or panic) rolls back
})
```

`WithTx` uses READ COMMITTED (ADR-0003) and maps "too busy" failures to `SERVICE_BUSY` (see [learn/database-timeouts.md](../learn/database-timeouts.md)). Business errors returned by the function come back unchanged.

**Recognising constraint violations** by name, so a module can turn them into business errors:

```go
if db.IsUniqueViolation(err, "users_email_lower_key") {
    return ErrEmailTaken
}
```

Also `IsCheckViolation`, `IsForeignKeyViolation`, `IsNoRows`.

## dbtest — databases for integration tests

`dbtest.Open(t)` gives a test its own freshly migrated database (cloned from a template in a testcontainers Postgres) and closes it afterwards; `dbtest.Config(t)` + `dbtest.OpenWith(t, cfg)` when the test needs other pool settings; `dbtest.EmptyURL(t)` for an unmigrated database. Skipped under `go test -short`. Details: [learn/integration-tests.md](../learn/integration-tests.md).

## oapi — the OpenAPI contract at runtime

| Function | Use |
|---|---|
| `RequestValidator(doc, maxBody, logger)` | Middleware put on every spec operation by `cmd/api/routes.go`: body size limit, then kin-openapi validation; violations → `VALIDATION_FAILED` with `details.fields`, wrong content type → 415, too large → 413 |
| `RequestErrorHandler`, `ResponseErrorHandler` | Plug the generated strict server into `httpx.WriteError` |
| `BaseURL(doc)` | `/api/v1`, from the spec's `servers` |
| `ValidateResponse(ctx, doc, req, status, header, body)` | For tests: is this response allowed by the spec? Also returns whether the request matched a spec operation, so tests can insist the check ran |

Field keys in `details.fields`: body fields by JSON path (`seats`, `address.city`, `seats.1`), parameters as `query.limit`, `path.id`. `uuid` accepts every UUID version (kin-openapi's default only allows v1–v5); `email` uses kin-openapi's loose check (the auth module validates more).

`AuthRequirements(doc)` and `RequiresAuth(table)` turn each operation's `security` into the per-route check the auth middleware uses (unknown routes: protected).

## identity — who is calling

`identity.With(ctx, principal)` (set by the auth middleware), `identity.From(ctx)`, and `identity.Require(ctx, roles...)`, which returns `UNAUTHENTICATED` or `FORBIDDEN`. Roles: `customer`, `organizer`, `admin`. Business modules use this package, never the auth module.

## httpx.Annotate — adding to the access log line

The access log wraps everything, so it cannot see facts established inside (the authenticated user). Inner layers call `httpx.Annotate(ctx, slog.String(...))` and the attributes appear on the request's `http request` line.

## buildinfo

`buildinfo.Version` ("dev" unless set with `-ldflags -X`), `buildinfo.Commit()` (short git commit, `-dirty` for uncommitted changes, `unknown` under `go run`/`go test`), `buildinfo.GoVersion()`. Served by `GET /api/v1/version`.

## Migrations and generated queries

| Thing | Where | Command |
|---|---|---|
| Schema changes | `backend/db/migrations/NNNNNN_name.{up,down}.sql` | `task migrate:new -- name`, `task migrate:up` |
| Queries of module X | `backend/db/queries/X.sql` | `task gen` |
| Generated Go for module X | `backend/internal/X/Xdb/` (do not edit) | regenerated by `task gen`; CI fails if stale |
| sqlc settings | `backend/sqlc.yaml` (one `sql:` entry per module) | |

Write a doc comment on the line after `-- name: Query :kind`; sqlc copies it onto the generated function.

## Known limits

- On Windows the monotonic clock advances once per timer tick, so very fast requests log `duration_ms: 0`. Linux (CI, deployment) has nanosecond resolution.
- `http.Server.WriteTimeout` (30 s) also applies to long-lived connections; the WebSocket step (25) must clear deadlines on upgraded connections.
- `Shutdown` does not end long-lived WebSocket connections by itself; step 25 registers a shutdown hook for them.
