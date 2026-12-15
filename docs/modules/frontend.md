# Module: frontend

The React single-page app in `frontend/`. Demo quality, built step by step next to the backend (spec 17).

- **Stack:** React 19, TypeScript 7, Vite 8, React Router 8, TanStack Query 5, Zustand 5, Tailwind 4, shadcn/ui (Base UI), Vitest 5, Testing Library, MSW 3
- **Decisions:** ADR-0013 (foundation), ADR-0012 (tokens), ADR-0011 (API contract)

## Layout

```
frontend/src/
  main.tsx                 start-up: CSS, session bootstrap, router, query client
  app/
    routes.tsx             every page (also mounted by tests)
    AppShell.tsx           header, navigation, account actions, <Outlet/>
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
  pages/                   one component per route
  components/
    FormField.tsx          label + input + hint + error, accessible
    ui/                    shadcn components (generated, owned by us)
  lib/utils.ts             cn() re-export
  test/                    MSW server, renderApp(), setup
```

`@/` means `src/` in imports.

## Where state lives

| State | Where | Example |
|---|---|---|
| Server data | TanStack Query (`useQuery`, `useMutation`) | `/me`, `/version`, later events and orders |
| Session | Zustand `useAuthStore` | `status`, `accessToken`, `user` |
| Form input | Component `useState` | email, password |
| Page location | React Router | `/login?next=/account` |

Never copy server data into Zustand; ask TanStack Query.

## Talking to the API

```ts
import { api } from '@/api/client'
import { unwrap } from '@/api/errors'

const me = useQuery({ queryKey: ['me'], queryFn: () => unwrap(api.GET('/me')) })
```

- Paths, parameters, bodies and responses are typed from the OpenAPI spec.
- `unwrap` returns the data or throws an `ApiError` (`code`, `status`, `fields`, `retryAfter`, `requestId`). Branch on `code`, never on the message.
- The auth middleware adds `Authorization: Bearer <token>` and handles expiry (below). Nothing else in the app touches tokens.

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

## Pages so far

| Route | Page | Access |
|---|---|---|
| `/` | Home (placeholder until the event list, step 10) and API status | public |
| `/login` | Log in; `?next=` returns the user where they came from (in-app paths only) | public |
| `/register` | Create an account (password ≥ 10 characters) | public |
| `/account` | The user's account from `GET /me` | logged in |
| `*` | Not found | public |

## Adding a page

1. Create `src/pages/ThingPage.tsx`.
2. Add it to `src/app/routes.tsx`; wrap it in `<RequireAuth>` if it needs a logged-in user (role checks come with the organizer pages).
3. Load data with `useQuery` + `unwrap(api.GET(...))`; change data with `useMutation`.
4. Test it with `renderApp('/thing')` and MSW handlers (`server.use(http.get(apiURL('/thing'), ...))`).

## UI components

shadcn components are added with `pnpm dlx shadcn@4.24.1 add <name>` (run in `frontend/`) and then belong to us. Current: button, input, label, card, alert. They use Base UI primitives and the `cn` package for class merging.

## Testing

- `renderApp(path, { auth })` mounts the real routes in a memory router with a fresh query client; `auth: 'authenticated'` logs in a test user.
- MSW (`src/test/server.ts`) fakes the API at the network level, so the real client and middleware run. Defaults: healthy `/version`, no session (`/auth/refresh` → 401), logout → 204.
- Any request without a handler fails the test (`onUnhandledFrame: 'error'`), and a test proves that guard is active.
- Query by role and label, as a user would.

## Known limits

- Anonymous visitors see one 401 (`/auth/refresh`) in the browser console on every page load.
- No dark mode toggle, no toasts yet.
- Mobile layout (360 px) relies on wrapping flex layouts; not yet checked on a real narrow viewport.
- One bundle (≈ 419 KB before compression); route-level code splitting later if pages grow.
