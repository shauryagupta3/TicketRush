# TicketRush documentation

Start with the spec, then the roadmap. Everything else is linked from here.

| Document | What it is for |
|---|---|
| [spec.md](spec.md) | The source of truth: rules, schema, transactions, API, invariants |
| [roadmap.md](roadmap.md) | The 37 build steps and their status |
| [adr/](adr/README.md) | Architecture decision records: why each important choice was made |
| [steps/](steps/) | One log per build step: what was built, how to verify it, review checklist |
| [conventions.md](conventions.md) | Code style, errors, tests, SQL, git, documentation duties |
| [runbook.md](runbook.md) | How to set up, run, test, reset and troubleshoot |
| [architecture.md](architecture.md) | Map of processes, code layout and the life of a request |
| modules/ | One page per module: [platform](modules/platform.md), [auth](modules/auth.md), [venues](modules/venues.md), [events](modules/events.md), [inventory](modules/inventory.md), [frontend](modules/frontend.md) |
| learn/ | Short explainers linked to our code: [graceful shutdown](learn/graceful-shutdown.md), [database timeouts](learn/database-timeouts.md), [integration tests](learn/integration-tests.md), [contract-first API](learn/contract-first-api.md), [refresh-token rotation](learn/refresh-token-rotation.md) |

## Where to look when you want to know...

| Question | Look in |
|---|---|
| What should happen in situation X? | spec.md, sections 5 (state machines) and 8 (transactions) |
| Why was it built this way? | adr/ |
| Which rows does this query lock, and in what order? | spec.md section 7.2, and the comment above the query in `backend/db/queries/` |
| What changed in a step and how do I check it? | steps/NN-name.md |
| What does this error code mean? | spec.md section 16.3 |
| How do I write a handler or return an error? | modules/platform.md |
| How do I add a table, a query or a transaction? | modules/platform.md ("db" and "Migrations and generated queries") |
| How do I add or change an endpoint? | learn/contract-first-api.md |
| How does login / logout / "who is calling" work? | modules/auth.md, learn/refresh-token-rotation.md |
| How do I add a page, call the API or test a page? | modules/frontend.md |
| How are venue layouts imported and served? How do I get demo data? | modules/venues.md, runbook.md ("Demo data") |
| How do events, tiers and the sale state work? How does list paging work? | modules/events.md, adr/0015 |
| What happens when an event is published? Where does seat status come from? | modules/events.md ("Publishing and the seat map"), modules/inventory.md |
| Why did a request return SERVICE_BUSY? | learn/database-timeouts.md |
| What happens to a request from start to finish? | architecture.md section 3 |
| How do I run something? | runbook.md |
