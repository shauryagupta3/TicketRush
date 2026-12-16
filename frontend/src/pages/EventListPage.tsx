import { useInfiniteQuery } from '@tanstack/react-query'
import { useSearchParams } from 'react-router'

import { QueryError } from '@/components/QueryError'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { EventCard } from '@/events/EventCard'
import { EventFilterForm } from '@/events/EventFilterForm'
import {
  type EventFilters,
  filtersFromParams,
  filtersToParams,
  hasFilters,
  NO_FILTERS,
} from '@/events/filters'
import { eventListQuery } from '@/events/queries'

/**
 * The home page: upcoming events with search and filters. The filters live in
 * the address bar, so a filtered list can be shared and the back button
 * steps through earlier searches.
 */
export function EventListPage() {
  const [params, setParams] = useSearchParams()
  const filters = filtersFromParams(params)
  const query = useInfiniteQuery(eventListQuery(filters))

  function applyFilters(next: EventFilters) {
    const nextParams = filtersToParams(next)
    // Re-applying the same filters should not add a history entry.
    if (nextParams.toString() !== filtersToParams(filters).toString()) setParams(nextParams)
  }

  const events = query.data?.pages.flatMap((page) => page.items) ?? []

  return (
    <section className="grid gap-6">
      <div className="grid gap-1">
        <h1 className="text-2xl font-semibold">Upcoming events</h1>
        <p className="text-muted-foreground text-sm">
          Concerts, matches, comedy and more. Pick your own seat when the sale opens.
        </p>
      </div>

      <EventFilterForm
        key={filtersToParams(filters).toString()}
        filters={filters}
        onApply={applyFilters}
      />

      {query.isPending && <EventGridSkeleton />}

      {query.isError && !query.isFetchNextPageError && (
        <QueryError
          title="Could not load events"
          error={query.error}
          onRetry={() => void query.refetch()}
        />
      )}

      {query.isSuccess && events.length === 0 && (
        <div className="grid justify-items-start gap-2 rounded-xl border border-dashed p-6">
          <p className="font-medium">
            {hasFilters(filters) ? 'No events match these filters.' : 'No upcoming events yet.'}
          </p>
          {hasFilters(filters) && (
            <Button variant="outline" size="sm" onClick={() => applyFilters(NO_FILTERS)}>
              Clear filters
            </Button>
          )}
        </div>
      )}

      {events.length > 0 && (
        <ul className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3" aria-label="Events">
          {events.map((event) => (
            <li key={event.id} className="grid">
              <EventCard event={event} />
            </li>
          ))}
        </ul>
      )}

      {query.isFetchNextPageError && (
        <QueryError
          title="Could not load more events"
          error={query.error}
          onRetry={() => void query.fetchNextPage()}
        />
      )}

      {query.hasNextPage && !query.isFetchNextPageError && (
        <div className="flex justify-center">
          <Button
            variant="outline"
            onClick={() => void query.fetchNextPage()}
            disabled={query.isFetchingNextPage}
          >
            {query.isFetchingNextPage ? 'Loading…' : 'Load more'}
          </Button>
        </div>
      )}
    </section>
  )
}

function EventGridSkeleton() {
  return (
    <div
      role="status"
      aria-label="Loading events"
      className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3"
    >
      {Array.from({ length: 6 }, (_, i) => (
        <Skeleton key={i} className="h-44 rounded-xl" />
      ))}
    </div>
  )
}
