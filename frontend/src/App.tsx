import { useEffect, useState } from 'react'

import { api, type Schemas } from './api/client'

type ApiStatus =
  { state: 'checking' } | { state: 'ok'; version: Schemas['Version'] } | { state: 'unreachable' }

export default function App() {
  const [status, setStatus] = useState<ApiStatus>({ state: 'checking' })

  useEffect(() => {
    let cancelled = false
    api
      .GET('/version')
      .then(({ data }) => {
        if (!cancelled) setStatus(data ? { state: 'ok', version: data } : { state: 'unreachable' })
      })
      .catch(() => {
        if (!cancelled) setStatus({ state: 'unreachable' })
      })
    return () => {
      cancelled = true
    }
  }, [])

  return (
    <main>
      <h1>TicketRush</h1>
      <p>Seat booking that never sells a seat twice. The app is being built step by step.</p>
      <p data-testid="api-status">
        {status.state === 'checking' && 'Checking the API…'}
        {status.state === 'ok' &&
          `API ${status.version.version} (${status.version.commit}) running in ${status.version.environment}`}
        {status.state === 'unreachable' && 'The API is not reachable.'}
      </p>
    </main>
  )
}
