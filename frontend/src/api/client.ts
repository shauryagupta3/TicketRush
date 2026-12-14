import createClient from 'openapi-fetch'

import type { components, paths } from './schema.gen'

/**
 * Typed client for the TicketRush API. Paths, parameters, request bodies and
 * responses are all checked against backend/api/openapi.yaml at compile time
 * (types generated into schema.gen.ts by `pnpm gen:api`).
 *
 * The base URL is absolute, built from the page's own origin, so the same
 * code works in the browser (where Vite proxies /api to the Go server) and in
 * tests (where Node's fetch needs absolute URLs).
 */
export const api = createClient<paths>({
  baseUrl: new URL('/api/v1', window.location.origin).href,
  // Look fetch up on every call instead of capturing it once, so tests can
  // replace it.
  fetch: (request) => globalThis.fetch(request),
})

export type Schemas = components['schemas']
export type ApiError = Schemas['ErrorBody']
