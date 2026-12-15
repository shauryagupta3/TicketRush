import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import App from './App'
import type { Schemas } from './api/client'

const version: Schemas['Version'] = {
  version: 'dev',
  commit: 'abc1234',
  go_version: 'go1.27.4',
  environment: 'development',
  server_time: '2026-12-14T10:00:00Z',
}

function stubFetch(response: Response | Error) {
  const fetchMock = vi.fn(async (_request: Request) => {
    if (response instanceof Error) throw response
    return response
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('App', () => {
  it('shows the product name', () => {
    stubFetch(new Error('offline'))
    render(<App />)
    expect(screen.getByRole('heading', { name: 'TicketRush' })).toBeInTheDocument()
  })

  it('shows the API version from GET /api/v1/version', async () => {
    const fetchMock = stubFetch(Response.json(version))

    render(<App />)

    expect(await screen.findByText('API dev (abc1234) running in development')).toBeInTheDocument()
    const request = fetchMock.mock.calls[0]?.[0]
    expect(request && new URL(request.url).pathname).toBe('/api/v1/version')
  })

  it('says so when the API cannot be reached', async () => {
    stubFetch(new Error('connection refused'))

    render(<App />)

    expect(await screen.findByText('The API is not reachable.')).toBeInTheDocument()
  })

  it('treats an error response as unreachable', async () => {
    stubFetch(Response.json({ error: { code: 'SERVICE_BUSY', message: 'busy' } }, { status: 503 }))

    render(<App />)

    expect(await screen.findByText('The API is not reachable.')).toBeInTheDocument()
  })
})
