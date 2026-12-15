import '@testing-library/jest-dom/vitest'
import { cleanup } from '@testing-library/react'
import { afterAll, afterEach, beforeAll } from 'vitest'

import { resetRefreshState } from '@/api/client'
import { resetAuthStore } from '@/auth/store'

import { server } from './server'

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
