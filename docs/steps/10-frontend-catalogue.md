# Step 10 — Frontend catalogue

- **Branch:** `step/10-frontend-catalogue`
- **Phase:** 2 (Catalogue)

## Goal

The public half of the catalogue in the browser: an event list with search and filters, an event page with prices and a countdown to the sale that does not trust the browser's clock, and a read-only seat map that draws 20,000 seats smoothly. Built against the OpenAPI contract with MSW, in parallel with the backend steps 07–09, which are still placeholders on this branch.

## What was built

| Path | Contents |
|---|---|
| `src/pages/EventListPage.tsx` | `/`: filters in the address bar, cards, "Load more" (`useInfiniteQuery`, cursor), loading skeletons, empty and error states. Replaces the placeholder home page |
| `src/pages/EventDetailPage.tsx` | `/events/:eventId`: facts, description, tiers with colour swatches, sale state, countdown while UPCOMING / LOBBY, waiting-room note for high-demand sales, "View seats" for published events, not-found view |
| `src/pages/SeatMapPage.tsx` | `/events/:eventId/seats`: seat map + layout + status snapshot (+ the event for its title), summary, "As of" time and Refresh, canvas, legend |
| `src/events/` | `filters.ts` (address bar ⇄ filters ⇄ API query, sanitising), `queries.ts` (query keys and option factories), `saleState.ts` (labels), `EventCard`, `EventFilterForm`, `SaleCountdown`, `SaleStateBadge`, `TierList`, `EventNotFound` |
| `src/seatmap/SeatStore.ts` | Typed arrays for every seat; `applySnapshot` / `applyChanges` with per-seat versions; counts; grid-based `hitTest`; measured seat spacing; subscribe |
| `src/seatmap/renderer.ts`, `viewport.ts`, `SeatMapController.ts` | Batched canvas drawing (one fill per look), pan/zoom maths, input and frame scheduling outside React |
| `src/seatmap/SeatMapCanvas.tsx`, `SeatLegend.tsx`, `SeatTooltip.tsx`, `SeatSwatch.tsx` | The React side: canvas element, zoom buttons, tooltip, legend with live counts |
| `src/lib/format.ts`, `countdown.ts`, `loadError.ts` | `formatPaise` (₹, Indian grouping), dates; server-clock offset and countdown; error code → sentence |
| `src/app/ApiVersion.tsx`, `AppShell.tsx` | The API version line moved from the old home page to a footer |
| `src/components/QueryError.tsx`, `ui/badge.tsx`, `ui/skeleton.tsx` | Failed-load alert with retry; two shadcn components |
| `src/test/catalogue.ts`, `seats.ts`, `urls.ts`, `server.ts`, `setup.ts` | Fixtures typed by the generated schema, `catalogueHandlers()`, default `GET /events`, seat grids, quiet null canvas context |
| Tests | 150 tests in 12 files (109 new in 8 files) |
| Docs | This log, ADR-0017, `modules/frontend.md` |

## Decisions

- **ADR-0017:** one 2D canvas, a `SeatStore` of typed arrays outside React, seats drawn in batches by look (about 2 × tiers + 1 fills per frame), status shown by fade + stripes (held) and grey + cross (sold), one redraw per animation frame, a uniform grid for hit tests, pan/zoom logic in a plain class.
- **Snapshots respect versions too.** A seat takes the snapshot's value only if the snapshot's version is at least the store's. A refetched or cached snapshot can then never undo a newer realtime change (spec 13.3 says this for diffs; it matters for snapshots as soon as step 26 mixes both).
- **Filters live in the address bar** and are sanitised on the way in (unknown category, impossible dates, over-long text are dropped) so a hand-edited link shows results rather than a 400. Text fields apply on submit, category and dates on change.
- **Date range = calendar days in the visitor's time zone**, `to` inclusive: the page sends the start of the day after `to`, because the API's `to` is exclusive.
- **Countdown offset is measured when the response arrives** (`server_time − Date.now()`) and kept with the cached event, so it stays right while the page is open; at zero the page reloads the event once to pick up the new sale state.
- **Malformed event ids count as "not found"** (`NOT_FOUND` or `VALIDATION_FAILED` → "Event not found").
- **The API version line stays, in the footer.** It is handy when checking which build a deployment talks to and is unobtrusive there; it costs one cached `/version` call per page load.
- **Native `<select>`** for the category instead of the Base UI select: accessible, native on phones, and testable with `user.selectOptions`.
- **"from ₹2,500", not "₹2,500.00":** `formatPaise` uses `Intl.NumberFormat('en-IN', { style: 'currency', currency: 'INR' })` and drops `.00` for whole rupees; other amounts keep paise (₹1,200.50).

## Found while building

