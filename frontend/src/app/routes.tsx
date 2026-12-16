import type { RouteObject } from 'react-router'

import { RequireAuth } from '@/auth/RequireAuth'
import { AccountPage } from '@/pages/AccountPage'
import { EventDetailPage } from '@/pages/EventDetailPage'
import { EventListPage } from '@/pages/EventListPage'
import { LoginPage } from '@/pages/LoginPage'
import { NotFoundPage } from '@/pages/NotFoundPage'
import { RegisterPage } from '@/pages/RegisterPage'
import { SeatMapPage } from '@/pages/SeatMapPage'

import { AppShell } from './AppShell'

/**
 * Every page of the app. Exported as data so tests can mount the same routes
 * in a memory router (see src/test/render.tsx).
 */
export const routes: RouteObject[] = [
  {
    element: <AppShell />,
    children: [
      { path: '/', element: <EventListPage /> },
      { path: '/events/:eventId', element: <EventDetailPage /> },
      { path: '/events/:eventId/seats', element: <SeatMapPage /> },
      { path: '/login', element: <LoginPage /> },
      { path: '/register', element: <RegisterPage /> },
      {
        path: '/account',
        element: (
          <RequireAuth>
            <AccountPage />
          </RequireAuth>
        ),
      },
      { path: '*', element: <NotFoundPage /> },
    ],
  },
]
