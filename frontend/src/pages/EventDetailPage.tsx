import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft, Armchair } from 'lucide-react'
import { Link, useParams } from 'react-router'

import type { Schemas } from '@/api/client'
import { QueryError } from '@/components/QueryError'
import { buttonVariants } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { EventNotFound } from '@/events/EventNotFound'
import { eventKeys, eventQuery } from '@/events/queries'
import { SaleCountdown } from '@/events/SaleCountdown'
import { countsDownToSale } from '@/events/saleState'
import { SaleStateBadge } from '@/events/SaleStateBadge'
import { TierList } from '@/events/TierList'
import { capitalize, formatCount, formatDateTime } from '@/lib/format'
import { isNotFound } from '@/lib/loadError'

/** One event: details, prices, sale state and a countdown to the sale. */
export function EventDetailPage() {
  const { eventId = '' } = useParams()
  const queryClient = useQueryClient()
  const query = useQuery(eventQuery(eventId))

  if (query.isPending) {
    return (
      <div role="status" aria-label="Loading event" className="grid gap-4">
        <Skeleton className="h-6 w-24" />
        <Skeleton className="h-9 w-3/4" />
        <Skeleton className="h-32" />
      </div>
    )
  }
  if (query.isError) {
    if (isNotFound(query.error)) return <EventNotFound />
    return (
      <QueryError
        title="Could not load this event"
        error={query.error}
        onRetry={() => void query.refetch()}
      />
    )
  }

  const { event, clockOffset } = query.data
  return (
    <article className="grid gap-6">
      <Link to="/" className={buttonVariants({ variant: 'ghost', size: 'sm', className: 'w-fit' })}>
        <ArrowLeft aria-hidden />
        All events
      </Link>

      <header className="grid gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <SaleStateBadge state={event.sale_state} />
          <span className="text-muted-foreground text-sm">{capitalize(event.category)}</span>
        </div>
        <h1 className="text-2xl font-semibold text-balance sm:text-3xl">{event.title}</h1>
      </header>

      <div className="grid gap-6 md:grid-cols-[3fr_2fr]">
        <div className="grid content-start gap-6">
          <EventFacts event={event} />
          <SaleStatus
            event={event}
            clockOffset={clockOffset}
            onSaleOpening={() =>
              void queryClient.invalidateQueries({ queryKey: eventKeys.detail(eventId) })
            }
          />
          {event.description && (
            <section className="grid gap-2">
              <h2 className="text-lg font-semibold">About</h2>
              <p className="max-w-prose whitespace-pre-line">{event.description}</p>
            </section>
          )}
        </div>

        <aside className="grid content-start gap-3">
          <h2 className="text-lg font-semibold">Prices</h2>
          {event.tiers.length > 0 ? (
            <TierList tiers={event.tiers} />
          ) : (
            <p className="text-muted-foreground text-sm">Prices will be announced soon.</p>
          )}
          {event.status === 'PUBLISHED' && (
            <Link to={`/events/${event.id}/seats`} className={buttonVariants({ size: 'lg' })}>
              <Armchair aria-hidden />
              View seats
            </Link>
          )}
        </aside>
      </div>
    </article>
  )
}

function EventFacts({ event }: { event: Schemas['EventDetail'] }) {
  return (
    <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
      <dt className="text-muted-foreground">When</dt>
      <dd>
        <time dateTime={event.starts_at}>{formatDateTime(event.starts_at)}</time>
      </dd>
      <dt className="text-muted-foreground">Where</dt>
      <dd>
        {event.venue.name}, {event.venue.city}
      </dd>
      <dt className="text-muted-foreground">Sale opens</dt>
      <dd>
        <time dateTime={event.sale_opens_at}>{formatDateTime(event.sale_opens_at)}</time>
      </dd>
      {event.seat_total != null && (
        <>
          <dt className="text-muted-foreground">Seats</dt>
          <dd>{formatCount(event.seat_total)}</dd>
        </>
      )}
    </dl>
  )
}

interface SaleStatusProps {
  event: Schemas['EventDetail']
  clockOffset: number
  onSaleOpening: () => void
}

/** What the sale state means for a visitor right now. */
function SaleStatus({ event, clockOffset, onSaleOpening }: SaleStatusProps) {
  return (
    <div className="grid gap-3">
      {countsDownToSale(event.sale_state) && (
        <SaleCountdown
          saleOpensAt={event.sale_opens_at}
          state={event.sale_state}
          clockOffset={clockOffset}
          onElapsed={onSaleOpening}
        />
      )}
      {event.high_demand && event.sale_state === 'UPCOMING' && (
        <p className="text-muted-foreground text-sm">
          High demand: a waiting room opens 15 minutes before the sale, and visitors are let in a
          few at a time.
        </p>
      )}
      <SaleStateNote state={event.sale_state} />
    </div>
  )
}

function SaleStateNote({ state }: { state: Schemas['SaleState'] }) {
  const note: Partial<Record<Schemas['SaleState'], string>> = {
    ON_SALE: 'Tickets are on sale now.',
    SOLD_OUT: 'Every seat has been sold.',
    SALE_CLOSED: 'The sale has closed: the event has started.',
    CANCELLED: 'This event has been cancelled. Ticket holders are refunded automatically.',
  }
  const text = note[state]
  return text ? <p className="text-sm font-medium">{text}</p> : null
}
