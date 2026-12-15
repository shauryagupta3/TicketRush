import './index.css'

import { QueryClientProvider } from '@tanstack/react-query'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { createBrowserRouter } from 'react-router'
import { RouterProvider } from 'react-router/dom'

import { bootstrapSession } from '@/api/client'
import { newQueryClient } from '@/app/queryClient'
import { routes } from '@/app/routes'

const root = document.getElementById('root')
if (!root) {
  throw new Error('Missing #root element in index.html')
}

// The access token lives in memory, so a page load starts logged out; ask the
// server once whether the refresh cookie still holds a session.
void bootstrapSession()

const router = createBrowserRouter(routes)
const queryClient = newQueryClient()

createRoot(root).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  </StrictMode>,
)
