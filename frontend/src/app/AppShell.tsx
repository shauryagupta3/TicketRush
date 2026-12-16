import { useQueryClient } from '@tanstack/react-query'
import { Ticket } from 'lucide-react'
import { Link, NavLink, Outlet, useNavigate } from 'react-router'

import { logout } from '@/auth/actions'
import { useAuthStore } from '@/auth/store'
import { Button, buttonVariants } from '@/components/ui/button'

import { ApiVersion } from './ApiVersion'

/** The frame around every page: header with navigation and account actions. */
export function AppShell() {
  const status = useAuthStore((s) => s.status)
  const user = useAuthStore((s) => s.user)
  const queryClient = useQueryClient()
  const navigate = useNavigate()

  async function onLogout() {
    await logout().catch(() => undefined)
    // Cached data belonged to the previous user.
    queryClient.clear()
    void navigate('/')
  }

  return (
    <div className="flex min-h-svh flex-col">
      <header className="border-b">
        <div className="mx-auto flex max-w-5xl flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3">
          <Link to="/" className="flex items-center gap-2 font-semibold">
            <Ticket className="size-5" aria-hidden />
            TicketRush
          </Link>
          <nav className="flex items-center gap-1 text-sm">
            <NavLink
              to="/"
              end
              className={({ isActive }) =>
                buttonVariants({ variant: isActive ? 'secondary' : 'ghost', size: 'sm' })
              }
            >
              Events
            </NavLink>
          </nav>
          <div className="ml-auto flex items-center gap-2 text-sm">
            {status === 'authenticated' && user && (
              <>
                <Link to="/account" className={buttonVariants({ variant: 'ghost', size: 'sm' })}>
                  {user.email}
                </Link>
                <Button variant="outline" size="sm" onClick={() => void onLogout()}>
                  Log out
                </Button>
              </>
            )}
            {status === 'anonymous' && (
              <>
                <Link to="/login" className={buttonVariants({ variant: 'ghost', size: 'sm' })}>
                  Log in
                </Link>
                <Link to="/register" className={buttonVariants({ size: 'sm' })}>
                  Sign up
                </Link>
              </>
            )}
          </div>
        </div>
      </header>
      <main className="mx-auto w-full max-w-5xl flex-1 px-4 py-6">
        <Outlet />
      </main>
      <footer className="border-t">
        <div className="mx-auto max-w-5xl px-4 py-3">
          <ApiVersion />
        </div>
      </footer>
    </div>
  )
}
