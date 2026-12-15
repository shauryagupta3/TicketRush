import { ApiError } from '@/api/errors'

/** A sentence for a form-level error, chosen by error code. */
export function authErrorMessage(error: unknown): string {
  if (!(error instanceof ApiError)) return 'Something went wrong. Please try again.'
  switch (error.code) {
    case 'INVALID_CREDENTIALS':
      return 'The email or password is not correct.'
    case 'ACCOUNT_LOCKED': {
      const minutes = error.retryAfter ? Math.ceil(error.retryAfter / 60) : undefined
      return minutes
        ? `Too many failed attempts. Try again in ${minutes} minute${minutes === 1 ? '' : 's'}.`
        : 'Too many failed attempts. Try again later.'
    }
    case 'ACCOUNT_DISABLED':
      return 'This account has been disabled.'
    case 'EMAIL_TAKEN':
      return 'An account with this email already exists.'
    case 'VALIDATION_FAILED':
      return 'Please correct the highlighted fields.'
    case 'NETWORK_ERROR':
      return error.message
    default:
      return error.message || 'Something went wrong. Please try again.'
  }
}

/** Field errors for a form, including EMAIL_TAKEN shown on the email field. */
export function authFieldErrors(error: unknown): Record<string, string> {
  if (!(error instanceof ApiError)) return {}
  if (error.code === 'EMAIL_TAKEN') return { email: 'An account with this email already exists.' }
  return error.fields
}
