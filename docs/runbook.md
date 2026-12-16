# Runbook

How to set up, run, check and reset TicketRush on a development machine. Commands assume the repository root and PowerShell, but every `task` command works the same on Linux and macOS.

## 1. Prerequisites

| Tool | Version used | Install (Windows) | Used for |
|---|---|---|---|
| Go | 1.27.4 | go.dev installer | Backend |
| Node | 22 (`.node-version`) | `fnm install 22` | Frontend |
| pnpm | 12.29.0 (pinned in `frontend/package.json`) | `corepack enable pnpm` (repeat after switching Node with fnm) | Frontend packages |
| Docker Desktop | 29.x, Compose v5 | docker.com (needs WSL 2) | Postgres, Redis, Mailpit, integration tests |
| Task | 3.55 | `winget install Task.Task` | Every command |
| golangci-lint | 2.16.0 | `winget install GolangCI.golangci-lint` | Go lint and format |
| sqlc | 1.31.1 | GitHub release binary (needs no C compiler) | SQL → Go (step 03) |
| migrate | 4.20.1 | GitHub release binary | Creating migration files (step 03) |
| oapi-codegen | 2.9.0 | nothing: pinned in `backend/go.mod`, run with `go tool` | OpenAPI → Go (step 04) |
| k6 | 2.4.0 | `winget install GrafanaLabs.k6` | Load tests (step 15) |

On this machine, sqlc and migrate live in `%LOCALAPPDATA%\Programs\devtools\bin`, which is on the user PATH.

`task tools` prints the installed version of each.

## 2. First-time setup

```powershell
task env          # creates .env from .env.example
task fe:install   # frontend packages
task up           # starts Postgres, Redis, Mailpit and waits until healthy
task migrate:up   # creates the tables
task seed         # demo users and venues (section 4b)
task check        # everything CI runs
```

## 3. Daily commands

| Command | What it does |
|---|---|
| `task` | List every task |
| `task up` / `task down` | Start / stop the local stack (data is kept) |
| `task ps` | Container status and health |
| `task logs -- postgres` | Follow one service's logs (omit the name for all) |
| `task psql` | psql shell in the database |
| `task api` | Run the API at http://localhost:8080 with settings from `.env`; Ctrl+C stops it gracefully |
| `task migrate:up` | Apply pending migrations to the local database |
| `task migrate:version` | Show the applied migration version |
| `task migrate:down -- N` | Roll back N migrations (asks first; default 1) |
| `task migrate:new -- name` | Create an empty `NNNNNN_name.up.sql` / `.down.sql` pair |
| `task seed` | Add the demo data that is missing (section 4b); safe to run again |
| `task gen` | Regenerate everything after changing migrations, queries or `backend/api/openapi.yaml` |
| `task gen:check` | Fail if any generated code is out of date (also part of `task check`) |
| `task test:go:short` | Go unit tests only, no Docker, a few seconds |
| `task fe:dev` | Frontend dev server at http://localhost:5173 |
| `task fmt` | Format Go and frontend code |
| `task lint` | Lint Go and frontend code |
| `task test` | All tests (`task test:go -- -short` skips integration tests once they exist) |
| `task check` | Lint, typecheck, build, tests, Compose check: run before asking for review |

## 4. Local services

| Service | Address | Credentials |
|---|---|---|
| Postgres 19 | `localhost:5432`, database `ticketrush` | `ticketrush` / `ticketrush` |
| Redis 8.6 | `localhost:6379` | none |
| Mailpit SMTP | `localhost:1025` | none |
| Mailpit inbox | http://localhost:8025 | none |
| Frontend dev server | http://localhost:5173 | |
| API | http://localhost:8080 (`/healthz`, `/readyz`, `/api/v1/version`, ...) | |

With both `task api` and `task fe:dev` running, the browser uses http://localhost:5173 only: Vite forwards `/api/...` to the API on 8080. After `task seed` the home page lists the demo events; open one and choose "View seats" for its seat map. Sign up at http://localhost:5173/register, or log in with a demo account (section 4b); reloading the page keeps you logged in (the refresh cookie restores the session).

Ports can be changed in `.env` (`POSTGRES_PORT`, `REDIS_PORT`, `MAILPIT_SMTP_PORT`, `MAILPIT_UI_PORT`, `HTTP_ADDR`).

When a step adds settings to `.env.example`, an older `.env` still works (missing settings take their defaults). Copy the new lines over when you want to change them.

## 4a. Reading API logs

Locally logs are text (`LOG_FORMAT=text`); elsewhere JSON. Every request produces one `http request` line with `method`, `path`, `route`, `status`, `bytes`, `duration_ms` and `request_id`. Send your own `X-Request-ID` header to find your request in the log. Health checks are logged only with `LOG_LEVEL=debug`.

## 4b. Demo data

`task seed` (after `task migrate:up`) creates what is missing and skips what exists, so it is safe to run again:

