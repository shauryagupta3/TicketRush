import { useMemo } from 'react'

import type { Schemas } from '@/api/client'
import { formatCount, formatPaise } from '@/lib/format'

import { SeatStatus, type SeatStore } from './SeatStore'
import { SeatSwatch } from './SeatSwatch'
import { STATUS_LABELS } from './summary'
import { useSeatStoreRevision } from './useSeatStoreRevision'

interface SeatLegendProps {
  store: SeatStore
  /** Tiers in seat-map order (the order seat tier indexes refer to). */
  tiers: readonly Schemas['PriceTier'][]
  tierColors: readonly string[]
}

const STATUSES = [SeatStatus.Available, SeatStatus.Held, SeatStatus.Sold] as const

/** What the colours and marks mean, with live counts per status and per tier. */
export function SeatLegend({ store, tiers, tierColors }: SeatLegendProps) {
  const revision = useSeatStoreRevision(store)
  // Recounted only when the store has changed (one pass over the seats).
  const { counts, tierCounts } = useMemo(() => {
    void revision
    return { counts: store.getCounts(), tierCounts: store.getTierCounts() }
  }, [store, revision])
  const byStatus = [counts.available, counts.held, counts.sold]
  const sampleColor = tierColors[0] ?? '#2563eb'

  return (
    <div className="grid gap-4 sm:grid-cols-2">
      <section aria-label="Seat status" className="grid content-start gap-2">
        <h2 className="text-sm font-semibold">Status</h2>
        <ul className="grid gap-1.5 text-sm">
          {STATUSES.map((status) => (
            <li key={status} className="flex items-center gap-2">
              <SeatSwatch color={sampleColor} status={status} />
              <span className="flex-1">{STATUS_LABELS[status]}</span>
              <span className="tabular-nums">{formatCount(byStatus[status])}</span>
            </li>
          ))}
        </ul>
      </section>
      <section aria-label="Price tiers" className="grid content-start gap-2">
        <h2 className="text-sm font-semibold">Prices</h2>
        <ul className="grid gap-1.5 text-sm">
          {tiers.map((tier, i) => (
            <li key={tier.id} className="flex items-center gap-2">
              <SeatSwatch color={tierColors[i]} status={SeatStatus.Available} />
              <span className="flex-1">
                {tier.name}{' '}
                <span className="text-muted-foreground">{formatPaise(tier.price_paise)}</span>
              </span>
              <span className="text-muted-foreground tabular-nums">
                {formatCount(tierCounts[i]?.available ?? 0)} of{' '}
                {formatCount(tierCounts[i]?.total ?? 0)} left
              </span>
            </li>
          ))}
        </ul>
      </section>
    </div>
  )
}
