# Module: frontend

The React single-page app in `frontend/`. Demo quality, built step by step next to the backend (spec 17).

- **Stack:** React 19, TypeScript 7, Vite 8, React Router 8, TanStack Query 5, Zustand 5, Tailwind 4, shadcn/ui (Base UI), Vitest 5, Testing Library, MSW 3
- **Decisions:** ADR-0013 (foundation), ADR-0017 (seat map), ADR-0012 (tokens), ADR-0011 (API contract), ADR-0008 (per-seat versions)

## Layout

```
frontend/src/
  main.tsx                 start-up: CSS, session bootstrap, router, query client
  app/
    routes.tsx             every page (also mounted by tests)
    AppShell.tsx           header, navigation, account actions, footer, <Outlet/>
    ApiVersion.tsx         "API dev (abc1234) running in development" in the footer
    queryClient.ts         TanStack Query defaults (no retry on 4xx)
  api/
    schema.gen.ts          GENERATED from backend/api/openapi.yaml (task gen)
    client.ts              typed clients, auth middleware, single-flight refresh, bootstrap
    errors.ts              ApiError, unwrap(), network errors
  auth/
    store.ts               Zustand: status, access token (memory only), user
    actions.ts             login, register, logout, fetchMe, safeNext
    messages.ts            error code → sentence, field errors
    RequireAuth.tsx        guard for pages that need a logged-in user
  events/
    queries.ts             query keys and options for events, seat maps, layouts, status
    filters.ts             event list filters ⇄ address bar ⇄ GET /events query
    saleState.ts           sale state labels and badge styles
    EventCard, EventFilterForm, SaleCountdown, SaleStateBadge, TierList, EventNotFound
  seatmap/
    SeatStore.ts           every seat of an event in typed arrays; versions; hit testing
    renderer.ts            batched canvas drawing (SeatBuckets, drawSeatMap)
    viewport.ts            pan/zoom maths (fit, zoom around a point, conversions)
    SeatMapController.ts   view, input, frame scheduling; no React
    SeatMapCanvas.tsx      the canvas element, zoom buttons, tooltip
    SeatLegend, SeatTooltip, SeatSwatch, summary.ts, useSeatStoreRevision.ts
  pages/                   one component per route
  components/
    FormField.tsx          label + input + hint + error, accessible
    QueryError.tsx         failed load with "Try again"
    ui/                    shadcn components (generated, owned by us)
  lib/
    format.ts              formatPaise (₹, Indian grouping), dates, counts
    countdown.ts           server-clock offset, countdown maths, useCountdown
    loadError.ts           error code → sentence for failed loads, isNotFound
    utils.ts               cn() re-export
  test/                    MSW server, fixtures, renderApp(), setup
```

`@/` means `src/` in imports.

## Where state lives

| State | Where | Example |
|---|---|---|
| Server data | TanStack Query (`useQuery`, `useInfiniteQuery`, `useMutation`) | `/me`, events, seat map, layout, status snapshot |
| Session | Zustand `useAuthStore` | `status`, `accessToken`, `user` |
| Seat statuses | `SeatStore` (typed arrays, outside React; spec 17.2) | status and version per seat |
| Form input | Component `useState` | email, password, filter drafts |
| Page location | React Router | `/login?next=/account`, `/?city=Pune&category=music` |

Never copy server data into Zustand; ask TanStack Query. The seat store is built *from* query data and then also takes realtime changes (step 26), which is why it is not a query.

## Talking to the API

```ts
import { api } from '@/api/client'
import { unwrap } from '@/api/errors'

const me = useQuery({ queryKey: ['me'], queryFn: () => unwrap(api.GET('/me')) })
```

- Paths, parameters, bodies and responses are typed from the OpenAPI spec.
- `unwrap` returns the data or throws an `ApiError` (`code`, `status`, `fields`, `retryAfter`, `requestId`). Branch on `code`, never on the message.
- The auth middleware adds `Authorization: Bearer <token>` and handles expiry (below). Nothing else in the app touches tokens.
- Shared queries live next to their feature as option factories (`src/events/queries.ts`: `eventQuery(id)`, `eventListQuery(filters)`, …), so pages reuse one cache entry: the detail page warms the cache the seat map page reads for its title.

