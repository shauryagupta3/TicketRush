import type { ReactNode } from 'react'
import { Navigate, useLocation } from 'react-router'

import { useAuthStore } from './store'

/**
 * Wraps pages that need a logged-in user. While the app is still asking the
 * server whether a session exists, it shows a short notice instead of
 * redirecting (otherwise a page reload would always bounce to the login
 * page). Anonymous users go to /login?next=<this page>.
 */
export function RequireAuth({ children }: { children: ReactNode }) {
  const status = useAuthStore((s) => s.status)
  const location = useLocation()

  if (status === 'unknown') {
    return (
      <p className="text-muted-foreground p-6 text-sm" role="status">
        Checking your session…
      </p>
    )
  }
  if (status === 'anonymous') {
    const next = location.pathname + location.search
    return <Navigate to={`/login?next=${encodeURIComponent(next)}`} replace />
  }
  return children
}
