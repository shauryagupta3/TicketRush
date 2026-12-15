import { useQuery } from '@tanstack/react-query'

import { api } from '@/api/client'
import { unwrap } from '@/api/errors'

/**
 * Placeholder home page until the event list arrives (step 10). It also shows
 * which API build the frontend is talking to.
 */
export function HomePage() {
  const version = useQuery({
    queryKey: ['version'],
    queryFn: () => unwrap(api.GET('/version')),
  })

  return (
    <section className="grid gap-4">
      <h1 className="text-2xl font-semibold">TicketRush</h1>
      <p className="text-muted-foreground max-w-prose">
        Seat booking that never sells a seat twice. Events and the live seat map arrive in the next
        steps.
      </p>
      <p className="text-muted-foreground text-xs" data-testid="api-status">
        {version.isPending && 'Checking the API…'}
        {version.data &&
          `API ${version.data.version} (${version.data.commit}) running in ${version.data.environment}`}
        {version.isError && 'The API is not reachable.'}
      </p>
    </section>
  )
}
