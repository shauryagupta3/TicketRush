# 0001. Modular monolith instead of microservices

- **Status:** Accepted
- **Date:** 2026-12-14
- **Step:** 00

## Context

TicketRush has about a dozen areas of responsibility (auth, venues, events, inventory, orders, payments, tickets, waiting room, realtime, notifications). The hardest operations, such as confirming a booking, must change seats, orders, payments, tickets and the outbox **atomically**. One developer builds and operates it.

## Options

1. **Microservices** — one service and database per area. Independent deployment and scaling. But a booking confirmation would need a distributed transaction or a saga with compensations, plus service discovery, network failure handling and more infrastructure. The concurrency story would be about messaging instead of the database.
2. **Plain monolith** — one package, any code touches any table. Fastest to start; boundaries erode and the design becomes hard to explain.
3. **Modular monolith** — one Go module and one database, split into modules with owned tables and Go interfaces between them; built into a few binaries (`api`, `worker`, `mockgateway`, tools).

## Decision

Option 3. Each module writes only its own tables and is reached through its Go interface. A transaction that spans modules is opened by the orchestrating module and passed to the others' service methods, so atomicity comes from one Postgres transaction. The mock gateway is a separate binary because it plays an external company.

## Consequences

- Booking confirmation is one ACID transaction; no saga or compensation logic.
- `api` and `worker` scale horizontally on their own; every worker job is written to be safe on several instances.
- Module boundaries are enforced by convention and review, not by the network; the conventions document and code review must keep them.
- If one module ever needed independent scaling, its interface is already the seam to split along.

## References

Spec sections 4.1 and 4.2.
