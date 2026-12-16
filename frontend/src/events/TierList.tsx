import type { Schemas } from '@/api/client'
import { formatPaise } from '@/lib/format'
import { tierColor } from '@/seatmap/renderer'

/** Price tiers with the colour they have on the seat map. */
export function TierList({ tiers }: { tiers: readonly Schemas['PriceTier'][] }) {
  const sorted = [...tiers].sort((a, b) => a.sort_order - b.sort_order)
  return (
    <ul className="divide-y rounded-xl border" aria-label="Price tiers">
      {sorted.map((tier, i) => (
        <li key={tier.id} className="flex items-center gap-3 px-4 py-2.5">
          <span
            aria-hidden
            className="size-4 shrink-0 rounded-full ring-1 ring-black/10"
            style={{ backgroundColor: tierColor(tier.color, i) }}
          />
          <span className="flex-1">{tier.name}</span>
          <span className="font-medium tabular-nums">{formatPaise(tier.price_paise)}</span>
        </li>
      ))}
    </ul>
  )
}
