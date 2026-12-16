# Architecture decision records

An ADR records one important decision: the situation, the options considered, what was chosen and what it costs. ADRs are never edited after they are accepted; a later ADR supersedes an earlier one and both link to each other.

New ADRs copy [0000-template.md](0000-template.md) and take the next number.

| # | Title | Status | Step |
|---|---|---|---|
| [0001](0001-modular-monolith.md) | Modular monolith instead of microservices | Accepted | 00 |
| [0002](0002-postgres-row-locks-for-seats.md) | Postgres row locks for seats, not Redis locks | Accepted | 00 |
| [0003](0003-read-committed-with-conditional-updates.md) | READ COMMITTED with conditional updates, not SERIALIZABLE | Accepted | 00 |
| [0004](0004-transactional-outbox.md) | Transactional outbox for emails and gateway calls | Accepted | 00 |
| [0005](0005-hold-ttl-and-single-extension.md) | 8-minute holds with one 5-minute checkout extension | Accepted | 00 |
| [0006](0006-payment-attempts-and-retries.md) | Payment attempts and retries on the same order | Accepted | 00 |
| [0007](0007-waiting-room-lobby-rate-and-cap.md) | Waiting room: random lobby draw, rate plus cap, gated seat map | Accepted | 00 |
| [0008](0008-per-seat-versions-for-realtime.md) | Per-seat versions instead of stream sequence numbers | Accepted | 00 |
| [0009](0009-tooling.md) | Tooling: Taskfile, pinned Go tools, oxlint and TypeScript 7 | Accepted | 01 |
| [0010](0010-database-access-and-tests.md) | Database access: per-module sqlc packages, pool rules, one database per test | Accepted | 03 |
| [0011](0011-contract-first-openapi.md) | Contract-first OpenAPI with a generated strict server and request validation | Accepted | 04 |
| [0012](0012-session-tokens.md) | Sessions: short JWT access tokens plus rotating refresh tokens in an HttpOnly cookie | Accepted | 05 |
| [0013](0013-frontend-foundation.md) | Frontend foundation: state split, in-memory tokens, shadcn on Base UI, MSW tests | Accepted | 06 |
| [0014](0014-venue-import-and-layout-serving.md) | Venue import: validation in the service, seats by COPY, layouts cached by venue ID | Accepted | 07 |
| [0015](0015-event-lists-keyset-pagination.md) | Event lists: keyset pagination with an opaque cursor | Accepted | 08 |
| [0016](0016-publish-keeps-foreign-keys-with-its-own-statement-timeout.md) | Publishing keeps every foreign key and runs with its own statement timeout | Accepted | 09 |
| [0017](0017-canvas-seat-map-and-seat-store.md) | Seat map: one canvas, a typed-array seat store outside React, batched drawing | Accepted | 10 |
