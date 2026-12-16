import { ApiError } from '@/api/errors'

/** A sentence for a failed load, chosen by error code. */
export function loadErrorMessage(error: unknown): string {
  if (!(error instanceof ApiError)) return 'Something went wrong. Please try again.'
  switch (error.code) {
    case 'NETWORK_ERROR':
      return error.message
    case 'RATE_LIMITED':
      return error.retryAfter
        ? `Too many requests. Try again in ${error.retryAfter} seconds.`
        : 'Too many requests. Try again in a moment.'
    case 'NOT_FOUND':
      return 'There is nothing at this address.'
    default:
      return error.status >= 500
        ? 'The server had a problem. Please try again.'
        : error.message || 'Something went wrong. Please try again.'
  }
}

/** True for errors that mean "there is nothing at this address". */
export function isNotFound(error: unknown): boolean {
  // A malformed id in the address is rejected by the API's parameter
  // validation (VALIDATION_FAILED); to a visitor that is also "not found".
  return (
    error instanceof ApiError && (error.code === 'NOT_FOUND' || error.code === 'VALIDATION_FAILED')
  )
}
