import { useId } from 'react'

import { SOLD_FILL, SOLD_MARK } from './renderer'
import { SeatStatus } from './SeatStore'

interface SeatSwatchProps {
  color: string
  status: SeatStatus
  className?: string
}

/**
 * A seat drawn the way the canvas draws it (faded and hatched when held,
 * grey with a cross when sold), for the legend and the tooltip.
 */
export function SeatSwatch({ color, status, className = 'size-4' }: SeatSwatchProps) {
  const patternId = useId()
  return (
    <svg viewBox="0 0 16 16" className={className} aria-hidden>
      {status === SeatStatus.Held && (
        <defs>
          <pattern id={patternId} width="4" height="4" patternUnits="userSpaceOnUse">
            <path d="M0 4 L4 0" stroke="rgba(0,0,0,0.6)" strokeWidth="1.2" />
          </pattern>
        </defs>
      )}
      <circle
        cx="8"
        cy="8"
        r="7"
        fill={status === SeatStatus.Sold ? SOLD_FILL : color}
        fillOpacity={status === SeatStatus.Held ? 0.45 : 1}
      />
      {status === SeatStatus.Held && <circle cx="8" cy="8" r="7" fill={`url(#${patternId})`} />}
      {status === SeatStatus.Sold && (
        <path d="M4.5 4.5 L11.5 11.5 M11.5 4.5 L4.5 11.5" stroke={SOLD_MARK} strokeWidth="1.5" />
      )}
    </svg>
  )
}
