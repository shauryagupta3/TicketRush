import type { components } from './schema.gen'

type ErrorBody = components['schemas']['ErrorBody']

/**
 * An error answer from the API (docs/spec.md 16.3), or a network failure
 * (code NETWORK_ERROR, status 0). Components branch on `code`, never on the
 * message text.
 */
export class ApiError extends Error {
  readonly code: string
  readonly status: number
  /** Per-field messages from VALIDATION_FAILED, keyed by field name. */
  readonly fields: Record<string, string>
  readonly details: Record<string, unknown>
  readonly requestId?: string
  /** Seconds from the Retry-After header (RATE_LIMITED, ACCOUNT_LOCKED). */
  readonly retryAfter?: number

  constructor(init: {
    code: string
    message: string
    status: number
    details?: Record<string, unknown>
    requestId?: string
    retryAfter?: number
  }) {
    super(init.message)
    this.name = 'ApiError'
    this.code = init.code
    this.status = init.status
    this.details = init.details ?? {}
    this.fields = fieldsFrom(this.details)
    this.requestId = init.requestId
    this.retryAfter = init.retryAfter
  }
}

function fieldsFrom(details: Record<string, unknown>): Record<string, string> {
  const fields = details['fields']
  if (fields === null || typeof fields !== 'object') return {}
  return Object.fromEntries(
    Object.entries(fields).filter(
      (entry): entry is [string, string] => typeof entry[1] === 'string',
    ),
  )
}

/** Builds an ApiError from an openapi-fetch error result. */
export function toApiError(body: ErrorBody | undefined, response: Response): ApiError {
  const retryAfter = Number(response.headers.get('Retry-After'))
  return new ApiError({
    code: body?.error.code ?? 'UNEXPECTED_RESPONSE',
    message: body?.error.message ?? `The server answered ${response.status}.`,
    status: response.status,
    details: body?.error.details,
    requestId: body?.error.request_id,
    retryAfter: Number.isFinite(retryAfter) && retryAfter > 0 ? retryAfter : undefined,
  })
}

/** The error for a request that never got an answer. */
export function networkError(cause: unknown): ApiError {
  const error = new ApiError({
    code: 'NETWORK_ERROR',
    message: 'Could not reach the server. Check your connection and try again.',
    status: 0,
  })
  error.cause = cause
  return error
}

/**
 * Turns an openapi-fetch call into data-or-throw, which is what TanStack
 * Query expects:
 *
 *   const me = await unwrap(api.GET('/me'))
 */
export async function unwrap<T>(
  call: Promise<{ data?: T; error?: ErrorBody; response: Response }>,
): Promise<T> {
  let result: { data?: T; error?: ErrorBody; response: Response }
  try {
    result = await call
  } catch (cause) {
    throw networkError(cause)
  }
  if (result.error !== undefined || !result.response.ok) {
    throw toApiError(result.error, result.response)
  }
  return result.data as T
}
