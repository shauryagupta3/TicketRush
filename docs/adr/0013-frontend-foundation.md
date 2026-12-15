# 0013. Frontend foundation: state split, in-memory tokens, shadcn on Base UI, MSW tests

- **Status:** Accepted
- **Date:** 2026-12-15
- **Step:** 06

## Context

The frontend is a demo-quality single-page app built step by step next to the backend. Before the first real pages it needed answers to: where each kind of state lives, how the access token is kept and renewed, which UI kit to use, how forms report errors, and how to test pages without a running backend.

## Decisions

| Question | Choice | Alternatives considered |
|---|---|---|
| Server data (events, orders, the current user) | **TanStack Query** | Zustand or `useEffect` fetches: no caching, deduplication or refetching |
| Client state (session, later selected seats) | **Zustand**, never a copy of server data | React context: re-renders every consumer on each change |
| Access token storage | **Memory only** (Zustand store); a page load restores it by calling `/auth/refresh` with the HttpOnly cookie | `localStorage`: readable by any script on the page (XSS) |
| Token renewal | **Reactive**: on a 401, one shared ("single-flight") refresh, then each failed request retries once with its original body | Timer before expiry: still needs the 401 path for sleep/clock cases, so it adds code without removing any |
| Refresh call | A separate client without the auth middleware | Same client: a failing refresh could trigger another refresh |
| Offline during refresh | Keep the session, return the 401 | Clearing the session would log users out for a flaky network |
| Redirect after login | Only in-app paths (`/...`, not `//...` or `\`) | Any `next=` value: an open redirect |
| UI kit | **shadcn/ui**, current style (`base-nova`) built on **Base UI** and the `cn` package; components copied into `src/components/ui` | Radix-based shadcn styles (older); a component library dependency |
| Forms | Controlled inputs, server is the authority for validation (field errors from `VALIDATION_FAILED`), small client hints | react-hook-form + zod: worth it for big forms; not needed for two fields, revisit for organizer forms (step 32) |
| Tests | **Vitest + Testing Library + MSW**: the real client code runs against a fake API at the network level; unmocked requests fail the test | Mocking `fetch` or modules: skips the middleware, which is the code most worth testing |

## Consequences

- A page load costs one `/auth/refresh` call; anonymous visitors see that call answer 401 in the browser console (browsers log every 4xx). Harmless, documented.
- Many requests failing with 401 at once produce exactly one refresh (tested).
- shadcn components are our code now: upgrades are manual (`pnpm dlx shadcn@<version> add`), and their files are excluded from one lint rule.
- MSW 3 renamed `onUnhandledRequest` to `onUnhandledFrame` and ignores the old name silently; a test proves unmocked requests fail, by checking MSW's own error rather than "any failure".

## References

`frontend/src/api/client.ts`, `frontend/src/auth/`, `frontend/src/test/`, [modules/frontend.md](../modules/frontend.md), ADR-0012.
