# Contract-first API

## The idea

The API is described once, in `backend/api/openapi.yaml`. Everything else is derived from that file:

```
                         backend/api/openapi.yaml
                                   │
          ┌────────────────────────┼─────────────────────────┐
          ▼                        ▼                         ▼
  internal/apigen (Go)     embedded spec at runtime   frontend/src/api/schema.gen.ts
  • request/response types • request validator         • types for every path,
  • StrictServerInterface  • contract tests              body and response
          │                        │                         │
          ▼                        ▼                         ▼
  compile error if a       400 VALIDATION_FAILED      TypeScript error if the
  handler is missing       before the handler runs    frontend uses the API wrongly
```

## Adding or changing an endpoint (the routine from step 05 on)

1. **Edit the spec.** Add the path and operation with an `operationId` (it names the Go method and is used by the TypeScript client), `summary`, `tags`, request body schema with `additionalProperties: false`, responses, and `default: $ref: '#/components/responses/Error'`. Put validation rules in the schema: `required`, `minLength`, `maxItems`, `enum`, `format: uuid`, `format: email`.
2. **Regenerate:** `task gen`.
3. **Let the compiler guide you.** `cmd/api` no longer compiles: `server` is missing the new method. Implement it on the owning module's handler:

   ```go
   func (h *Handler) PlaceHold(ctx context.Context, req apigen.PlaceHoldRequestObject) (apigen.PlaceHoldResponseObject, error) {
       hold, err := h.svc.PlaceHold(ctx, userFrom(ctx), req.EventId, req.Body.Seats)
       if err != nil {
           return nil, err // written by httpx.WriteError: SEAT_UNAVAILABLE → 409, ...
       }
       return apigen.PlaceHold201JSONResponse(toAPI(hold)), nil
   }
   ```

   The request has already been validated against the spec, so the handler can trust types, required fields and limits. Business rules (is the sale open? are the seats free?) are still the service's job.
4. **Use it in the frontend.** `api.POST('/events/{id}/holds', { params: { path: { id } }, body: { seats } })` is fully typed; a wrong path, field or type is a TypeScript error.
5. **Test.** API tests check every response against the spec automatically.
6. **Commit the spec and the generated files together.** CI fails if they disagree.

## What validation gives the client

A request that breaks the spec never reaches the handler. The client gets one error listing every problem:

```json
{ "error": { "code": "VALIDATION_FAILED", "message": "The request is not valid.",
  "details": { "fields": { "seats": "maximum number of items is 6", "sezts": "is not a known field" } },
  "request_id": "..." } }
```

Only short reasons are sent. The full validator output, which includes the schema and the submitted value, stays in the cause for logs.

## How we know it works (and two bugs it caught on the way)

- `platform/oapi/oapi_test.go` drives the validator with a test spec: missing, unknown, nested-unknown, wrong-type, too-many, empty, bad-enum fields; query and path parameters; content type; body size; several problems at once; nothing from the schema leaked.
- While writing those tests: kin-openapi's built-in UUID pattern rejected UUIDv7 (all our IDs), and route lookup for client-side URLs (with host and port) silently failed, which made every contract check pass without checking. Both fixed; both have tests. A mutation test (returning an environment value the spec does not allow) confirmed the contract test now fails as it should.
- `internal/apigen/spec_test.go` lints the spec itself.

## Limits

- Validation covers shape, not meaning: "seat 41 exists in this event" or "the sale is open" are business rules in services.
- Unknown query parameters are not rejected (OpenAPI has no equivalent of `additionalProperties` for them).
