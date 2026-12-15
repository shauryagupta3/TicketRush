import { api, rawApi } from '@/api/client'
import { unwrap } from '@/api/errors'

import { useAuthStore } from './store'

/** Logs in; on success the session is in the store. Throws ApiError. */
export async function login(email: string, password: string) {
  const session = await unwrap(rawApi.POST('/auth/login', { body: { email, password } }))
  useAuthStore.getState().setSession(session)
  return session
}

/** Creates an account and logs it in. Throws ApiError. */
export async function register(email: string, password: string) {
  const session = await unwrap(rawApi.POST('/auth/register', { body: { email, password } }))
  useAuthStore.getState().setSession(session)
  return session
}

/**
 * Ends the session on the server (revokes the refresh cookie) and forgets
 * the access token. The local state is cleared even if the server cannot be
 * reached: the user asked to be logged out.
 */
export async function logout() {
  try {
    await rawApi.POST('/auth/logout')
  } finally {
    useAuthStore.getState().clear()
  }
}

/** The logged-in user from the server. Throws ApiError. */
export function fetchMe() {
  return unwrap(api.GET('/me'))
}

/**
 * Where to go after login. Only paths inside this app are allowed, so a
 * crafted link like /login?next=https://evil.example cannot send a user who
 * just logged in to another site (open redirect).
 */
export function safeNext(next: string | null): string {
  if (!next || !next.startsWith('/') || next.startsWith('//') || next.includes('\\')) return '/'
  return next
}