### What happens when the access token expires

```
GET /me ──► 401
              │  (status is authenticated, not an auth endpoint)
              ▼
         refreshSession()  ◄── every other request failing now joins this one call
              │
   POST /auth/refresh (cookie)
      ├── 200: new token in the store ──► each failed request retries once
      │                                    with its original body ──► 200
      ├── 401: store cleared (anonymous) ──► original 401 returned
      └── network error: store kept ──► original 401 returned
```

Details and tests: `src/api/client.ts`, `src/api/client.test.ts`, [learn/refresh-token-rotation.md](../learn/refresh-token-rotation.md#on-the-frontend).

### Start-up

The access token is not stored, so every page load starts with `status: 'unknown'` and calls `bootstrapSession()`, which asks `/auth/refresh` once. Protected pages show "Checking your session…" until it answers, so a reload does not bounce a logged-in user to the login page.

## Pages

| Route | Page | Access |
|---|---|---|
| `/` | Event list: search, city, category, date range (all in the address bar), cards with sale state and "from ₹X", "Load more" | public |
| `/events/:eventId` | Event detail: facts, description, price tiers, sale state, countdown to the sale (server clock), "View seats" | public |
| `/events/:eventId/seats` | Read-only seat map (canvas), legend with counts, summary | public |
| `/login` | Log in; `?next=` returns the user where they came from (in-app paths only) | public |
| `/register` | Create an account (password ≥ 10 characters) | public |
| `/account` | The user's account from `GET /me` | logged in |
| `*` | Not found | public |

### Event list

- `filtersFromParams` reads the address bar and drops what the API would reject (unknown category, impossible dates, text over 100 characters), so a hand-edited link shows results instead of an error.
- Text fields apply on submit; category and dates apply on change. The form is remounted with `key={params}` so the back button resets it to what the list shows.
- Dates are calendar days in the visitor's time zone: `from` is the start of that day, `to` the start of the *next* day (the API's `to` is exclusive, and "to 31 Dec" means including the 31st).
- `useInfiniteQuery` pages with the opaque `next_cursor`, 12 events per page.

### Countdown and clock skew

`server_time` comes with the event. On arrival the page stores `offset = server_time − Date.now()`; from then on server time is `Date.now() + offset`, however long the page stays open. The countdown (`useCountdown`) ticks every second, stops at zero, and then reloads the event once so the sale state changes. Pure functions in `src/lib/countdown.ts` are unit-tested with fake timers.

## Seat map

ADR-0017 explains the choices. The pieces:

```
GET /events/{id}/seatmap ──► venue_id, tiers, tier per seat ─┐  (cached for good)
GET /venues/{venue_id}/layout ──► x, y, row, number, section ─┼─► SeatStore.fromApi()
GET /events/{id}/seats/status ──► status string + versions ───┘──► store.applySnapshot()
                                                                     │ notify (once per batch)
                         ┌───────────────────────────────────────────┤
                         ▼                                           ▼
     SeatMapController: FrameScheduler ──► drawSeatMap()      useSeatStoreRevision()
     (one redraw per animation frame)      (canvas 2D)         ──► summary, legend, tooltip
```

