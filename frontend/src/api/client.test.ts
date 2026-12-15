import { delay, http, HttpResponse } from 'msw'
import createClient from 'openapi-fetch'
import { describe, expect, it } from 'vitest'

import { useAuthStore } from '@/auth/store'
import { apiError, apiURL, server, sessionWith, testUser } from '@/test/server'

import { api, authMiddleware, bootstrapSession } from './client'

function loggedInWith(token: string) {
  useAuthStore.getState().setSession(sessionWith(token))
}

/** GET /me answers 200 only to `Bearer <valid>`, otherwise 401. */
function meAcceptsOnly(valid: string) {
  const seen: string[] = []
  server.use(
    http.get(apiURL('/me'), ({ request }) => {
      const auth = request.headers.get('Authorization') ?? ''
      seen.push(auth)
      return auth === `Bearer ${valid}`
        ? HttpResponse.json(testUser)
        : apiError(401, 'UNAUTHENTICATED')
    }),
  )
  return seen
}

/** POST /auth/refresh succeeds with `newToken`, slowly, and counts calls. */
function refreshGives(newToken: string) {
  const calls = { count: 0 }
  server.use(
    http.post(apiURL('/auth/refresh'), async () => {
      calls.count++
      await delay(30)
      return HttpResponse.json(sessionWith(newToken))
    }),
  )
  return calls
}

describe('auth middleware', () => {
  it('sends the access token', async () => {
    loggedInWith('token-1')
    const seen = meAcceptsOnly('token-1')

    const { data } = await api.GET('/me')

    expect(data?.email).toBe(testUser.email)
    expect(seen).toEqual(['Bearer token-1'])
  })

  it('refreshes once for many parallel 401s and retries them all', async () => {
    loggedInWith('expired')
    meAcceptsOnly('fresh')
    const refresh = refreshGives('fresh')

    const results = await Promise.all([api.GET('/me'), api.GET('/me'), api.GET('/me')])

    expect(results.map((r) => r.response.status)).toEqual([200, 200, 200])
    expect(refresh.count).toBe(1)
    expect(useAuthStore.getState().accessToken).toBe('fresh')
  })

  it('logs out locally and returns the 401 when the session has ended', async () => {
    loggedInWith('expired')
    meAcceptsOnly('fresh')
    // default handler: refresh answers 401

    const { response, error } = await api.GET('/me')

    expect(response.status).toBe(401)
    expect(error?.error.code).toBe('UNAUTHENTICATED')
    expect(useAuthStore.getState().status).toBe('anonymous')
  })

  it('stays logged in when the refresh fails because of the network', async () => {
    loggedInWith('expired')
    meAcceptsOnly('fresh')
    server.use(http.post(apiURL('/auth/refresh'), () => HttpResponse.error()))

    const { response } = await api.GET('/me')

    expect(response.status).toBe(401)
    expect(useAuthStore.getState().status).toBe('authenticated')
  })

  it('does not refresh for anonymous users', async () => {
    useAuthStore.getState().clear()
    meAcceptsOnly('fresh')
    const refresh = refreshGives('fresh')

    const { response } = await api.GET('/me')

    expect(response.status).toBe(401)
    expect(refresh.count).toBe(0)
  })

  it('retries only once: a second 401 is returned as is', async () => {
    loggedInWith('expired')
    meAcceptsOnly('never-valid')
    const refresh = refreshGives('fresh-but-rejected')

    const { response } = await api.GET('/me')

    expect(response.status).toBe(401)
    expect(refresh.count).toBe(1)
  })

  it('retries a request with its original body', async () => {
    loggedInWith('expired')
    refreshGives('fresh')
    const bodies: unknown[] = []
    server.use(
      http.post(apiURL('/echo'), async ({ request }) => {
        bodies.push(await request.json())
        return request.headers.get('Authorization') === 'Bearer fresh'
          ? HttpResponse.json({ ok: true })
          : apiError(401, 'UNAUTHENTICATED')
      }),
    )
    // A throwaway client with the same middleware, for an endpoint with a body.
    const client = createClient<Record<string, never>>({
      baseUrl: apiURL(''),
      fetch: (request) => globalThis.fetch(request),
    })
    client.use(authMiddleware)

    // @ts-expect-error -- /echo is not in the spec; it exists only in this test.
    const { response } = await client.POST('/echo', { body: { seats: [1, 2] } })

    expect(response.status).toBe(200)
    expect(bodies).toEqual([{ seats: [1, 2] }, { seats: [1, 2] }])
  })

  it('never refreshes because of an auth endpoint (no refresh loop)', async () => {
    loggedInWith('token-1')
    const refresh = refreshGives('fresh')
    server.use(http.post(apiURL('/auth/login'), () => apiError(401, 'INVALID_CREDENTIALS')))

    const { response } = await api.POST('/auth/login', { body: { email: 'a@b.c', password: 'x' } })

    expect(response.status).toBe(401)
    expect(refresh.count).toBe(0)
  })
})

describe('test safety net', () => {
  // Guards src/test/setup.ts: if MSW renames its option again (it did from
  // v2 to v3), unmocked requests would silently pass. They must fail.
  it('fails requests that have no MSW handler', async () => {
    // Checking only that the request fails is not enough: with the guard off
    // it would still fail, with "connection refused" from the real network.
    // The cause must be MSW refusing it.
    const failure = await globalThis.fetch(apiURL('/not-mocked-anywhere')).then(
      () => undefined,
      (error: unknown) => error as Error,
    )
    expect(String(failure?.cause)).toMatch(
      /\[MSW\] Cannot bypass a request when using the "error" strategy/,
    )
  })
})

describe('bootstrapSession', () => {
  it('restores the session from the refresh cookie', async () => {
    refreshGives('restored')

    await bootstrapSession()

    expect(useAuthStore.getState()).toMatchObject({
      status: 'authenticated',
      accessToken: 'restored',
    })
  })

  it('ends anonymous without a session', async () => {
    await bootstrapSession()
    expect(useAuthStore.getState().status).toBe('anonymous')
  })

  it('ends anonymous when the server cannot be reached', async () => {
    server.use(http.post(apiURL('/auth/refresh'), () => HttpResponse.error()))
    await bootstrapSession()
    expect(useAuthStore.getState().status).toBe('anonymous')
  })
})
