import { Clock } from 'lucide-react'
import { useEffect, useRef } from 'react'

import { describeCountdown, formatCountdown, useCountdown } from '@/lib/countdown'

import type { SaleState } from './saleState'

interface SaleCountdownProps {
  saleOpensAt: string
  state: SaleState
  /** Milliseconds to add to the browser clock to get the server's. */
  clockOffset: number
  /** Called once when the countdown reaches zero (to reload the sale state). */
  onElapsed?: () => void
}

/**
 * Time left until the sale opens, by the server's clock (see
 * src/lib/countdown.ts), ticking every second.
 */
export function SaleCountdown({ saleOpensAt, state, clockOffset, onElapsed }: SaleCountdownProps) {
  const remaining = useCountdown(saleOpensAt, clockOffset)
  const done = remaining === 0

  // Only the moment it reaches zero matters, not a new callback identity.
  const onElapsedRef = useRef(onElapsed)
  useEffect(() => {
    onElapsedRef.current = onElapsed
  })
  useEffect(() => {
    if (done) onElapsedRef.current?.()
  }, [done])

  return (
    <div className="bg-muted/50 grid gap-1 rounded-xl border p-4">
      <p className="flex items-center gap-2 text-sm font-medium">
        <Clock className="size-4" aria-hidden />
        {done
          ? 'The sale is opening…'
          : state === 'LOBBY'
            ? 'The lobby is open. The sale starts in'
            : 'Sale opens in'}
      </p>
      {!done && (
        <p
          role="timer"
          aria-label={describeCountdown(remaining)}
          className="font-mono text-3xl font-semibold tabular-nums"
        >
          {formatCountdown(remaining)}
        </p>
      )}
    </div>
  )
}
