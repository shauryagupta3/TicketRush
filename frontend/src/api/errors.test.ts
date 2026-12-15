import { describe, expect, it } from 'vitest'

import { ApiError, toApiError, unwrap } from './errors'

describe('toApiError', () => {
  it('reads code, message, field errors, request id and Retry-After', () => {
    const response = new Response(null, { status: 403, headers: { 'Retry-After': '120' } })
    const err = toApiError(
      {
        error: {
          code: 'ACCOUNT_LOCKED',
          message: 'Locked.',
          details: { fields: { email: 'is required', bad: 3 } },
          request_id: 'req-1',
        },
      },
      response,
    )

    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({
      code: 'ACCOUNT_LOCKED',
      message: 'Locked.',
      status: 403,
      requestId: 'req-1',
      retryAfter: 120,
    })
    expect(err.fields).toEqual({ email: 'is required' })
  })

  it('copes with an answer that is not in the error format', () => {
    const err = toApiError(undefined, new Response(null, { status: 502 }))
    expect(err).toMatchObject({ code: 'UNEXPECTED_RESPONSE', status: 502, fields: {} })
    expect(err.retryAfter).toBeUndefined()
  })
})

describe('unwrap', () => {
  it('returns data on success', async () => {
    await expect(
      unwrap(Promise.resolve({ data: 42, response: new Response(null, { status: 200 }) })),
    ).resolves.toBe(42)
  })

  it('throws ApiError on an error answer', async () => {
    const call = Promise.resolve({
      error: { error: { code: 'NOT_FOUND', message: 'Gone.' } },
      response: new Response(null, { status: 404 }),
    })
    await expect(unwrap(call)).rejects.toMatchObject({ code: 'NOT_FOUND', status: 404 })
  })

  it('throws NETWORK_ERROR when there is no answer', async () => {
    await expect(unwrap(Promise.reject(new TypeError('fetch failed')))).rejects.toMatchObject({
      code: 'NETWORK_ERROR',
      status: 0,
    })
  })
})
