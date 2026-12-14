# Roadmap

The project is built in 37 small steps. Each step is planned, built on its own branch, checked, documented, reviewed and merged before the next one starts.

## How a step works

1. **Plan.** The step's scope, the files it touches and the decisions it needs are posted for approval.
2. **Build.** Work happens on `step/NN-name` in small commits (Conventional Commits).
3. **Check.** `task check` runs lint, unit and integration tests, and a check that generated code is up to date. Real output is shown, including failures.
4. **Document.** `docs/steps/NN-name.md` (with a review checklist), module docs, and an ADR for any decision.
5. **Review.** The reviewer reads the diff and the checklist; changes are made until approved.
6. **Merge.** Into `main` with `--no-ff`, so every step is one visible unit in history.

Status key: ✅ merged · 🔶 in review · ⬜ not started

## Phase 0 — Spec and skeleton

| # | Step | What gets built | Status |
|---|---|---|---|
| 00 | Spec v2 | `docs/spec.md`, roadmap, ADRs 0001–0008 | 🔶 |
| 01 | Repo skeleton | Folders, Go module, Taskfile, Compose (Postgres, Redis, Mailpit), `.env.example`, golangci-lint, Vite scaffold, CI, conventions, runbook | 🔶 |

## Phase 1 — Platform and auth

| # | Step | What gets built | Status |
|---|---|---|---|
| 02 | Platform: HTTP basics | Config, slog, request ID, error format, middleware chain, `/healthz` `/readyz`, API binary with graceful shutdown | ⬜ |
| 03 | Platform: database | pgx pool with timeouts, `WithTx`, migrations, sqlc, testcontainers helper, `users` and `refresh_tokens` | ⬜ |
| 04 | OpenAPI pipeline | `openapi.yaml`, oapi-codegen strict server (standard router), openapi-typescript, `task gen`, CI drift check | ⬜ |
| 05 | Auth backend | Register, login (argon2id + limit, lockout), JWT, refresh rotation with reuse detection and grace, logout, auth and role middleware | ⬜ |
| 06 | Frontend foundation | App shell, routing, Tailwind + shadcn, API client with single-flight refresh, login and register, auth store | ⬜ |

## Phase 2 — Catalogue

| # | Step | What gets built | Status |
|---|---|---|---|
| 07 | Venues | Tables, JSON import with validation, layout endpoint, seed (2k and 20k seats) | ⬜ |
| 08 | Events | Events, tiers, section-tier mapping, event state machine, create / list / detail | ⬜ |
| 09 | Publish and seat map | `INSERT ... SELECT` publish, static seat map + status endpoints, demo events in seed | ⬜ |
| 10 | Frontend catalogue | Event list, detail with countdown, read-only canvas seat map | ⬜ |

## Phase 3 — Inventory

| # | Step | What gets built | Status |
|---|---|---|---|
| 11 | Hold transaction | `holds`, counters, hold query, global lock order, errors | ⬜ |
| 12 | Idempotency | Claim-first keys, response in the same transaction, conflicts | ⬜ |
| 13 | Release, expirer, worker | Release, hold lookup, worker framework, expirer | ⬜ |
| 14 | Correctness proof | Invariant checker, 500-goroutine test, deadlock test, multi-worker test | ⬜ |
| 15 | First k6 run | Hot-seats scenario, load-test users with tokens, results doc | ⬜ |
| 16 | Frontend holds | Selection, Hold button, taken-seat highlight, holds strip, hold timer | ⬜ |

## Phase 4 — Payments and tickets

| # | Step | What gets built | Status |
|---|---|---|---|
| 17 | Mock gateway | Intents, pay page, lookup, refunds, signed retried webhooks, chaos switches | ⬜ |
| 18 | Orders and checkout | Orders, items, attempts, extension, gateway call outside the transaction, retry | ⬜ |
| 19 | Payments and confirm | Webhook endpoint, raw storage, ledger, confirm transaction, tickets issued, stray-charge refunds, webhook retrier | ⬜ |
| 20 | Outbox | Topics, lease-based sender, emails to Mailpit, refund and cancel-intent executors | ⬜ |
| 21 | Reconciler and chaos | Reconciler, abandoned orders, full chaos suite with invariant checks | ⬜ |
| 22 | Tickets | QR signing, PDF, check-in verify | ⬜ |
| 23 | Customer cancellation | 24 h rule, void tickets, seats back, refund and email | ⬜ |
| 24 | Frontend checkout | Checkout, redirect, order result with retry, my tickets, PDF, cancel | ⬜ |

## Phase 5 — Realtime and backpressure

| # | Step | What gets built | Status |
|---|---|---|---|
| 25 | Realtime backend | `/ws`, hubs, Redis fan-out, batching, versioned diffs, replay buffer, slow-client handling, user channel | ⬜ |
| 26 | Frontend live map | `useLiveSocket`, seat store, resync, order page over the socket | ⬜ |
| 27 | Rate limiting | Lua token bucket, scopes, allowlist, fail-open | ⬜ |
| 28 | Waiting room backend | Lobby draw, queue, heartbeats, `admit.lua` with rate and cap, leader lock, admission tokens, gating, stats, pause and close | ⬜ |
| 29 | Frontend queue | Lobby and queue pages, admission flow | ⬜ |

## Phase 6 — Organizer and admin

| # | Step | What gets built | Status |
|---|---|---|---|
| 30 | Organizer backend | Stats, event cancellation + sweeper, admission settings | ⬜ |
| 31 | Admin backend | User search and management, booking timeline | ⬜ |
| 32 | Frontend organizer | Venue import and preview, events, dashboard, check-in scanner | ⬜ |
| 33 | Frontend admin + E2E | Admin pages, Playwright booking test | ⬜ |

## Phase 7 — Proof

| # | Step | What gets built | Status |
|---|---|---|---|
| 34 | Observability | Metrics everywhere, Prometheus, exporters, Grafana dashboard, tracing to Jaeger | ⬜ |
| 35 | Load tests | Four k6 scenarios, invariant checks, `SKIP LOCKED` comparison, results | ⬜ |
| 36 | README and polish | README with measured numbers and diagrams, ADR review, demo reset, image publishing | ⬜ |
| — | Deploy | When the target is decided | ⬜ |

Steps that need the most careful review: **11, 12, 19, 28**.