1. **MSW picks the first matching handler within one `server.use(...)` call**, not the last. Two tests passed overrides after `...catalogueHandlers()` and silently got the fixtures instead; caught because the tests failed, then documented in `modules/frontend.md`.
2. **Canvas fallback content duplicated the summary** for Testing Library (the canvas children are in the DOM even though browsers do not show them). The canvas now relies on `role="img"` + `aria-label` only.
3. **oxlint's `set-state-in-effect`** flagged storing a snapshot error from an effect. The store now has a pure `checkSnapshot()`; the page derives the error during render and the effect only applies valid snapshots.
4. **The canvas backing store was 2 px too wide**: sized from the container's border box (`getBoundingClientRect`) instead of its padding box (`clientWidth`), which would blur the drawing slightly. Found by comparing `canvas.width` with `clientWidth` in the browser.
5. **Background tabs make frame timing meaningless**: requestAnimationFrame does not run and timers are throttled, and the browse extension evaluates scripts in an isolated world. Timings were therefore taken in headless Edge over CDP (below).
6. **Fake timers and MSW:** faking all timers stalls MSW and Testing Library's polling; the countdown test fakes only `setInterval`, `clearInterval` and `Date`.

## How to verify

```powershell
git switch step/10-frontend-catalogue
task fe:install
task check
```

The real endpoints are placeholders on this branch (they answer 503 `NOT_IMPLEMENTED`, which the pages show as "The server had a problem"). To click through with data, once steps 07–09 are merged: `task api` and `task fe:dev`, seed the demo venues and events, then open http://localhost:5173.

In the browser: filter by city and category (address bar changes; back button restores the previous search) → Load more → open an event (countdown if the sale is upcoming) → View seats → drag, wheel, pinch, the zoom buttons, `+`/`-`/`0` with the map focused → hover or tap a seat (tooltip) → Refresh. Try it at 360 px wide.

## Results when this step was built

| Check | Result |
|---|---|
| Frontend tests | 150 passed (12 files), 109 of them new: `SeatStore` 27 (versions in any order, duplicates, stale snapshots, malformed data, hit test against brute force on an irregular 20,000-seat layout, 100,000 hit tests < 1 s, spacing), renderer 7 (batching: 13 fills for 20,000 seats in 4 tiers; culling; squares when tiny; crosses; hover ring), controller 12 (one draw per frame for 50 changes, fit, centre kept on resize, zoom limits, wheel around pointer, drag, pinch, hover, tap vs drag, keyboard), viewport 8, countdown 16, filters 7, format 10, pages 22 (list, filters ⇄ URL ⇄ request, dates, shared links, load more and its error, empty, error + retry, detail, countdown with skew and reload at zero, lobby, waiting room before a high-demand sale, cancelled, 404, malformed id, network error, seat map loads, legend counts, refresh applies a newer snapshot but not an older seat, error + retry, not found, inconsistent data) |
| Mutation check | Seven deliberate bugs (version `>` → `>=`, snapshot version check removed, frame guard removed, inclusive end day removed, clock offset ignored, culling removed, grid loop off by one) each made at least one test fail |
| `pnpm lint` / `format:check` / `typecheck` / `build` | pass |
| Production bundle | 460.65 KB JS (148.01 KB gzip), 39.3 KB CSS; was ≈ 419 KB |
| `task check` | pass (Go tests with Docker included) |
| Drawing 20,000 seats (headless Edge 1280 × 900, CDP, a scratch mock API serving the contract shapes) | Full map: draw 3.1 ms median / 6.1 ms p95 at DPR 1 (canvas 990 × 538), 3.5 / 7.8 ms at DPR 2 (1980 × 1076); zoomed in: 1.5 / 1.3 ms median. Frame interval while zooming every frame: 7 ms median |
| 360 px wide (DPR 2) | List, detail and seat map: no horizontal scroll (`scrollWidth` 360), screenshots checked |
| Clock skew | Mock server clock 3 min ahead: the countdown followed the server clock (6:28 left, where the browser clock alone would have said about 9:35); an event whose sale had opened by server time showed "The sale is opening…" |
| Real backend | Not tried: the catalogue endpoints are placeholders on this branch |

## Review checklist

- [ ] ADR-0017: canvas + typed-array store + batching; the accessibility trade-off (no per-seat focus).
- [ ] `SeatStore.applySnapshot`: snapshots also respect versions (`>=`), unlike a plain overwrite.
- [ ] `filtersToQuery`: local-day boundaries and the inclusive `to` day.
- [ ] Countdown: offset measured on arrival, reload once at zero (`SaleCountdown`, `useCountdown`).
- [ ] Treating `VALIDATION_FAILED` on a detail page as "not found".
- [ ] The API version line in the footer: keep or drop?
- [ ] The look at 360 px and on a desktop (run it, or see the screenshots described above).

