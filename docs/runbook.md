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
| API | http://localhost:8080 (`/healthz`, `/readyz`, `/api/v1/...`) | |

Ports can be changed in `.env` (`POSTGRES_PORT`, `REDIS_PORT`, `MAILPIT_SMTP_PORT`, `MAILPIT_UI_PORT`, `HTTP_ADDR`).

When a step adds settings to `.env.example`, an older `.env` still works (missing settings take their defaults). Copy the new lines over when you want to change them.

## 4a. Reading API logs

Locally logs are text (`LOG_FORMAT=text`); elsewhere JSON. Every request produces one `http request` line with `method`, `path`, `route`, `status`, `bytes`, `duration_ms` and `request_id`. Send your own `X-Request-ID` header to find your request in the log. Health checks are logged only with `LOG_LEVEL=debug`.

## 5. Resetting

- `task reset` stops the stack and deletes the database volume (asks first).
- Redis keeps nothing on disk in development, so restarting it empties it.

## 6. Troubleshooting

| Symptom | Cause and fix |
|---|---|
| `task`, `sqlc` or `golangci-lint` not found right after installing | The terminal started before PATH changed: open a new terminal |
| `pnpm` not found | `corepack enable pnpm` for the Node version fnm is using |
| Red `NativeCommandError` lines in PowerShell around pnpm commands | PowerShell treats pnpm's command echo on stderr as an error. Harmless: check the exit code, not the colour |
| `task up` fails with "port is already allocated" | Another program uses the port: change it in `.env` |
| `task up` hangs or Docker errors | Start Docker Desktop and wait until the engine is running |
| `go test -race` fails with "cgo" or "C compiler" | No C compiler on Windows; the race detector runs in CI (or in WSL) |
| `task api` fails with "listen on :8080 ... address already in use" | Another API is still running, or another program uses 8080: stop it, or set `HTTP_ADDR` in `.env` |
| `task api` fails with "invalid configuration" | The message lists every bad setting; fix them in `.env` |
