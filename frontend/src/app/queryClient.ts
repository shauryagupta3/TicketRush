import { QueryClient } from '@tanstack/react-query'

import { ApiError } from '@/api/errors'

/**
 * Server data (events, orders, the current user) lives in TanStack Query,
 * not in Zustand: it caches, deduplicates and refetches.
 *
 * Client errors (4xx) are not retried: asking again will not change the
 * answer. Network errors and 5xx are retried twice.
 */
export function newQueryClient() {
  return new QueryClient({
    defaultOptions: {
      queries: {
        staleTime: 30_000,
        retry: (failureCount, error) => {
          if (error instanceof ApiError && error.status >= 400 && error.status < 500) return false
          return failureCount < 2
        },
      },
      mutations: { retry: false },
    },
  })
}
