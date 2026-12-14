# 0009. Tooling: Taskfile, pinned Go tools, oxlint and TypeScript 7

- **Status:** Accepted (owner confirmed TypeScript 7 with oxlint on 2026-12-14)
- **Date:** 2026-12-14
- **Step:** 01

## Context

The project is developed on Windows and checked on Linux in CI. Commands must work identically on both. Code generators must run at the same version everywhere, or generated code differs between machines and the CI drift check fails. The stack chosen before step 01 listed ESLint for the frontend.

## Options and decisions

### Command runner

1. **Make** — standard on Linux, awkward on Windows (needs MSYS or WSL, POSIX shell syntax).
2. **npm scripts** — frontend-centric; poor fit for Go and Docker tasks.
3. **Task (go-task)** — one YAML file, its own built-in shell, same behaviour on Windows and Linux.

**Chosen: Task.** All commands live in `Taskfile.yml`; CI calls the same underlying tools.

### Pinning code generators

1. **Global `go install` / binaries** — versions drift between machines.
2. **Go `tool` directive in `go.mod`** (Go 1.24+) — version recorded in `go.mod`, run with `go tool <name>`, nothing to install.
3. **Docker images** — exact, but slow for every generation run.

**Chosen: option 2 where possible (oapi-codegen).** sqlc cannot be built by Go on Windows without a C compiler and golang-migrate's CLI needs build tags for its drivers, so both use their official release binaries, and CI installs the same versions. golangci-lint's authors advise against building it through Go modules; it uses its release binary locally and its official GitHub Action in CI, at the same version (2.16.0).

### Frontend linter (deviation from the agreed stack)

The current Vite React template ships **TypeScript 7** (the new native compiler) and **oxlint** instead of ESLint. `typescript-eslint` 8.75 supports TypeScript only below 6.1, so ESLint cannot lint this project's TypeScript.

1. **ESLint + typescript-eslint, with TypeScript pinned to 6.0** — keeps the agreed tool, but uses an older, slower compiler.
2. **oxlint + TypeScript 7** — the template's defaults; much faster; fewer rules than the typescript-eslint ecosystem (no type-aware rules).

**Chosen: option 2**, with `--deny-warnings`, plus Prettier for formatting as agreed. The owner chose to stay on the latest TypeScript. Revisit only if a needed lint rule is missing from oxlint.

### Database version

PostgreSQL 19.0 is the current release (19-alpine image). It provides `uuidv7()` natively (since 18).

## Consequences

- `task check` runs the same gates as CI.
- New tools that are pure Go are added with `go get -tool`.
- The race detector runs only in CI (it needs cgo).
- The frontend has no type-aware lint rules; `tsc` in strict mode and tests carry that load.

## References

`Taskfile.yml`, `backend/go.mod`, `.github/workflows/ci.yml`, `docs/runbook.md`.