| What | Details |
|---|---|
| Users | `admin@ticketrush.test` (admin), `organizer@ticketrush.test` (organizer), `customer1@ticketrush.test` … `customer5@ticketrush.test` (customers) |
| Password | `SEED_PASSWORD` from `.env`, default `ticketrush-demo-password` (public: demo data only) |
| Venues | "Demo Arena", Pune (2,000 seats, 4 blocks) and "Mega Stadium", Mumbai (20,000 seats, 20 arced sections) |
| Events (the organizer's) | "Monsoon Beats Live" and "Founders Tech Summit" (on sale), "Stand-up Saturday" (sale opens in 3 days: countdown), "City Derby Final" (20,000 seats, high demand, sale opens 2 hours after seeding), "Winter Theatre Festival" (draft: only the organizer sees it) |

Event dates are set relative to the moment the events are first created, so after a few weeks the demo goes stale (sales open, events start). `task reset` and the steps below give fresh dates.

Log in at http://localhost:5173/login with any of them. To start over: `task reset`, `task up`, `task migrate:up`, `task seed`.

## 5. Resetting

- `task reset` stops the stack and deletes the database volume (asks first). Run `task up`, `task migrate:up` and `task seed` afterwards.
- Redis keeps nothing on disk in development, so restarting it empties it.

## 5a. Looking inside the database

```sql
-- in task psql
\dt                                   -- tables
SELECT * FROM schema_migrations;      -- applied version, dirty flag
SELECT application_name, state, query FROM pg_stat_activity WHERE application_name LIKE 'ticketrush%';
SHOW lock_timeout;                    -- per-session settings (the api sets its own on each connection)
```

## 5b. Trying the API by hand

```powershell
# curl.exe keeps cookies in a file, like a browser would
'{"email":"ana@example.com","password":"correct horse battery"}' | Out-File -Encoding ascii body.json
curl.exe -s -c jar.txt -b jar.txt -H "Content-Type: application/json" --data-binary "@body.json" http://localhost:8080/api/v1/auth/register
curl.exe -s -H "Authorization: Bearer <access_token from the answer>" http://localhost:8080/api/v1/me
curl.exe -s -c jar.txt -b jar.txt -X POST http://localhost:8080/api/v1/auth/refresh
curl.exe -s -c jar.txt -b jar.txt -X POST http://localhost:8080/api/v1/auth/logout

# after task seed: log in as the organizer, list venues, fetch a public layout
'{"email":"organizer@ticketrush.test","password":"ticketrush-demo-password"}' | Out-File -Encoding ascii org.json
curl.exe -s -H "Content-Type: application/json" --data-binary "@org.json" http://localhost:8080/api/v1/auth/login
curl.exe -s -H "Authorization: Bearer <access_token>" http://localhost:8080/api/v1/org/venues
curl.exe -s -D - -o NUL http://localhost:8080/api/v1/venues/<venue id>/layout   # headers: Cache-Control immutable, ETag
```

## 6. Troubleshooting

| Symptom | Cause and fix |
|---|---|
| `task`, `sqlc` or `golangci-lint` not found right after installing | The terminal started before PATH changed: open a new terminal |
| `pnpm` not found | `corepack enable pnpm` for the Node version fnm is using |
| Red `NativeCommandError` lines in PowerShell around pnpm commands | PowerShell treats pnpm's command echo on stderr as an error. Harmless: check the exit code, not the colour |
| `task up` fails with "port is already allocated" | Another program uses the port: change it in `.env` |
| `task up` hangs or Docker errors | Start Docker Desktop and wait until the engine is running |
| Integration tests fail with "rootless Docker is not supported on Windows" | testcontainers could not reach Docker's named pipe while many test binaries started containers at once. `task test:go` and `task check` set `DOCKER_HOST` for you; when running `go test` directly, set `$env:DOCKER_HOST = 'npipe:////./pipe/docker_engine'` first. If Docker Desktop is not running, start it |
| `go test -race` fails with "cgo" or "C compiler" | No C compiler on Windows; the race detector runs in CI (or in WSL) |
| `task api` fails with "listen on :8080 ... address already in use" | Another API is still running, or another program uses 8080: stop it, or set `HTTP_ADDR` in `.env` |
| `task api` fails with "invalid configuration" | The message lists every bad setting; fix them in `.env` |
| `required environment variable "DATABASE_URL" is not set` | Your `.env` predates step 03: copy the database lines from `.env.example` |
| `task api` fails with "connect to database" | `task up` (Postgres not running), or wrong `DATABASE_URL` |
| `/readyz` returns 503 with a `postgres` error | Postgres is down or unreachable; the API recovers by itself when it is back |
| API errors mention `relation "users" does not exist` | `task migrate:up` |
| `migrate` reports "Dirty database version N" | A migration failed halfway: fix the SQL or the database by hand, then `task migrate:force -- N-1` (or N if it fully applied) and `task migrate:up` |
| Integration tests fail with Docker / reaper errors | Start Docker Desktop; or run `task test:go:short` to skip them |
| `task check` / CI fails at `gen:check` with a diff | The spec, queries or migrations changed without regenerating: `task gen`, then commit the generated files |
| `cmd/api` does not compile: `server does not implement apigen.StrictServerInterface (missing method X)` | An operation was added to the spec; implement method X on the owning module's handler |
| `pnpm gen:api` is slow the first time | It downloads openapi-typescript and TypeScript 5.9 into pnpm's cache once (ADR-0011) |
| Frontend shows "The API is not reachable" | Start `task api`; the dev server proxies `/api` to port 8080 |
| Browser console shows `401` for `/api/v1/auth/refresh` on page load | Normal when nobody is logged in: the app checks for a session on every load |
| Logged out after every page reload in the browser | The refresh cookie is not stored: use http://localhost:5173 (not 127.0.0.1), keep `AUTH_COOKIE_SECURE=true` (browsers accept it on localhost) |
| `required environment variable "JWT_SECRET" is not set` | Your `.env` predates step 05: copy the auth lines from `.env.example` |
| Login returns `ACCOUNT_LOCKED` while testing | Wait for `Retry-After`, or in `task psql`: `UPDATE users SET locked_until = NULL, failed_logins = 0 WHERE email = '...';` |
| Refresh always returns 401 from a tool (not a browser) | The cookie is `Secure`: tools other than browsers and curl may not send it over `http://`. Use `http://localhost` (not 127.0.0.1) with curl, or set `AUTH_COOKIE_SECURE=false` locally |