- **`SeatStore`**: `x`, `y` (`Int32Array`), `tier`, `status` (`Uint8Array`: 0 available, 1 held, 2 sold), `version` (`Float64Array`), `section`, `number`, row labels. `applySnapshot(status, versions)` and `applyChanges([[idx, 'A'|'H'|'S', version], …])` apply only newer versions (a snapshot also takes equal ones, so applying it twice is harmless). Counts per status are kept incrementally; `getTierCounts()` is one pass. `hitTest(x, y, r)` uses a uniform grid built once. `spacing` is the median nearest-neighbour distance (sizes the seats). `subscribe` / `getRevision` fit `useSyncExternalStore`. Bad data throws `SeatDataError` (the page shows "could not be drawn").
- **`renderer.ts`**: `SeatBuckets.fill` groups visible seats by look with a counting sort into reused typed arrays; `drawSeatMap` traces each group as one path and fills it once: available (tier colour), held (faded tier colour + stripe pattern), sold (grey + a cross from 3 px radius). Below 1.5 px seats are squares. Draws in CSS pixels on a context scaled by `devicePixelRatio`.
- **`SeatMapController`**: owns the view (`scale`, `tx`, `ty`), fits the venue on first size, keeps the centre on resize, zoom limits 0.5×–40× of the fitted scale. Mouse: drag pans, wheel zooms around the pointer, hover reports the seat. Touch: one finger pans, two pinch, a tap shows a seat. Keyboard on the focused canvas: arrows, `+`/`-`, `0`. All input arrives as numbers, so it is tested without a browser.
- **`SeatMapCanvas`**: creates the controller, sizes the backing store (`clientWidth × devicePixelRatio`) with a `ResizeObserver`, attaches a non-passive wheel listener (so the page does not scroll while zooming), renders zoom buttons and the tooltip. If `getContext('2d')` is null (jsdom, canvas disabled) it says so; the summary and legend still work.
- **Live updates (step 26)** only need to call `store.applyChanges(changes)`; drawing and counts follow.

## Adding a page

1. Create `src/pages/ThingPage.tsx`.
2. Add it to `src/app/routes.tsx`; wrap it in `<RequireAuth>` if it needs a logged-in user (role checks come with the organizer pages).
3. Load data with `useQuery` + `unwrap(api.GET(...))`; if other pages need the same data, put a query option factory in the feature folder (like `src/events/queries.ts`). Change data with `useMutation`.
4. Show loading (`role="status"` with a label), errors (`QueryError`, or a not-found view when `isNotFound(error)`) and empty states.
5. Test it with `renderApp('/thing')` and MSW handlers (`server.use(http.get(apiURL('/thing'), ...))`); add typed fixtures to `src/test/` if they are reusable.

## UI components

shadcn components are added with `pnpm dlx shadcn@4.24.1 add <name>` (run in `frontend/`) and then belong to us. Current: button, input, label, card, alert, badge, skeleton. They use Base UI primitives and the `cn` package for class merging. Selects are native `<select>` elements styled like the input: accessible, work on phones, and testable with `user.selectOptions`.

## Testing

- `renderApp(path, { auth })` mounts the real routes in a memory router with a fresh query client; `auth: 'authenticated'` logs in a test user.
- MSW (`src/test/server.ts`) fakes the API at the network level, so the real client and middleware run. Defaults: healthy `/version`, no session (`/auth/refresh` → 401), logout → 204, and `GET /events` → three events (the home page lists events).
- `src/test/catalogue.ts` has fixtures typed by the generated schema (`eventSummary()`, `eventDetail()`, `eventPage()`, a 12-seat `testLayout` / `testSeatMap` / `testSeatStatus`) and `catalogueHandlers()` serving one event's four resources. `src/test/seats.ts` builds seat grids for unit tests.
- Within one `server.use(a, b)` call the **first** matching handler wins: put an override before `...catalogueHandlers()`.
- jsdom has no canvas; `setup.ts` makes `getContext` return null quietly. Drawing is tested with a fake context (`renderer.test.ts`), input and scheduling with a fake frame clock (`SeatMapController.test.ts`).
- Countdown tests fake only `setInterval`, `clearInterval` and `Date` (`vi.useFakeTimers({ toFake: [...] })`), so MSW and Testing Library keep real timeouts.
- Any request without a handler fails the test (`onUnhandledFrame: 'error'`), and a test proves that guard is active.
- Query by role and label, as a user would.

## Known limits

- Anonymous visitors see one 401 (`/auth/refresh`) in the browser console on every page load.
- No dark mode toggle, no toasts yet.
- Seats on the map are not individually keyboard-focusable; the summary and legend are the text alternative (ADR-0017).
- On a phone, the map takes touches for pan and zoom (`touch-action: none`); the page scrolls by swiping outside it.
- A change of `devicePixelRatio` without a resize (moving the window to another screen) keeps the old backing-store density until the next resize.
- One bundle (≈ 461 KB, 148 KB gzip); route-level code splitting later if pages grow.