## Known limits

- Seats are not keyboard-focusable one by one; the summary and per-tier legend are the text alternative.
- At far zoom-out the stripes and crosses are too small; held and sold seats are then shown by fade and grey only.
- On a phone the map captures touches for pan and pinch; the page scrolls by swiping outside the map.
- A `devicePixelRatio` change without a resize keeps the old density until the next resize.
- No stage or section labels on the map: the layout contract has no stage position or section outlines.
- Dates and times are shown in the visitor's time zone, not the venue's (the contract has no venue time zone).

## Follow-ups

- Step 16 (seat selection) builds on `SeatStore` (`hitTest`, `describe`) and `SeatMapController` (tap): add selection state, drag-to-select, and an accessible way to choose seats without the canvas.
- Step 26 (live updates): call `store.applyChanges(changes)` from the socket; the canvas and counts follow. Consider throttling legend re-renders if updates arrive faster than every 100 ms.
- Route-level code splitting when the organizer pages arrive (the seat map code is only needed on two pages).

## Integration notes for the lead

What to check against the real backend once steps 07–09 are merged:

1. **`GET /events`**: the page sends `limit=12`, `cursor` (from `next_cursor`), `q`, `city`, `category`, and `from` / `to` as UTC instants (`2026-12-19T18:30:00.000Z` for a visitor in India choosing 20 Dec; note the milliseconds). Confirm the server parses that format, treats `to` as exclusive, and that `price_from_paise` is null (not missing) before tiers are set.
2. **`GET /events/{id}`**: `server_time` present and current; a draft is 404 `NOT_FOUND`; a malformed UUID answers 400 `VALIDATION_FAILED` (the page shows "Event not found" for both). `tiers` should be in `sort_order` (the page sorts anyway).
3. **`GET /events/{id}/seatmap`**: `tiers` in the same order the `seat_tier` indexes refer to (the legend and colours rely on it); `venue_id` equal to the layout's `venue_id` (otherwise the page shows "could not be drawn"); 404 for drafts (the page then shows "Event not found"; the detail page only links to seats when `status` is `PUBLISHED`). *Corrected at integration:* the contract serves the seat map and status of cancelled events too; the page shows them if visited directly, which is harmless.
4. **`GET /venues/{id}/layout`**: every `seat_*` array has one entry per seat in `seat_idx` order, `seat_section` indexes into `sections`.
5. **`GET /events/{id}/seats/status`**: `status.length === versions.length === seat count`, only `A`/`H`/`S`, versions never decrease for a seat. `Cache-Control: no-store` (the page refetches on every visit and on tab focus).
6. **Proposed doc changes** (not edited here, as instructed): `docs/roadmap.md` step 10 status; `docs/adr/README.md` add ADR-0017; `docs/architecture.md` frontend section could mention `src/events` and `src/seatmap`; `docs/spec.md` 17.2 could note that snapshots are also applied per seat by version (not overwritten), and 17.1 that event list filters live in the URL.
7. **No new settings, ports or commands** (`.env.example` and the runbook are unchanged).

## Integration (done by the lead)

Checked against the real backend (steps 07–09 joined, local Compose database, `task seed`), in the in-app browser:

| Check | Result |
|---|---|
| `/` lists the four published demo events with sale states ("On sale", "Sale soon") and "From ₹…" prices; the draft is hidden | as expected |
| City filter `mumbai` matches "Mumbai" and is kept in the URL (`?city=mumbai`); Back restores the full list | as expected |
| `from` / `to` with milliseconds are parsed; `to` is exclusive; a bad cursor gives `query.cursor` | checked with the API directly |
| Event detail: tiers, high-demand note, countdown ticking from `server_time` | as expected |
| Seat map of the 20,000-seat stadium: seat map, then layout and status; legend 4,000 / 6,000 / 10,000 per tier | as expected |
| With 286 seats held and 1,714 sold (set in SQL, then reverted): counts in the summary, hatched held seats and crossed sold seats when zoomed in, hover tooltip "Lower 10 · Row A · Seat 14 · Gold · ₹2,500 · Sold" | as expected |
| Fit to screen | **fixed**: the fan touched the frame on three sides and slid under the zoom buttons; fitting now leaves 16 px (`fitView` padding, two new tests) |
| Console | only the expected 401 from the session restore of an anonymous visitor |

Docs updated from the notes above: roadmap, ADR index, architecture (`src/events`, `src/seatmap`, `src/lib`), spec 17.1 (filters in the URL) and 17.2 (snapshots applied per seat by version), runbook (seat map with demo data). The note about cancelled events above was corrected.