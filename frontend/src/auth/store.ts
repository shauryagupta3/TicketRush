import { create } from 'zustand'

import type { components } from '@/api/schema.gen'

export type Session = components['schemas']['Session']
export type User = components['schemas']['User']

/**
 * - `unknown`: the app just started and is asking the server (refresh cookie)
 *   whether a session exists.
 * - `authenticated`: an access token is in memory.
 * - `anonymous`: nobody is logged in.
 */
export type AuthStatus = 'unknown' | 'authenticated' | 'anonymous'

interface AuthState {
  status: AuthStatus
  /** Kept in memory only, never in localStorage (ADR-0012). */
  accessToken: string | null
  user: User | null
  setSession: (session: Session) => void
  clear: () => void
}

/**
 * Client-side auth state. The long-lived credential (the refresh token) is in
 * an HttpOnly cookie the page cannot read; this store holds only the
 * short-lived access token, so reloading the page loses it and the app asks
 * the server for a new one (see bootstrapSession).
 */
export const useAuthStore = create<AuthState>()((set) => ({
  status: 'unknown',
  accessToken: null,
  user: null,
  setSession: (session) =>
    set({ status: 'authenticated', accessToken: session.access_token, user: session.user }),
  clear: () => set({ status: 'anonymous', accessToken: null, user: null }),
}))

/** Back to the start-up state; for tests. */
export function resetAuthStore() {
  useAuthStore.setState({ status: 'unknown', accessToken: null, user: null })
}
