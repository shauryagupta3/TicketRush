# Conventions

Rules for code, tests, SQL, git and docs. Reviews check against this page. If a rule turns out wrong, change it here in the same branch as the code that needs the change.

## 1. Repository layout

```
ticketrush/
  backend/                     one Go module (github.com/shauryagupta3/TicketRush/backend)
    cmd/
      api/                     HTTP + WebSocket server            (step 02)
      worker/                  background jobs                     (step 13)
      mockgateway/             fake payment provider               (step 17)
      seed/                    demo and load-test data             (step 07)
      invcheck/                invariant checker                   (step 14)
    internal/
      <module>/                one folder per module (spec section 4.2)
      platform/                shared infrastructure, no business rules
    db/
      migrations/              golang-migrate up/down files        (step 03)
      queries/                 sqlc input, one file per module     (step 03)
    api/openapi.yaml           the HTTP contract                   (step 04)
  frontend/                    Vite + React + TypeScript
  loadtest/                    k6 scripts and invariant SQL        (step 15)
  deploy/                      compose.yaml, Prometheus, Grafana
  docs/                        everything you read to understand the system
  .github/workflows/           CI
  Taskfile.yml                 every command (`task` lists them)
```

Folders are created by the step that first needs them, never empty in advance.

## 2. Go

### 2.1 Module structure

Each `internal/<module>/` contains:

| File | Holds |
|---|---|
| `doc.go` | Package comment: purpose, owned tables, spec sections |
| `handler.go` | HTTP handlers: decode, call the service, encode. No business rules, no SQL |
| `service.go` | Business rules and transactions. The only exported entry points other modules use |
| `repo.go` | Thin wrapper over the sqlc-generated queries for this module |
| `errors.go` | Typed domain errors (`var ErrHoldExpired = ...`) |
| `*_test.go` | Unit tests next to the code; integration tests in the same package |

Rules:

- A module writes only its own tables (spec 4.2). It reads another module's data through that module's service interface.
  - One recorded exception: the events module reads the venue tables (`venues`, `venue_sections`, and from step 09 `venue_seats`) in its own SQL, for joins in listings, the section check of tier mapping and the seat copy of publishing. It never writes them, and venue layouts never change after import ([modules/events.md](modules/events.md)). Any other exception needs the same: read only, immutable or owned-by-us data, and a note in both modules' docs.
- A module that needs another module declares a **small interface in its own package** with only the methods it uses, and receives the implementation in its constructor.
- Cross-module transactions: the orchestrating service opens the transaction and passes the `db.Tx` handle into the other services' methods.
- No package-level mutable state, no `init()` side effects. Everything is constructed in `cmd/*/main.go` and passed down.

### 2.2 Context, errors and logging

- Every function that does I/O takes `ctx context.Context` as its first argument.
- Wrap errors with context: `fmt.Errorf("place hold %s: %w", holdID, err)`. Compare with `errors.Is` / `errors.As`, never by string.
- Errors a client may see are `*apperr.Error` values defined in the module's `errors.go` (kind + code from spec 16.3). Handlers report every error with `httpx.WriteError`; they never write error JSON or choose a status themselves.
- Log through the injected `*slog.Logger` with the `...Context` methods (`logger.InfoContext(ctx, ...)`). Per-request attributes (`request_id`, later user and order IDs) are added to the context with `logging.With` and appear on every line automatically.
- Log an error once, where it is handled (for requests: `WriteError`), not at every level it passes through.
- Never log secrets, tokens, password hashes or full webhook signatures.

### 2.3 Comments

- Every exported identifier has a Go doc comment starting with its name.
- Lint suppressions (`//nolint:linter`) are allowed only with a reason after them, and are a review point.
- Comments explain **why** (a constraint, a race, a spec rule), not what the next line does.
- Every query that takes row locks has a comment naming the rows it locks and its position in the global lock order (spec 7.2).

### 2.4 Style

- `golangci-lint fmt` (gofmt + goimports with local imports grouped last) and `golangci-lint run` must be clean. Config: `backend/.golangci.yml`.
- Names follow Go conventions: short receivers, no stutter (`inventory.Service`, not `inventory.InventoryService`), initialisms upper-case (`userID`, `HTTPServer`).
- Money is `int64` paise. Times are `time.Time` in UTC; database comparisons use Postgres `now()` (spec 7.4).

## 3. SQL and migrations

