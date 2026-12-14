# 0004. Transactional outbox for emails and gateway calls

- **Status:** Accepted
- **Date:** 2026-12-14
- **Step:** 00

## Context

Several business changes must trigger a side effect outside the database: a confirmation email, a refund at the gateway, cancelling an old payment intent. A process can crash between committing the change and performing the side effect, or perform the side effect and then roll back.

## Options

1. **Do it inline after commit.** A crash after commit loses the email or refund for good.
2. **Do it inline before commit.** A rollback after sending leaves an email for a booking that does not exist.
3. **Message broker (Kafka, RabbitMQ).** Publishing to the broker and committing the database are still two systems; the same gap exists unless you add an outbox anyway.
4. **Transactional outbox.** Insert a row describing the side effect in the same transaction as the business change. A worker claims unsent rows (`FOR UPDATE SKIP LOCKED`, then a lease), performs the effect, and marks them sent.

## Decision

Option 4, used for emails, refunds and intent cancellations. Rows are claimed with a short transaction that sets a lease; the work runs outside any transaction; failures back off; after 10 attempts a row is marked dead.

## Consequences

- No side effect is lost and none happens for a rolled-back change.
- Delivery is **at-least-once**, not exactly-once: a crash after sending but before marking sent repeats the effect. Gateway calls are idempotent by key, and emails carry a stable Message-ID.
- Effects are delayed by up to one sender interval (2 s).
- Dead rows need attention: they are a metric and appear in the admin timeline.

## References

Spec section 14.
