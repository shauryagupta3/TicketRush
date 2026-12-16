import { useQuery } from '@tanstack/react-query'
import { ArrowLeft, RefreshCw } from 'lucide-react'
import { useEffect, useMemo } from 'react'
import { Link, useParams } from 'react-router'

import { QueryError } from '@/components/QueryError'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button, buttonVariants } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { EventNotFound } from '@/events/EventNotFound'
import { eventQuery, eventSeatMapQuery, seatStatusQuery, venueLayoutQuery } from '@/events/queries'
import { formatTime } from '@/lib/format'
import { isNotFound } from '@/lib/loadError'
import { tierColor } from '@/seatmap/renderer'
import { SeatLegend } from '@/seatmap/SeatLegend'
import { SeatMapCanvas } from '@/seatmap/SeatMapCanvas'
import { SeatDataError, SeatStore } from '@/seatmap/SeatStore'
import { seatSummary } from '@/seatmap/summary'
import { useSeatStoreRevision } from '@/seatmap/useSeatStoreRevision'

/**
 * The read-only seat map of an event. Three requests build it:
 *
 *   GET /events/{id}/seatmap ──► venue_id, tiers, tier per seat ──┐
 *   GET /venues/{venue_id}/layout ──► positions, rows, sections ──┼──► SeatStore ──► canvas
 *   GET /events/{id}/seats/status ──► status + version per seat ──┘
 *
 * The first two never change after publishing and are cached for good; the
 * status snapshot is refetched on every visit and when the tab regains focus.
 * Seat selection and holds come later (step 16), live updates with the
 * WebSocket (step 26).
 */
export function SeatMapPage() {
  const { eventId = '' } = useParams()
  // Only for the title; the map does not wait for it.
  const event = useQuery(eventQuery(eventId))
  const seatMap = useQuery(eventSeatMapQuery(eventId))
  const status = useQuery(seatStatusQuery(eventId))
  const venueId = seatMap.data?.venue_id
  const layout = useQuery({ ...venueLayoutQuery(venueId ?? ''), enabled: venueId !== undefined })

  const built = useMemo(() => {
    if (!layout.data || !seatMap.data) return null
    try {
      return { store: SeatStore.fromApi(layout.data, seatMap.data), error: null }
    } catch (error) {
      if (error instanceof SeatDataError) return { store: null, error }
      throw error
    }
  }, [layout.data, seatMap.data])
  const store = built?.store ?? null

  // Every snapshot (first load, refetch on focus, "Refresh") goes through the
  // store's version check, so an older snapshot cannot undo newer data.
  const snapshotError = useMemo(
    () =>
      store && status.data ? store.checkSnapshot(status.data.status, status.data.versions) : null,
    [store, status.data],
  )
  useEffect(() => {
    if (!store || !status.data || snapshotError) return
    store.applySnapshot(status.data.status, status.data.versions)
  }, [store, status.data, snapshotError])

  useSeatStoreRevision(store ?? emptyStore)

  const tierColors = useMemo(
    () => seatMap.data?.tiers.map((tier, i) => tierColor(tier.color, i)) ?? [],
    [seatMap.data],
  )

  const title = event.data?.event.title

  const header = (
    <header className="grid gap-2">
      <Link
        to={`/events/${eventId}`}
        className={buttonVariants({ variant: 'ghost', size: 'sm', className: 'w-fit' })}
      >
        <ArrowLeft aria-hidden />
        {title ? `Back to ${title}` : 'Back to the event'}
      </Link>
      <h1 className="text-2xl font-semibold text-balance">
        {title ? `Seats for ${title}` : 'Seat map'}
      </h1>
    </header>
  )

  const failed = [seatMap, status, layout].find((q) => q.isError)
  if (failed) {
    if (isNotFound(seatMap.error) || isNotFound(status.error)) return <EventNotFound />
    return (
      <section className="grid gap-4">
        {header}
        <QueryError
          title="Could not load the seat map"
          error={failed.error}
          onRetry={() => {
            for (const q of [seatMap, status, layout]) if (q.isError) void q.refetch()
          }}
        />
      </section>
    )
  }

  const dataError = built?.error ?? snapshotError
  if (dataError) {
    return (
      <section className="grid gap-4">
        {header}
        <Alert variant="destructive">
          <AlertTitle>The seat map could not be drawn</AlertTitle>
          <AlertDescription>
            The seat data does not match the venue layout. Please try again later.
          </AlertDescription>
        </Alert>
      </section>
    )
  }

  if (!store || !status.data || !seatMap.data || !store.hasSnapshot) {
    return (
      <section className="grid gap-4">
        {header}
        <div role="status" aria-label="Loading the seat map" className="grid gap-3">
          <Skeleton className="h-5 w-64" />
          <Skeleton className="h-[60svh] max-h-[720px] min-h-80 rounded-xl" />
        </div>
      </section>
    )
  }

  const summary = seatSummary(store.getCounts())
  return (
    <section className="grid gap-4">
      {header}

      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm font-medium" aria-live="polite">
          {summary}
        </p>
        <div className="text-muted-foreground flex items-center gap-2 text-xs">
          <span>
            As of <time dateTime={status.data.as_of}>{formatTime(status.data.as_of)}</time>
          </span>
          <Button
            variant="ghost"
            size="sm"
            onClick={() => void status.refetch()}
            disabled={status.isFetching}
          >
            <RefreshCw aria-hidden className={status.isFetching ? 'animate-spin' : undefined} />
            Refresh
          </Button>
        </div>
      </div>

      <SeatMapCanvas
        store={store}
        tiers={seatMap.data.tiers}
        tierColors={tierColors}
        label={summary}
      />

      <p className="text-muted-foreground text-xs">
        Drag to move, scroll or pinch to zoom, tap or point at a seat for details. With the map
        focused: arrow keys move, + and − zoom, 0 fits. Viewing only: choosing seats is not
        available yet.
      </p>

      <SeatLegend store={store} tiers={seatMap.data.tiers} tierColors={tierColors} />
    </section>
  )
}

/** Stands in while no store exists, so the revision hook is always called. */
const emptyStore = new SeatStore({
  x: [],
  y: [],
  section: [],
  row: [],
  number: [],
  tier: [],
  sectionNames: [],
  tierCount: 0,
})
