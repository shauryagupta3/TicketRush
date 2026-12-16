import { infiniteQueryOptions, queryOptions } from '@tanstack/react-query'

import { api, type Schemas } from '@/api/client'
import { unwrap } from '@/api/errors'
import { clockOffset } from '@/lib/countdown'

import { type EventFilters, filtersToQuery } from './filters'

/** Events per "page" of the list: four rows of three cards. */
export const EVENT_PAGE_SIZE = 12

/**
 * Query keys and fetchers for the public catalogue. Pages share these so a
 * visit to the detail page warms the cache the seat map page reads.
 */
export const eventKeys = {
  all: ['events'] as const,
  list: (filters: EventFilters) => ['events', 'list', filters] as const,
  detail: (eventId: string) => ['events', 'detail', eventId] as const,
  seatMap: (eventId: string) => ['events', 'seatmap', eventId] as const,
  seatStatus: (eventId: string) => ['events', 'seat-status', eventId] as const,
  venueLayout: (venueId: string) => ['venues', 'layout', venueId] as const,
}

export function eventListQuery(filters: EventFilters) {
  return infiniteQueryOptions({
    queryKey: eventKeys.list(filters),
    queryFn: ({ pageParam }) =>
      unwrap(
        api.GET('/events', {
          params: {
            query: { ...filtersToQuery(filters), limit: EVENT_PAGE_SIZE, cursor: pageParam },
          },
        }),
      ),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (lastPage) => lastPage.next_cursor ?? undefined,
  })
}

/** An event plus how far the browser clock is from the server's. */
export interface EventWithClock {
  event: Schemas['EventDetail']
  /** Milliseconds to add to Date.now() to get the server's time. */
  clockOffset: number
}

export function eventQuery(eventId: string) {
  return queryOptions({
    queryKey: eventKeys.detail(eventId),
    queryFn: async (): Promise<EventWithClock> => {
      const event = await unwrap(api.GET('/events/{eventId}', { params: { path: { eventId } } }))
      // Measured on arrival: the offset stays valid while the data is cached.
      return { event, clockOffset: clockOffset(event.server_time, Date.now()) }
    },
  })
}

export function eventSeatMapQuery(eventId: string) {
  return queryOptions({
    queryKey: eventKeys.seatMap(eventId),
    queryFn: () => unwrap(api.GET('/events/{eventId}/seatmap', { params: { path: { eventId } } })),
    // Fixed once the event is published (the server sends an ETag too).
    staleTime: Infinity,
  })
}

export function venueLayoutQuery(venueId: string) {
  return queryOptions({
    queryKey: eventKeys.venueLayout(venueId),
    queryFn: () => unwrap(api.GET('/venues/{venueId}/layout', { params: { path: { venueId } } })),
    // Layouts never change after import.
    staleTime: Infinity,
  })
}

export function seatStatusQuery(eventId: string) {
  return queryOptions({
    queryKey: eventKeys.seatStatus(eventId),
    queryFn: () =>
      unwrap(api.GET('/events/{eventId}/seats/status', { params: { path: { eventId } } })),
    // A snapshot of a moving target: always refetch on mount and on focus.
    // The seat store ignores anything older than what it already shows.
    staleTime: 0,
  })
}
