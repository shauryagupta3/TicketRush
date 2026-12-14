# Step 02 — Platform: HTTP basics

- **Branch:** `step/02-platform-http`
- **Phase:** 1 (Platform and auth)

## Goal

A real `api` binary that starts, logs structured lines, answers health checks, returns errors in the agreed format, and shuts down without cutting off requests. Every endpoint from step 05 onwards is built on these pieces.

## What was built

| Path | Contents |
|---|---|
| `backend/internal/platform/apperr/` | `*apperr.Error` (kind, code, message, details, retry-after, private cause); shared errors; `FieldErrors` |
| `backend/internal/platform/config/` | `Config` from environment variables, defaults, validation listing every problem |
| `backend/internal/platform/logging/` | slog JSON/text logger; `With(ctx, attrs)` adds attributes to every line of a request |
| `backend/internal/platform/httpx/` | Middleware chain, request ID, access log, panic recovery, router (groups, JSON 404/405, route recording), JSON decode/encode, error responses, health checks, graceful `Serve` |
| `backend/cmd/api/` | `main.go` (config, logger, listen, serve, shutdown on Ctrl+C/SIGTERM), `routes.go` (routes and global middleware) |
| `Taskfile.yml` | `task api` |
| `.env.example` | `APP_ENV`, `LOG_LEVEL`, `LOG_FORMAT`, `HTTP_*` settings |
| `backend/.golangci.yml` | Report all issues; allow `*testing.T` before `ctx`; no request-context rule in tests |
| Docs | `architecture.md` (first version), `modules/platform.md`, `learn/graceful-shutdown.md`, spec and conventions updates |

## Decisions

| Decision | Why | Where |
|---|---|---|
| Business errors in their own package (`apperr`), HTTP status chosen only in `httpx.StatusOf` | Business code and worker jobs stay free of HTTP; one table to review | modules/platform.md |
| `apperr.Error.Is` compares codes | `errors.Is(err, ErrSeatUnavailable)` keeps working after `WithDetails`/`WithCause` copies | apperr.go |
| Unknown errors always become `500 INTERNAL`, logged once in `WriteError` | No internal text leaks; no duplicate logging up the stack | errors.go |
| Request attributes travel in the context, read by a slog handler wrapper | Every log line of a request carries `request_id` without passing loggers around | logging.go |
| Request ID: keep incoming if 1–64 safe chars, else UUIDv7 | End-to-end tracing from the frontend; no log injection | requestid.go |
| Router wraps `ServeMux`, asks it what it would do on a miss | Correct 404 vs 405 with `Allow` header, in our JSON format, without reimplementing matching | router.go |
| `/readyz` fails while draining | Load balancers stop sending traffic before the listener closes | health.go |
| Server timeouts 5 s / 15 s / 30 s / 60 s, shutdown 20 s | Slow-client protection; bounded deploys | config.go |
| Text logs in development, JSON elsewhere | Readable locally, machine-parseable everywhere else | config.go |
| New error codes `METHOD_NOT_ALLOWED` (405), `REQUEST_TOO_LARGE` (413), `UNSUPPORTED_MEDIA_TYPE` (415) | Needed by the router and JSON decoding; added to spec 16.3 | spec.md |

## How to verify

```powershell
git switch step/02-platform-http
task check
task api
```

In a second terminal:

```powershell
curl.exe -i http://localhost:8080/healthz
curl.exe -i http://localhost:8080/readyz
curl.exe -i -H "X-Request-ID: my-test-1" http://localhost:8080/api/v1/nope
curl.exe -i -X DELETE http://localhost:8080/healthz
```

Expected: 200 `{"status":"ok"}`; 200 `{"status":"ready"}`; 404 JSON error whose `request_id` is `my-test-1`; 405 with `Allow: GET, HEAD`. The API terminal shows one line per request (health checks only at `LOG_LEVEL=debug`). Press Ctrl+C: it logs `shutting down` and `shutdown complete`.

## Results when this step was built

| Check | Result |
|---|---|
| `go test ./...` | all pass |
| Coverage | apperr 100%, config 96%, httpx 91%, logging 90%, cmd/api 54% (`main`/`run` read real signals and environment) |
| Shutdown, health and API tests run 20 times | all pass (no flakiness) |
| `golangci-lint run` | 0 issues |
| Manual run of `task api` | health 200, ready 200, unknown route 404 JSON, wrong method 405 with `Allow`, request IDs in logs |

## Things that surprised me (and are now tested or documented)

- An empty environment variable takes the default (caarlos0/env behaviour), so `HTTP_ADDR=` cannot produce an empty address; `Validate` still guards configs built in code.
- Go 1.27's `ServeMux` redirects `/docs` → `/docs/` with 307 (earlier versions: 301). The router passes whatever it chooses through.
- Windows measures very short requests as 0 ms (timer-tick clock); Linux does not.

## Review checklist

- [ ] The middleware order in `cmd/api/routes.go` and its comment make sense.
- [ ] `httpx.StatusOf` matches spec 16.3.
- [ ] `WriteError` cannot leak internal error text (see `TestWriteError_UnknownErrorBecomesInternalWithoutLeakingText`).
- [ ] The handler pattern in `docs/modules/platform.md` is how you want every handler written.
- [ ] The default timeouts are acceptable.
- [ ] `docs/learn/graceful-shutdown.md` explains shutdown well enough that you could explain it in an interview.

## Known limits

- No dependency checks in `/readyz` yet (database in step 03).
- WebSocket-specific timeout and shutdown handling come in step 25.
- No metrics yet (step 34); `RouteFrom` is ready for them.

## Follow-ups

- Step 03: database pool, transactions, migrations, sqlc, testcontainers, and the `db` readiness check.