- All SQL lives in `backend/db/queries/<module>.sql` and is compiled by sqlc into `internal/<module>/<module>db` (one package per module, ADR-0010). No SQL strings in Go code, except in tests.
- Each query has a doc comment on the line after `-- name:`; sqlc copies it to the Go function.
- Migration files: `NNNNNN_short_description.up.sql` and `.down.sql` (`task migrate:new -- name`). Every up has a working down; CI applies up, down and up again. Never edit a migration that is merged; add a new one.
- Constraints first: if the database can enforce a rule (unique, check, foreign key), it must, even when the code also checks.
- Constraints and indexes are named explicitly: `<table>_<column>_key` (unique), `<table>_<column>_check`, `<table>_<column>_fkey`, `<table>_<columns>_idx`. Code recognises violations by these names (`db.IsUniqueViolation(err, "users_email_lower_key")`).
- Every `UPDATE` that changes a row with an `updated_at` column sets `updated_at = now()` in the same statement (no triggers: the SQL shows everything that happens).
- Primary keys are `uuid DEFAULT uuidv7()`; times are `timestamptz` and are UTC in Go.
- State changes are conditional updates (`WHERE status = <expected>`); the affected-row count decides success (ADR-0003).
- A statement that cannot meet the pool's `statement_timeout` (5 s) may raise it for its own transaction only (`set_config('statement_timeout', ..., true)`), with an ADR saying why; `lock_timeout` stays short. Publishing is the first case (ADR-0016).

## 3a. API contract

- The OpenAPI file `backend/api/openapi.yaml` changes first; code follows (ADR-0011). Every route under `/api/v1` comes from it; none are registered by hand.
- Each operation has an `operationId` (camelCase verb + noun: `placeHold`, `getEvent`), a `summary`, a tag naming the owning module, and `default: $ref: '#/components/responses/Error'`.
- JSON field names are `snake_case`. Request schemas set `additionalProperties: false` (enforced by `internal/apigen/spec_test.go`).
- Every operation states `security` explicitly: `[]` (public) or `[{bearerAuth: []}]` (logged in). Enforced by spec tests; the auth middleware reads it from the spec.
- Role restrictions are checked in the service with `identity.Require(ctx, roles...)`, never by comparing role strings in handlers.
- Validation rules (required, lengths, ranges, enums, formats) are written in the schema, not repeated in handlers.
- Strict handlers return a typed success response or an error; they never write error JSON.
- Generated files (`internal/apigen/apigen.gen.go`, `frontend/src/api/schema.gen.ts`) are committed with the spec change (`task gen`), never edited by hand.

## 4. Tests

| Kind | Where | Runs |
|---|---|---|
| Unit | `*_test.go`, no Docker | `task test:go` and with `go test -short` |
| Integration | `*_test.go` using `platform/dbtest` (one fresh database per test) | `task test:go` (needs Docker); skipped by `task test:go:short` |
| Concurrency, chaos | integration tests named `TestConcurrent...`, `TestChaos...` | `task test:go`; invariant checker afterwards |
| Contract | API tests in `cmd/api` check every response with `oapi.ValidateResponse` | `task test:go` |
| Frontend | `*.test.ts(x)` next to the component | `task test:fe` |

- Table-driven tests for anything with more than two cases.
- Test names say the behaviour: `TestPlaceHold_RejectsSeventhSeat`.
- Every bug fix adds a test that fails without the fix.
- The race detector runs in CI (`go test -race`). It needs a C compiler, which this Windows machine does not have, so locally it runs only in CI or WSL.

## 5. Frontend

- TypeScript `strict`. No `any` without a comment saying why.
- Lint: **oxlint** with `--deny-warnings`. Format: **Prettier** (`.prettierrc.json`). See ADR-0009 for why not ESLint.
- Talk to the backend only through `src/api/client.ts` (`api.GET(...)`, `api.POST(...)`), whose types come from the OpenAPI spec. Do not write request or response types by hand.
- Wrap calls in `unwrap(...)` for TanStack Query; handle errors by `ApiError.code`, never by message text.
- Import with `@/` (= `src/`). Pages live in `src/pages/`, one per route, registered in `src/app/routes.tsx`.
- Never read or store tokens outside `src/auth/store.ts` and the API middleware; never put tokens in `localStorage`.
- Tests mount the app with `renderApp()` and fake the API with MSW handlers; a request without a handler fails the test.
- shadcn components in `src/components/ui/` are added with `pnpm dlx shadcn@4.24.1 add <name>`; edit them like our own code.
- Server data through TanStack Query; client state through Zustand; never copy server data into Zustand.
- Seat statuses live outside React (spec 17.2).
- Tests with Vitest and Testing Library query by role and label, the way a user finds things.

## 6. Git

- One branch per step: `step/NN-short-name`, created from the previous step's branch or `main`.
- Commits follow Conventional Commits: `feat(inventory): place holds`, `fix(auth): ...`, `docs: ...`, `test: ...`, `chore: ...`, `ci: ...`.
- A step is merged into `main` with `git merge --no-ff` after review approval.
- Nothing is pushed to GitHub without the owner's go-ahead.
- `.env` is never committed; `.env.example` lists every variable.

## 7. Documentation duties of every step

| Always | When relevant |
|---|---|
| `docs/steps/NN-name.md` with a review checklist | `docs/modules/<module>.md` for a new or changed module |
| Roadmap status | An ADR for any decision with real alternatives |
| | `docs/spec.md` if behaviour differs from the spec |
| | `docs/learn/<concept>.md` when a new concept first appears |
| | `docs/runbook.md` for new commands, ports or services |
| | `.env.example` for new settings |
