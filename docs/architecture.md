# Architecture

How the pieces fit together. This page grows with every step; the spec ([spec.md](spec.md)) is the source of truth for behaviour, this page is the map of the code.

## 1. Processes

```
                 ┌──────────────┐
 browser ───────►│  frontend    │  Vite dev server / static files
                 └──────┬───────┘
                        │ HTTP, later WebSocket
                 ┌──────▼───────┐        ┌────────────┐
                 │     api      │───────►│ PostgreSQL │  (step 03)
                 │  cmd/api     │───────►│   Redis    │  (later)
                 └──────────────┘        └────────────┘
```

Built so far: **api** (step 02). Still to come: **worker** (step 13), **mockgateway** (step 17), **seed** (step 07), **invcheck** (step 14). See spec 4.1 for the full picture.

## 2. Code layout

```
backend/
  cmd/api/                 main.go (startup, shutdown), routes.go (every route + global middleware)
  internal/platform/
    apperr/                the error type business code returns
    config/                settings from environment variables
    logging/               slog setup + per-request attributes in the context
    httpx/                 middleware, router, JSON, error responses, health, graceful shutdown
  internal/<module>/       business modules (doc.go only until their step)
```

Dependency direction: `cmd/*` → modules → `platform/*`. Platform packages never import modules. Modules never import each other's repos (spec 4.2).

## 3. Life of an HTTP request

```
client
  │
  ▼
http.Server            timeouts: header 5 s, read 15 s, write 30 s, idle 60 s
  │
  ▼
RequestID              keep a safe X-Request-ID or create a UUIDv7; put it in the
  │                    context, the response header and every log line
  ▼
AccessLog              start the clock; after the response: one log line with
  │                    method, path, route pattern, status, bytes, duration
  ▼
Recover                a panic becomes a logged error + 500 INTERNAL
  │
  ▼
Router                 match "METHOD /path"; record the pattern; unknown path →
  │                    404 NOT_FOUND, wrong method → 405 METHOD_NOT_ALLOWED (JSON)
  ▼
group middleware       e.g. authentication for /api/v1 (step 05)
  │
  ▼
handler                DecodeJSON → service → WriteJSON, or WriteError(err)
```

Errors flow back as values: a service returns an `*apperr.Error` (or any error), the handler calls `httpx.WriteError`, which picks the HTTP status from the error's kind and writes the JSON error body (spec 16.3). Details: [modules/platform.md](modules/platform.md).

## 4. Startup and shutdown of `api`

1. Read and validate configuration; exit with every problem listed if invalid.
2. Build the logger, health checks, router and middleware.
3. Listen on `HTTP_ADDR` and serve.
4. On Ctrl+C or SIGTERM: mark the instance as draining (`/readyz` → 503), stop accepting connections, let in-flight requests finish (up to `HTTP_SHUTDOWN_TIMEOUT`), exit.

Why and how: [learn/graceful-shutdown.md](learn/graceful-shutdown.md).
