# 0011. Contract-first OpenAPI with a generated strict server and request validation

- **Status:** Accepted
- **Date:** 2026-12-14
- **Step:** 04

## Context

The Go backend and the TypeScript frontend must agree on every path, parameter, request body, response and error. They are built side by side, step by step, so drift between them is likely unless something enforces agreement. Input validation (required fields, lengths, enums, "1–6 seats") is also needed on every endpoint.

## Options

1. **Hand-written types on both sides.** Nothing keeps them in sync; drift shows up at runtime.
2. **Code-first:** annotate Go handlers and generate the spec from them (for example swaggo). The spec becomes a by-product, comments drive it, and the frontend still learns about changes late.
3. **Generate only types from a spec;** hand-write routing and validation. Types stay in sync, but nothing proves every operation is implemented or that responses match.
4. **Contract-first with a strict server:** write `backend/api/openapi.yaml` first; generate Go models plus a *strict server interface* (one typed method per operation) and TypeScript types; validate every request against the spec at runtime; check responses against the spec in tests.

## Decision

Option 4.

- **Generation:** oapi-codegen (models, std-http server, strict server, embedded spec) into `internal/apigen`; openapi-typescript into `frontend/src/api/schema.gen.ts`; openapi-fetch as the typed client.
- **Compile-time completeness:** `cmd/api/server.go` asserts `var _ apigen.StrictServerInterface = server{}`. An operation added to the spec without a handler does not compile. Each module contributes its operations as methods on its own handler type, embedded into `server`.
- **Runtime validation:** `platform/oapi.RequestValidator` (kin-openapi) runs before every spec operation and turns violations into `VALIDATION_FAILED` with per-field details. Rules live in the spec (`minItems: 1, maxItems: 6`), not repeated in Go.
- **Errors:** strict handlers return typed success responses; any failure is returned as a Go error and written by `httpx.WriteError`, so the error format stays in one place.
- **Contract tests:** API tests check every response to a spec operation with `oapi.ValidateResponse`, and require that the check actually ran.
- **Spec lint as tests:** `internal/apigen/spec_test.go` enforces operationIds, summaries, tags, the shared error response and `additionalProperties: false` on request schemas.
- **Drift:** `task gen:check` and CI regenerate everything into a temporary location and fail on any difference.

## Consequences

- Changing the API starts with the YAML file; the compiler then lists what to implement in Go, and TypeScript errors list what to update in the frontend.
- Validation rules are declared once and enforced for every client.
- Two generators and a validator library to keep up to date.
- openapi-typescript does not support TypeScript 7 (it uses TypeScript 5's compiler API). It runs isolated through `pnpm dlx` with TypeScript 5.9.3, only to generate types; the project itself type-checks with TypeScript 7 (ADR-0009). Revisit when openapi-typescript supports TypeScript 7.
- kin-openapi's built-in UUID format only allows versions 1–5; we register our own pattern so UUIDv7 IDs validate.
- Operational endpoints (`/healthz`, `/readyz`, later `/metrics`) and the payment webhook stay outside the public contract and are routed by hand.

## References

`backend/api/openapi.yaml`, `backend/api/oapi-codegen.yaml`, `backend/internal/platform/oapi/`, `backend/cmd/api/server.go`, `frontend/src/api/`, [learn/contract-first-api.md](../learn/contract-first-api.md), spec 16.4.
