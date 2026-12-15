import { QueryClientProvider } from '@tanstack/react-query'
import { render } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createMemoryRouter } from 'react-router'
import { RouterProvider } from 'react-router/dom'

import { newQueryClient } from '@/app/queryClient'
import { routes } from '@/app/routes'
import { type AuthStatus, useAuthStore } from '@/auth/store'

import { sessionWith } from './server'

interface RenderAppOptions {
  /** Auth state at start; 'authenticated' logs in testUser with token 'token-1'. */
  auth?: AuthStatus
}

/**
 * Mounts the whole app (same routes as production) at `path`, in a memory
 * router, with a fresh query client.
 */
export function renderApp(path = '/', { auth = 'anonymous' }: RenderAppOptions = {}) {
  if (auth === 'authenticated') {
    useAuthStore.getState().setSession(sessionWith('token-1'))
  } else {
    useAuthStore.setState({ status: auth, accessToken: null, user: null })
  }
  const router = createMemoryRouter(routes, { initialEntries: [path] })
  const queryClient = newQueryClient()
  queryClient.setDefaultOptions({ queries: { retry: false } })
  const utils = render(
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
  return { ...utils, router, queryClient, user: userEvent.setup() }
}
