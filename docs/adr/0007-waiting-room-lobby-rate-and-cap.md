# 0007. Waiting room: random lobby draw, rate plus cap, gated seat map

- **Status:** Accepted
- **Date:** 2026-12-14
- **Step:** 00

## Context

For a high-demand sale, tens of thousands of people arrive at the moment the sale opens. Version 1 queued them first come first served, admitted a fixed number per second, and protected only the hold endpoint. Three problems: whoever refreshes fastest at the opening second wins (favouring bots); `rate × token lifetime` lets most of the crowd in anyway (20/s × 10 min = 12,000); and everyone in the queue could still load the seat map and its WebSocket, which is the load the queue exists to prevent.

## Options

1. **FIFO + rate (v1).** Simple; unfair at the opening second; admitted population unbounded in practice.
2. **Lobby with a random draw, then FIFO; admission limited by rate and by a cap on concurrently admitted users; seat map and WebSocket gated by admission.**

## Decision

Option 2.

- The lobby opens 15 minutes before the sale. Each lobby member gets a random score below the opening time (drawn once, `ZADD NX`), so lobby members are admitted in random order, all before people who arrive after opening.
- The admitter admits `min(rate, cap − currently admitted)` per second. Slots free up on a confirmed order, leaving, a missing heartbeat (2 min) or admission expiry (10 min).
- During a high-demand sale, the seat status endpoint and WebSocket subscription need an admission token; placing a hold also needs admitted-set membership. Checkout needs only an active hold.

## Consequences

- WebSocket fan-out and hold traffic are bounded by the cap, which organizers can tune live.
- Several accounts give several draws; bot detection is out of scope and stated in the README.
- Redis loss loses queue positions and the draw; the system fails closed for that sale (`503`), never oversells.
- The admitter script reads heartbeat keys not declared in `KEYS`; fine on one Redis node, documented for clustering.

## References

Spec section 11.
