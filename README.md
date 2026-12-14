# TicketRush

An event ticket booking platform built to sell a fixed set of seats to thousands of buyers at the same instant without ever selling one seat twice.

It is a portfolio project about concurrency, database design and system design: Postgres row locks and conditional updates, idempotent APIs and webhooks, time-bound seat holds, a transactional outbox, a waiting room with backpressure, and a live seat map over WebSockets. Every claim is backed by tests and measured load-test numbers.

> **Status:** under construction. Built in 37 reviewed steps; see [docs/roadmap.md](docs/roadmap.md).

## Stack

Go (standard library HTTP, pgx, sqlc), PostgreSQL 19, Redis 8, React 19 + TypeScript + Vite, Docker Compose, k6, Prometheus, Grafana, OpenTelemetry.

## Quick start

Requires Go, Node 22 with pnpm, Docker and Task ([docs/runbook.md](docs/runbook.md)).

```sh
task env
task fe:install
task up
task check
```

## Documentation

- [Specification](docs/spec.md): how the system behaves and why it is correct
- [Roadmap](docs/roadmap.md): build steps and progress
- [Architecture decisions](docs/adr/README.md)
- [Conventions](docs/conventions.md) and [Runbook](docs/runbook.md)
