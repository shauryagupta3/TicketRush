import { formatCount } from '@/lib/format'

import type { SeatCounts } from './SeatStore'

/** "2,000 seats: 1,500 available, 300 held, 200 sold." */
export function seatSummary(counts: SeatCounts): string {
  return (
    `${formatCount(counts.total)} seat${counts.total === 1 ? '' : 's'}: ` +
    `${formatCount(counts.available)} available, ` +
    `${formatCount(counts.held)} held, ` +
    `${formatCount(counts.sold)} sold.`
  )
}

export const STATUS_LABELS = ['Available', 'Held', 'Sold'] as const
