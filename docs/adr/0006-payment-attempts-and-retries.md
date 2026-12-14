# 0006. Payment attempts and retries on the same order

- **Status:** Accepted
- **Date:** 2026-12-14
- **Step:** 00

## Context

Version 1 had one order per hold (`UNIQUE(hold_id)`) and recorded payments unique on `(gateway_ref, kind)`, while also promising that a customer whose payment failed could retry. Those rules conflict: a retry could not create a second order, and reusing the same intent made the success webhook look like a duplicate of the failure, so the customer would be charged with no booking and no refund. Separately, two intents for one order could both succeed.

## Options

1. **New order per retry.** Drop `UNIQUE(hold_id)`; several orders compete for one hold. Confirmation logic has to choose between them and refund the rest.
2. **One order, one payment attempt per try.** The order stays unique per hold; each try is a `payment_attempts` row with its own gateway intent. Successful charges and refunds go into a `payments` ledger keyed by the gateway's charge or refund id.

## Decision

Option 2.

- At most one live attempt per order (partial unique index on `CREATED`/`PENDING`). A new checkout cancels the previous live attempt (outbox `payment.cancel_intent`).
- An order moves `FAILED → PAYMENT_PENDING` on retry.
- Webhooks find their attempt through intent metadata `attempt_id`, so a webhook can arrive before the intent id is stored.
- A successful charge for an order that is not `PAYMENT_PENDING` or `FAILED` (or whose amount is wrong) is a **stray charge**: recorded, then refunded. The order keeps `paid_payment_id` for the one charge that confirmed it.

## Consequences

- Invariant 3 becomes checkable: every successful charge is the confirming charge of its order or has a refund.
- More states to test: the chaos suite must cover failed-then-succeeded, two successful attempts, and reordered events.
- The ledger shows money movements only; failures live on the attempts.

## References

Spec sections 5.3, 5.4, 6.6, 8.4–8.7, 10.
