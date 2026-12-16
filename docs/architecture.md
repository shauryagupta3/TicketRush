# Architecture

How the pieces fit together. This page grows with every step; the spec ([spec.md](spec.md)) is the source of truth for behaviour, this page is the map of the code.

## 1. Processes

```
                 ┌──────────────┐
 browser ───────►│  frontend    │  Vite dev server / static files
                 └──────┬───────┘
                        │ HTTP, later WebSocket
                 ┌──────▼───────┐        ┌────────────┐
                 │     api      │───────►│ PostgreSQL │  pool with timeouts (step 03)
                 │  cmd/api     │───────►│   Redis    │  (later)
                 └──────────────┘        └─────▲──────┘
                 ┌──────────────┐              │
                 │   migrate    │──────────────┘  applies backend/db/migrations
                 └──────────────┘
```

Built so far: **api** (step 02, database from step 03), **migrate** (step 03), **seed** (step 07: demo users and venues through the module services; step 09: demo events). Still to come: **worker** (step 13), **mockgateway** (step 17), **invcheck** (step 14). See spec 4.1 for the full picture.

## 2. Code layout

```
backend/
  api/openapi.yaml         the API contract (ADR-0011); oapi-codegen.yaml configures Go generation
  cmd/api/                 main.go (startup, shutdown), routes.go (routes + global middleware),
                           server.go (implements every spec operation by embedding module handlers)
  internal/apigen/         generated from the spec (types, strict server, embedded spec) + spec lint tests
  cmd/migrate/             up / down / version / force
  cmd/seed/                `seed demo`: demo users, venues and events, idempotent (runbook "Demo data")
  db/migrations/           NNNNNN_*.up.sql / .down.sql, embedded into Go
  db/queries/              <module>.sql, input for sqlc
  sqlc.yaml                one generated package per module
  internal/platform/
    apperr/                the error type business code returns
    config/                settings from environment variables
    logging/               slog setup + per-request attributes in the context
    httpx/                 middleware, router, JSON, error responses, health, graceful shutdown
    db/                    connection pool, session timeouts, WithTx, constraint helpers
    dbtest/                a fresh migrated database per integration test
    oapi/                  request validation, contract checks, per-route auth requirements
    buildinfo/             version, commit, Go version
    identity/              the authenticated caller in the request context
  internal/auth/           accounts, login, refresh rotation, bearer middleware (modules/auth.md)
  internal/venues/         venue import, layouts (modules/venues.md)
  internal/events/         drafts, tiers, search, derived sale state, publish, seat map
                           (modules/events.md); reads the venue tables, never writes them
  internal/inventory/      event seats: status snapshot, sold out (modules/inventory.md)
  internal/seatfixture/    SQL fixtures for tests: venues of any size, events, tiers, seats
  internal/<module>/       business modules (doc.go only until their step)
  internal/<module>/<module>db/   sqlc-generated queries of that module (authdb, venuesdb,
                           eventsdb, publishdb, inventorydb so far)
```

```
frontend/src/
  app/                     routes, app shell, query client
  api/schema.gen.ts        generated from the spec: types for every path, body and response
  api/client.ts            typed client, auth middleware, single-flight refresh, session bootstrap
  auth/                    session store (memory only), login/register/logout, RequireAuth
  events/                  event list filters (URL search params), sale state labels, cards
  seatmap/                 SeatStore (typed arrays), canvas renderer, pan/zoom controller (ADR-0017)
  lib/                     money, dates, server-clock countdown, load errors
  pages/                   one component per route
  components/ui/           shadcn components (Base UI)
  test/                    MSW fake API, renderApp()
```

Frontend details: [modules/frontend.md](modules/frontend.md).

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
Gzip                   compress JSON/text responses of 1 KB or more when the
  │                    client accepts gzip (the 20,000-seat status: 60 KB → 0.2–20 KB)
  ▼
Recover                a panic becomes a logged error + 500 INTERNAL
  │
  ▼
Router                 match "METHOD /path"; record the pattern; unknown path →
  │                    404 NOT_FOUND, wrong method → 405 METHOD_NOT_ALLOWED (JSON)
  ▼
Authenticate           /api/v1 operations whose spec `security` asks for it: bearer
  │                    token → principal in context + user_id in logs; else 401
  ▼
OpenAPI validator      body ≤ 1 MB, then check the request against
  │                    backend/api/openapi.yaml → 400 with per-field details
  ▼
strict handler         generated: decodes into typed request objects
  │
  ▼
  (a path, query or cookie parameter the generated wrapper cannot parse,
   e.g. /org/venues/not-a-uuid, is caught before the two steps above; its
   error handler in routes.go authenticates first, then answers 400 with
   details.fields keyed path.<name> / query.<name> like the validator)
  │
  ▼
module handler         service call → typed response, or return err
```

Errors flow back as values: a service returns an `*apperr.Error` (or any error), the strict handler returns it, and `httpx.WriteError` picks the HTTP status from the error's kind and writes the JSON error body (spec 16.3). Details: [modules/platform.md](modules/platform.md), [learn/contract-first-api.md](learn/contract-first-api.md).

## 4. Startup and shutdown of `api`

1. Read and validate configuration; exit with every problem listed if invalid.
2. Open the database pool and check it answers; exit if it does not.
3. Build the logger, health checks (including `postgres`), router and middleware.
4. Listen on `HTTP_ADDR` and serve.
5. On Ctrl+C or SIGTERM: mark the instance as draining (`/readyz` → 503), stop accepting connections, let in-flight requests finish (up to `HTTP_SHUTDOWN_TIMEOUT`), close the database pool, exit.

Why and how: [learn/graceful-shutdown.md](learn/graceful-shutdown.md).
