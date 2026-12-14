# Step 00 — Spec v2

- **Branch:** `step/00-spec`
- **Phase:** 0 (Spec and skeleton)
- **Type:** documentation only, no code

## Goal

Turn the original PDF specification (v1) plus the review findings and your decisions into one unambiguous document that every later step is built and reviewed against.

## What was produced

| File | Contents |
|---|---|
| `docs/spec.md` | Spec v2: scope, stack, use cases, modules, state machines, full schema, lock order, every core transaction step by step, idempotency, payments and mock gateway, waiting room, rate limits, realtime protocol, outbox, worker jobs, API and errors, frontend, invariants and races, testing, changes from v1 |
| `docs/roadmap.md` | The 37 steps with status |
| `docs/README.md` | Index of all documentation and where to look for what |
| `docs/adr/` | ADR template and ADRs 0001–0008 for the decisions made in this step |
| `.gitattributes` | Store text files with LF line endings, so files look the same on Windows, Linux and CI |

## Decisions recorded (from our discussion)

| Decision | Where |
|---|---|
| Payment retry reuses the order; one attempt per try | ADR-0006, spec 5.3–5.4, 8.4 |
| Several holds per customer per event, max 6 seats total | spec 3 (UC-05), 6.4, 8.1 |
| Seat map and WebSocket gated by admission during a high-demand sale; rate + cap | ADR-0007, spec 11 |
| Lobby with a random draw | ADR-0007, spec 11.3 |
| Standard library router instead of chi | spec 2 |
| Demo-quality frontend built alongside the backend | roadmap |
| Deployment decided later | spec 21 |

## Decisions I made that you should check

These were not discussed explicitly; I chose them to close gaps. Each is easy to change now and expensive later.

1. **Seats are addressed by index (`seat_idx`) in the API**, not by UUID (spec 6.2, 8.1). Smaller payloads and a compact status string; the UUID stays internal.
2. **Venue layouts are immutable after import** (spec 6.2, change #9). To change a layout you import a new venue.
3. **A payment that succeeds after the hold's expiry time is still confirmed if no one took the seats** (spec 8.5). The intent expires with the hold, so this only happens for a payment made in time whose webhook was late.
4. **Expired-but-unswept seats can be taken by a new hold immediately** (kept from v1, spec 8.1), with the counter fixed by decrementing on `seat_count`.
5. **Idempotency claim waits on a concurrent duplicate** instead of answering instantly (spec 9). The second request blocks for the duration of the first (milliseconds), then replays its response.
6. **Event cancellation uses a repeating sweeper** instead of locking the event row in every hold (spec 8.9). Avoids one hot row during a sale.
7. **The mock gateway keeps state in memory** (spec 10.1). A restart loses intents; the reconciler treats them as failed.
8. **Mock refunds always succeed** (spec 8.7). No chaos on refunds.
9. **argon2id at OWASP minimum parameters** (19 MiB, 2 iterations) with a concurrency limit (spec 16.1).
10. **Error code list grew** from 11 to 26 codes (spec 16.3) to name every case the transactions can hit.

## How to verify

Documentation only: read it. Suggested order, about 60–90 minutes:

1. `docs/spec.md` section 20 (what changed from v1 and why) — 10 min.
2. Sections 5 (state machines) and 7 (locking) — 15 min.
3. Section 8 (transactions), slowly, with the race table in 18.2 beside it — 30 min.
4. Sections 9–11 (idempotency, payments, waiting room) — 20 min.
5. ADRs 0001–0008 — skim.

## Review checklist

- [ ] Every state machine in section 5 matches what you expect a ticketing system to do.
- [ ] For each race in 18.2, you can point to the step in section 8 that handles it.
- [ ] The global lock order (7.2) is followed by every transaction in section 8.
- [ ] The 10 decisions above are acceptable (or note which to change).
- [ ] Nothing in scope (section 1) is missing a transaction, endpoint or page.
- [ ] Nothing out of scope sneaked back in.
- [ ] The error codes in 16.3 cover every failure named in section 8.

## Known limits

- The spec describes behaviour; exact column types may be adjusted in the migration steps. Any change is made in the spec in the same branch.
- Numbers (rates, caps, timeouts, limits) are starting values; load tests may change them.

## Follow-ups

- Choose a licence before the repository is made public.
- Choose the deployment target before step 36.
