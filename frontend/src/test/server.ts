import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'

import type { Session, User } from '@/auth/store'

import { eventPage, testEvents } from './catalogue'
import { apiURL } from './urls'

export { apiURL }

/**
 * A fake API at the network level (MSW): the app's real client code,
 * middleware included, runs against it. Each test adds the handlers it needs
 * with server.use(...); these defaults describe "no session, API healthy,
 * three upcoming events" (fixtures in ./catalogue.ts).
 */
export const testUser: User = {
  id: '01a27811-5a9c-7d08-a213-7196ec6eeb3c',
  email: 'ana@example.com',
  role: 'customer',
  created_at: '2026-12-15T10:00:00Z',
}

export function sessionWith(accessToken: string, user: User = testUser): Session {
  return { access_token: accessToken, token_type: 'Bearer', expires_in: 900, user }
}

export function apiError(
  status: number,
  code: string,
  message = code,
  details?: Record<string, unknown>,
) {
  return HttpResponse.json(
    { error: { code, message, details, request_id: 'req-test' } },
    { status },
  )
}

export const defaultHandlers = [
  http.get(apiURL('/version'), () =>
    HttpResponse.json({
      version: 'dev',
      commit: 'abc1234',
      go_version: 'go1.27.4',
      environment: 'development',
      server_time: '2026-12-15T10:00:00Z',
    }),
  ),
  http.post(apiURL('/auth/refresh'), () => apiError(401, 'UNAUTHENTICATED')),
  http.post(apiURL('/auth/logout'), () => new HttpResponse(null, { status: 204 })),
  // The home page lists events, so most page tests need this.
  http.get(apiURL('/events'), () => HttpResponse.json(eventPage(testEvents))),
]

export const server = setupServer(...defaultHandlers)
