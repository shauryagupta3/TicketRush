import { CalendarDays, MapPin } from 'lucide-react'
import { Link } from 'react-router'

import type { Schemas } from '@/api/client'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { capitalize, formatDateTime, formatPaise } from '@/lib/format'

import { SaleStateBadge } from './SaleStateBadge'

/**
 * One event in the list. The title is the link (so screen readers announce a
 * short link name); a stretched pseudo-element makes the whole card clickable.
 */
export function EventCard({ event }: { event: Schemas['EventSummary'] }) {
  return (
    <Card className="relative transition-shadow focus-within:ring-2 hover:shadow-md">
      <CardHeader>
        <div className="flex items-center justify-between gap-2">
          <span className="text-muted-foreground text-xs">{capitalize(event.category)}</span>
          <SaleStateBadge state={event.sale_state} />
        </div>
        <CardTitle>
          <h2>
            <Link
              to={`/events/${event.id}`}
              className="outline-none after:absolute after:inset-0 after:content-['']"
            >
              {event.title}
            </Link>
          </h2>
        </CardTitle>
      </CardHeader>
      <CardContent className="text-muted-foreground grid gap-1.5">
        <p className="flex items-start gap-1.5">
          <MapPin className="mt-0.5 size-3.5 shrink-0" aria-hidden />
          <span>
            {event.venue.name}, {event.venue.city}
          </span>
        </p>
        <p className="flex items-start gap-1.5">
          <CalendarDays className="mt-0.5 size-3.5 shrink-0" aria-hidden />
          <time dateTime={event.starts_at}>{formatDateTime(event.starts_at)}</time>
        </p>
        <p className="text-foreground font-medium">
          {event.price_from_paise != null
            ? `From ${formatPaise(event.price_from_paise)}`
            : 'Prices coming soon'}
        </p>
      </CardContent>
    </Card>
  )
}
