# Step 01 — Repository skeleton

- **Branch:** `step/01-skeleton` (built on `step/00-spec`)
- **Phase:** 0 (Spec and skeleton)

## Goal

A repository where every later step has a place to go, one command (`task check`) runs the same quality gates as CI, and the local infrastructure starts with one command.

## What was built

| Path | Contents |
|---|---|
| `backend/go.mod` | Go module `github.com/shauryagupta3/TicketRush/backend`, Go 1.27.4, oapi-codegen 2.9.0 pinned as a tool |
| `backend/internal/<module>/doc.go` | 14 packages (13 modules + `platform`), each with a package comment: purpose, owned tables, spec sections. No code yet |
| `backend/.golangci.yml` | golangci-lint v2 config: standard linters plus bodyclose, contextcheck, errorlint, gocritic, gosec, misspell, nilerr, noctx, revive, rowserrcheck (pgx), sqlclosecheck, unconvert, unparam; gofmt + goimports |
| `frontend/` | Vite 8 + React 19 + TypeScript 7 (strict), oxlint, Prettier, Vitest 5 with jsdom and Testing Library; placeholder page with one test |
| `deploy/compose.yaml` | Postgres 19, Redis 8.6, Mailpit 1.35, each with a health check; ports configurable from `.env` |
| `Taskfile.yml` | Every command: stack (`up`, `down`, `reset`, `ps`, `logs`, `psql`), quality (`fmt`, `lint`, `typecheck`, `test`, `build`, `check`), `tools`, `env`, frontend helpers |
| `.github/workflows/ci.yml` | Three jobs: backend (golangci-lint action, build, `go test -race`), frontend (lint, format check, typecheck, test, build), Compose validation |
| `.env.example`, `.gitignore`, `.editorconfig`, `.node-version` | Settings template, ignores, editor settings (LF, tabs for Go), Node 22 for fnm and CI |
| `README.md` | Short project introduction and quick start |
| `docs/conventions.md` | Rules for layout, Go, SQL, tests, frontend, git, documentation |
| `docs/runbook.md` | Prerequisites with versions, setup, commands, ports, reset, troubleshooting |
| `docs/adr/0009-tooling.md` | Why Taskfile, how tools are pinned, why oxlint instead of ESLint |

Tools installed on this machine (outside the repository): pnpm 12.29.0 (corepack), golangci-lint 2.16.0, Task 3.55.0, k6 2.4.0, GitHub CLI 2.106.1, sqlc 1.31.1 and migrate 4.20.1 (release binaries in `%LOCALAPPDATA%\Programs\devtools\bin`).

## Decisions

| Decision | Why | Where |
|---|---|---|
| **oxlint instead of ESLint** (deviation) | The Vite template now uses TypeScript 7; typescript-eslint supports only TypeScript < 6.1 | ADR-0009 |
| Go tools pinned in `go.mod` with the `tool` directive | Same version on every machine and in CI, no install step | ADR-0009 |
| sqlc and migrate as release binaries | sqlc needs a C compiler to build on Windows; migrate's CLI needs driver build tags | ADR-0009 |
| Postgres 19 | Current release; `uuidv7()` built in | ADR-0009 |
| Redis without persistence in development | It holds only rebuildable data (spec 11.8) | `deploy/compose.yaml` |
| Package `doc.go` files now, code later | The layout and ownership are visible and lintable from day one | conventions 1 |
| Race detector only in CI | Needs cgo; no C compiler on this Windows machine | conventions 4 |

## How to verify

```powershell
git switch step/01-skeleton
task tools        # every tool and its version
task env          # creates .env if missing
task fe:install
task up           # three healthy containers
task ps
task check        # must end without errors
```

Open http://localhost:8025 to see the Mailpit inbox, and run `task fe:dev` to see the placeholder page at http://localhost:5173.

## Results when this step was built

| Check | Result |
|---|---|
| `golangci-lint config verify` | valid |
| `golangci-lint run ./...` | 0 issues |
| `go build ./...`, `go vet ./...` | pass |
| `go test ./...` | pass (no test files yet) |
| `pnpm lint` (oxlint, deny warnings) | pass |
| `pnpm format:check` | pass |
| `pnpm typecheck` | pass |
| `pnpm test` | 1 passed |
| `pnpm build` | pass, 219 kB JS (69 kB gzip) |
| `docker compose config` | valid |
| `task up` | postgres, redis, mailpit healthy; `select version()` → PostgreSQL 19.0; `uuidv7()` works; Redis 8.6.10 |
| `actionlint` on the CI workflow | no findings |
| `task check` | pass |
| GitHub Actions | **not run yet**: nothing has been pushed |

## Review checklist

- [ ] The oxlint deviation (ADR-0009) is acceptable, or ask for ESLint with TypeScript pinned to 6.0.
- [ ] The rules in `docs/conventions.md` are ones you want enforced in review.
- [ ] Each `doc.go` matches the module table in spec 4.2.
- [ ] The linter set in `.golangci.yml` is not too strict or too loose for you.
- [ ] `task check` passes on your side.
- [ ] Nothing secret is committed (`.env` is ignored; only `.env.example` is tracked).

## Known limits

- CI has never run: the first push to GitHub will be its first real test. Action versions (`checkout@v7`, `setup-go@v7`, `setup-node@v7`, `pnpm/action-setup@v6`, `golangci-lint-action@v9`) were taken from each action's latest release.
- No Go code exists yet, so the backend gates pass trivially. They start meaning something in step 02.

## Follow-ups

- Step 02: config, logging, HTTP basics and the API binary.
- Push to GitHub when you are ready, so CI runs for the first time.
