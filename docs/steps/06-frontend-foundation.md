# Step 06 — Frontend foundation

- **Branch:** `step/06-frontend-foundation`
- **Phase:** 1 (Platform and auth)

## Goal

A real app shell for every later page: routing, styling and components, server-state handling, a typed API client that renews the session by itself, and the login, sign-up and account pages, all tested against a fake API and checked in a real browser against the real backend.

## What was built

| Path | Contents |
|---|---|
| `frontend/vite.config.ts`, `tsconfig*.json` | Tailwind v4 plugin, `@/` alias, dev proxy comment |
| `frontend/components.json`, `src/components/ui/`, `src/index.css` | shadcn/ui (style `base-nova`, Base UI primitives, `cn` package, Geist font): button, input, label, card, alert |
| `src/api/client.ts` | `api` (with auth middleware) and `rawApi`; single-flight `refreshSession`; retry once with the original body; `bootstrapSession` |
| `src/api/errors.ts` | `ApiError` (code, status, fields, details, requestId, retryAfter), `unwrap`, network errors |
| `src/auth/` | Zustand store (token in memory), login / register / logout / fetchMe, `safeNext` (no open redirect), error messages, `RequireAuth` |
| `src/app/` | Routes (shared with tests), app shell with account actions, query client defaults |
| `src/pages/` | Home (placeholder + API status), Login, Register, Account, Not found |
| `src/components/FormField.tsx` | Accessible labelled input with hint and error |
| `src/test/` | MSW fake API, `renderApp()`, setup that fails unmocked requests |
| Tests | 41 tests in 4 files |
| Docs | ADR-0013, `modules/frontend.md`, frontend section in `learn/refresh-token-rotation.md`, conventions, runbook, architecture, spec 17 |

## Decisions

See ADR-0013. In short: TanStack Query for server data, Zustand for the session, access token in memory only, one shared refresh on 401 then one retry, a separate client for the refresh call, offline ≠ logged out, only in-app `next=` redirects, shadcn on Base UI, controlled forms with server-side validation, MSW for tests.

## Found while building

1. **MSW 3 renamed `onUnhandledRequest` to `onUnhandledFrame`** and silently ignores the old name: the "no unmocked requests" guard was off. The TypeScript check caught it. Then a first guard test turned out to pass even with the guard off (an unmocked request also fails with "connection refused"); the final test checks for MSW's own error, and was shown to fail when the guard is disabled.
2. **shadcn's current style uses Base UI and a package named `cn`.** I checked that `cn` is shadcn's own package (repository `shadcn-ui/cn`) before keeping it, and removed `clsx` and `tailwind-merge`, which it replaces.
3. **shadcn's CLI works with TypeScript 7** when run through `pnpm dlx` (its own isolated install), unlike openapi-typescript in step 04.
4. In the browser, the active "Events" link looked unhighlighted right after sign-up: it was a screenshot taken during the button's CSS transition, confirmed by reading the computed style after in-app navigation. No change needed.

## How to verify

```powershell
git switch step/06-frontend-foundation
task fe:install
task check
task api        # terminal 1
task fe:dev     # terminal 2 → http://localhost:5173
```

In the browser: Sign up (a short password keeps the button disabled) → header shows your email → reload (still logged in) → click your email (account page) → Log out → reload (still logged out) → open /account (sent to /login?next=%2Faccount).

## Results when this step was built

| Check | Result |
|---|---|
| Frontend tests | 41 passed (4 files): middleware (token, single-flight, ended session, offline, anonymous, single retry, body retry, no auth-endpoint loop), bootstrap, errors, `safeNext`, login, register, protected pages, logout, home, not found, MSW guard |
| Guard test with the guard disabled | fails, as it must |
| `pnpm lint` / `format:check` / `typecheck` (TypeScript 7) / `build` | pass |
| `task check` | pass |
| Real browser (OpenCode in-app Chromium) against `task api` + Postgres | sign-up with client hint; refresh cookie invisible to JavaScript (`document.cookie` empty); session restored after reload via one `POST /auth/refresh`; account page from `GET /me`; logout; reload stays logged out; protected page redirect with `next` |

## Review checklist

- [ ] `src/api/client.ts`: the middleware and `refreshSession`, with the diagram in `modules/frontend.md`.
- [ ] `safeNext` rules in `src/auth/actions.ts`.
- [ ] The state split in ADR-0013 (Query vs Zustand vs component state).
- [ ] Not adding a form library yet.
- [ ] The look of the pages (run it): fine for a demo?

## Known limits

- Anonymous page loads show one 401 for `/auth/refresh` in the browser console.
- The 360 px layout has not been checked on a real narrow viewport yet.
- No toasts, dark mode toggle or loading skeletons.

## Follow-ups

- Step 07: venues (tables, JSON layout import with validation, layout endpoint, seed command with 2k and 20k seat venues and the demo admin and organizer accounts).
