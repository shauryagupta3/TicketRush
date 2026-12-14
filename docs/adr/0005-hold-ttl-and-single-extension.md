# 0005. 8-minute holds with one 5-minute checkout extension

- **Status:** Accepted
- **Date:** 2026-12-14
- **Step:** 00

## Context

A hold keeps seats away from everyone else while one customer decides and pays. Too short and real customers lose seats mid-payment; too long and abandoned holds starve a sale. Paying on the gateway's page takes extra time the customer does not control.

## Options

1. **Fixed long hold (15 min).** Simple; abandoned holds keep seats off sale for a long time during a rush.
2. **Short hold, unlimited extensions.** A customer (or bot) can keep seats forever.
3. **8 minutes to choose and start checkout, plus one 5-minute extension at the first checkout.** Bounded at 13 minutes total.

## Decision

Option 3. The first checkout extends the hold once (`extended = true`) and moves `held_until` on the seat rows in the same transaction. The payment intent expires with the hold, so the gateway refuses to take money after that. A payment made in time whose webhook arrives late still confirms if the seats are still held by that hold.

## Consequences

- The worst case for seats stuck on an abandoned hold is 13 minutes plus one expirer cycle.
- Retrying a failed payment does not extend again; the customer must finish within the same window.
- The TTL and extension are configuration values, so the load tests can vary them.

## References

Spec sections 5.2, 8.4, 8.5.
