import createClient, { type Middleware } from 'openapi-fetch'

import { useAuthStore } from '@/auth/store'

import type { components, paths } from './schema.gen'

/**
 * Typed clients for the TicketRush API. Paths, parameters, request bodies and
 * responses are all checked against backend/api/openapi.yaml at compile time
 * (types generated into schema.gen.ts by `pnpm gen:api`).
 *
 * The base URL is absolute, built from the page's own origin, so the same
 * code works in the browser (where Vite proxies /api to the Go server) and in
 * tests (where Node's fetch needs absolute URLs).
 */
function newClient() {
  return createClient<paths>({
    baseUrl: new URL('/api/v1', window.location.origin).href,
    // Look fetch up on every call instead of capturing it once, so tests
    // (and MSW) can replace it.
    fetch: (request) => globalThis.fetch(request),
  })
}

/**
 * The client without the auth middleware. Used for the refresh call itself,
 * so a failing refresh can never trigger another refresh.
 */
export const rawApi = newClient()

/** The client every component uses. */
export const api = newClient()

// ---------------------------------------------------------------------------
// Single-flight refresh
// ---------------------------------------------------------------------------

let refreshInFlight: Promise<boolean> | null = null

/**
 * Asks the server for a new access token using the refresh cookie.
 *
 * However many callers ask at the same time, only one request is sent and
 * all of them wait for its result. This matters: when the access token
 * expires, every request on screen fails with 401 at once, and sending one
 * refresh per request would rotate the cookie several times in parallel.
 *
 * Resolves true with a new session in the store; false (and the store
 * cleared) when the session has ended. Network failures reject and leave the
 * store untouched: being offline is not being logged out.
 */
export function refreshSession(): Promise<boolean> {
  refreshInFlight ??= doRefresh().finally(() => {
    refreshInFlight = null
  })
  return refreshInFlight
}

async function doRefresh(): Promise<boolean> {
  const { data } = await rawApi.POST('/auth/refresh')
  if (data) {
    useAuthStore.getState().setSession(data)
    return true
  }
  useAuthStore.getState().clear()
  return false
}

// ---------------------------------------------------------------------------
// Auth middleware: attach the token, refresh once on 401, retry
// ---------------------------------------------------------------------------

/** Copies of outgoing requests, kept until their answer arrives, for a retry. */
const retryCopies = new Map<string, Request>()

function isAuthEndpoint(url: string): boolean {
  return new URL(url).pathname.startsWith('/api/v1/auth/')
}

function withToken(request: Request, token: string | null): Request {
  if (token) request.headers.set('Authorization', `Bearer ${token}`)
  return request
}

export const authMiddleware: Middleware = {
  onRequest({ request, id }) {
    withToken(request, useAuthStore.getState().accessToken)
    if (!isAuthEndpoint(request.url)) {
      // The body can be read only once; keep an unread copy for a retry.
      retryCopies.set(id, request.clone())
    }
    return request
  },

  async onResponse({ response, id }) {
    const copy = retryCopies.get(id)
    retryCopies.delete(id)
    if (response.status !== 401 || !copy) return response
    if (useAuthStore.getState().status === 'anonymous') return response

    let refreshed: boolean
    try {
      refreshed = await refreshSession()
    } catch {
      return response
    }
    if (!refreshed) return response

    // Retry once with the new token. A second 401 is returned as is.
    return globalThis.fetch(withToken(copy, useAuthStore.getState().accessToken))
  },

  onError({ id }) {
    retryCopies.delete(id)
  },
}

api.use(authMiddleware)

/**
 * At start-up: the access token is gone after a page load, but the refresh
 * cookie may still be valid. Ask once; the store ends up `authenticated` or
 * `anonymous`. A network failure counts as anonymous for now.
 */
export async function bootstrapSession(): Promise<void> {
  try {
    await refreshSession()
  } catch {
    useAuthStore.getState().clear()
  }
}

/** Forget any refresh in progress; for tests. */
export function resetRefreshState() {
  refreshInFlight = null
  retryCopies.clear()
}

export type Schemas = components['schemas']
export type ApiErrorBody = Schemas['ErrorBody']
