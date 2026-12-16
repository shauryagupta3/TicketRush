import type { Schemas } from '@/api/client'
import { formatPaise } from '@/lib/format'

import type { HoveredSeat } from './SeatMapController'
import type { SeatStore } from './SeatStore'
import { SeatSwatch } from './SeatSwatch'
import { STATUS_LABELS } from './summary'
import { useSeatStoreRevision } from './useSeatStoreRevision'

interface SeatTooltipProps {
  store: SeatStore
  seat: HoveredSeat
  tiers: readonly Schemas['PriceTier'][]
  tierColors: readonly string[]
  /** Canvas size in CSS pixels, to keep the tooltip inside it. */
  width: number
}

const HALF_WIDTH = 88 // half of w-44

/** Details of the seat under the pointer (or the last tapped seat). */
export function SeatTooltip({ store, seat, tiers, tierColors, width }: SeatTooltipProps) {
  // The seat's status can change while the tooltip is open.
  useSeatStoreRevision(store)
  const info = store.describe(seat.index)
  if (!info) return null
  const tier = tiers[info.tier]
  const left = Math.min(
    Math.max(seat.x, HALF_WIDTH + 4),
    Math.max(HALF_WIDTH + 4, width - HALF_WIDTH - 4),
  )
  // Show the tooltip below the seat near the top edge, above it otherwise.
  const below = seat.y < 110

  return (
    <div
      className="bg-popover text-popover-foreground pointer-events-none absolute z-10 w-44 rounded-lg border p-2.5 text-xs shadow-md"
      style={{
        left,
        top: seat.y,
        transform: below ? 'translate(-50%, 14px)' : 'translate(-50%, calc(-100% - 14px))',
      }}
    >
      <p className="font-medium">
        {info.section} · Row {info.row} · Seat {info.number}
      </p>
      {tier && (
        <p className="text-muted-foreground">
          {tier.name} · {formatPaise(tier.price_paise)}
        </p>
      )}
      <p className="mt-1 flex items-center gap-1.5">
        <SeatSwatch color={tierColors[info.tier]} status={info.status} className="size-3.5" />
        {STATUS_LABELS[info.status]}
      </p>
    </div>
  )
}
