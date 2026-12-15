# Step 04 — OpenAPI pipeline

- **Branch:** `step/04-openapi`
- **Phase:** 1 (Platform and auth)

## Goal

Make `backend/api/openapi.yaml` the single description of the API, with Go server code and TypeScript types generated from it, every request validated against it, every response checked against it in tests, and CI failing when anything drifts. From step 05 on, every endpoint is added through this pipeline.

## What was built

| Path | Contents |
|---|---|
| `backend/api/openapi.yaml` | The contract: conventions, shared `Error` response, `ErrorBody`, first operation `GET /version` |
| `backend/api/oapi-codegen.yaml` | Generate models, std-http server, strict server, embedded spec |
| `backend/internal/apigen/` | Generated Go (`apigen.gen.go`) + `spec_test.go`, which lints the spec (valid OpenAPI, operationId/summary/tags, shared error response, closed request schemas, lower-case paths) |
| `backend/internal/platform/oapi/` | Request validator (kin-openapi) with per-field errors, strict-server error handlers, `ValidateResponse` for contract tests |
| `backend/internal/platform/buildinfo/` | Version, short git commit, Go version |
| `backend/cmd/api/` | `server.go` (implements the strict interface; compile-time completeness check), `routes.go` (generated routes under `/api/v1` behind the validator), `/api/v1/version`, API test doubles as a contract test |
| `frontend/src/api/` | `schema.gen.ts` (generated types), `client.ts` (typed openapi-fetch client) |
| `frontend/` | `gen:api` script, Vite proxy `/api` → `:8080`, placeholder page shows the API version, 4 tests |
| `Taskfile.yml` | `gen` (= `gen:sql` + `gen:api`), `gen:check` regenerates into `.task/` and compares |
| `.github/workflows/ci.yml` | Drift checks for the Go server code and the TypeScript types |
| Docs | ADR-0011, `learn/contract-first-api.md`, platform module guide (new handler pattern), conventions (API rules), runbook, architecture, spec 16.2/16.4 |

## Decisions

| Decision | Why | Where |
|---|---|---|
| Contract-first with oapi-codegen's **strict server** | Missing handler = compile error; typed requests and responses | ADR-0011 |
| Validation rules live in the spec, enforced at runtime by kin-openapi | One place for "1–6 seats", "email required"; every client gets the same errors | ADR-0011 |
| Handlers return errors; the generated `default` error response types are not used | Error format stays in `httpx.WriteError` | modules/platform.md |
| Health checks stay outside the spec | Operational, not public API | routes.go |
| openapi-typescript runs through `pnpm dlx` with TypeScript 5.9.3 | It does not support TypeScript 7; isolated so the project stays on TypeScript 7 | ADR-0011 |
| Our own UUID pattern for `format: uuid` | kin-openapi's built-in one rejects UUIDv7 | oapi.go |
| `ValidateResponse` returns whether it checked | A contract check that silently skips is worse than none | oapi.go |
| Output path passed by the caller, not in the oapi-codegen config | So checks can generate elsewhere without touching real files | oapi-codegen.yaml |
| Vite dev proxy instead of CORS | Same origin in development; production will sit behind one origin too | vite.config.ts |

## Found while building (all fixed and tested)

1. **Every validation error came back empty**, with the whole schema dump in the message. kin-openapi nests errors as MultiError → RequestError → MultiError → SchemaError, and `errors.As` looked straight through the RequestError, losing which field each error belonged to. Fixed with exact type checks; a test asserts the schema and submitted values never reach the client.
2. **UUIDv7 IDs would have been rejected** by `format: uuid` (built-in pattern allows only v1–v5).
3. **The contract test checked nothing.** Client-side requests carry host and port; kin-openapi's route lookup did not match them against the relative server URL, and "not a spec route" meant "skip". Fixed by looking up path only, and `ValidateResponse` now reports whether it checked. A **mutation test** (server returning an environment value the spec forbids) confirmed the test now fails with `Error at "/environment": value is not one of the allowed values`.
4. **`gen:check` overwrote the real generated file** during a check, because oapi-codegen ignores `-o` when its config names an output. Output moved out of the config; a mutation test confirmed `gen:check` fails on a stale spec and leaves real files untouched.
5. **openapi-typescript crashed under TypeScript 7** (needs TypeScript 5's compiler API). A pnpm `packageExtensions` attempt did not take effect because the peer dependency wins; isolated `pnpm dlx` did.

## How to verify

```powershell
git switch step/04-openapi
task check                         # includes gen:check and the contract tests
task api                           # terminal 1
task fe:dev                        # terminal 2, then open http://localhost:5173
curl.exe http://localhost:8080/api/v1/version
curl.exe http://localhost:5173/api/v1/version   # same answer, through the Vite proxy
```

The page shows "API dev (unknown) running in development" (`commit` is `unknown` under `go run`).

Try the drift check: change a `summary` in `backend/api/openapi.yaml`, run `task gen:check` (fails with a diff), then `task gen` (fixes it) and revert.

## Results when this step was built

| Check | Result |
|---|---|
| `go test ./...` | 12 packages pass |
| Coverage | oapi 92%, buildinfo, apigen spec lint, cmd/api contract test |
| Frontend | lint, format, typecheck (TypeScript 7), 4 tests, build: all pass |
| `golangci-lint` | 0 issues |
| `task gen:check` | clean; fails on an edited spec; never writes real files |
| Mutation test on the contract | caught |
| Manual: API direct and through Vite proxy | identical `/version` responses |
| `actionlint` | clean |

## Review checklist

- [ ] `backend/api/openapi.yaml` header conventions are the rules you want for every endpoint.
- [ ] `docs/learn/contract-first-api.md` describes a workflow you can follow and explain.
- [ ] The field-key format in validation errors (`seats`, `address.city`, `query.limit`, `path.id`) is good for the frontend.
- [ ] The TypeScript 5.9 isolation for openapi-typescript (ADR-0011) is acceptable.
- [ ] `cmd/api/server.go`: the embedding approach for module handlers.

## Known limits

- One operation so far; the validator's body handling is proven with a test spec and gets its first real use in step 05.
- Unknown query parameters are not rejected.
- `/healthz` and `/readyz` are not in the spec, so the frontend has no generated types for them (it does not need them).

## Follow-ups

- Step 05: auth backend (register, login, refresh, logout, `/me`), the first module built through this pipeline, plus auth middleware wired to the spec's security schemes.
