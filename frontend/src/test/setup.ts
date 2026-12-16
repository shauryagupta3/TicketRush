import '@testing-library/jest-dom/vitest'
import { cleanup } from '@testing-library/react'
import { afterAll, afterEach, beforeAll } from 'vitest'

import { resetRefreshState } from '@/api/client'
import { resetAuthStore } from '@/auth/store'

import { server } from './server'

// jsdom has no canvas: getContext returns null after printing a "not
// implemented" error. Return null quietly; the seat map handles a missing
// context (and its drawing code is tested with a fake context instead).
HTMLCanvasElement.prototype.getContext = (() =>
  null) as typeof HTMLCanvasElement.prototype.getContext

// Any request without a handler fails the test, so nothing reaches a real
// network. (MSW 3 calls this onUnhandledFrame; it was onUnhandledRequest in
// MSW 2 and is silently ignored under the old name.)
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))

afterEach(() => {
  cleanup()
  server.resetHandlers()
  resetAuthStore()
  resetRefreshState()
})

afterAll(() => server.close())
