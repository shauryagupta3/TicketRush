import { useEffect, useState } from 'react'

/**
 * Countdowns that do not trust the browser's clock.
 *
 * A laptop clock can be minutes off. The API sends its own time with
 * responses that need it (`server_time`), and the page keeps the difference:
 *
 *   offset = server_time − (browser time when the response arrived)
 *
 * From then on "now on the server" is `Date.now() + offset`, however long the
 * page stays open. The response's travel time makes the offset a little too
 * small (by about half a round trip, typically well under a second), which is
 * fine for a sale countdown; the server decides when the sale opens anyway.
 */

/** Milliseconds to add to the browser clock to get the server clock. */
export function clockOffset(serverTime: string, receivedAt: number): number {
  const server = Date.parse(serverTime)
  // A malformed time should not break the page: fall back to the local clock.
  return Number.isFinite(server) ? server - receivedAt : 0
}

/** The server's current time, estimated from the browser clock. */
export function serverNow(offset: number, now: number = Date.now()): number {
  return now + offset
}

/** Milliseconds until `target` (RFC 3339) on the server clock, never below 0. */
export function msUntil(target: string, offset: number, now: number = Date.now()): number {
  const at = Date.parse(target)
  if (!Number.isFinite(at)) return 0
  return Math.max(0, at - serverNow(offset, now))
}

export interface DurationParts {
  days: number
  hours: number
  minutes: number
  seconds: number
}

/**
 * Splits a duration into whole days, hours, minutes and seconds. Rounds the
 * seconds up, so the display reads 00:00:01 until the moment itself and
 * reaches 00:00:00 exactly when the time is up.
 */
export function splitDuration(ms: number): DurationParts {
  const total = Math.max(0, Math.ceil(ms / 1000))
  return {
    days: Math.floor(total / 86_400),
    hours: Math.floor((total % 86_400) / 3600),
    minutes: Math.floor((total % 3600) / 60),
    seconds: total % 60,
  }
}

const two = (n: number) => String(n).padStart(2, '0')

/** "2d 03:04:05", or "03:04:05" under a day. */
export function formatCountdown(ms: number): string {
  const { days, hours, minutes, seconds } = splitDuration(ms)
  const clock = `${two(hours)}:${two(minutes)}:${two(seconds)}`
  return days > 0 ? `${days}d ${clock}` : clock
}

/** "2 days, 3 hours, 4 minutes" for screen readers and titles. */
export function describeCountdown(ms: number): string {
  const { days, hours, minutes, seconds } = splitDuration(ms)
  const parts: string[] = []
  const add = (n: number, unit: string) => {
    if (n > 0) parts.push(`${n} ${unit}${n === 1 ? '' : 's'}`)
  }
  add(days, 'day')
  add(hours, 'hour')
  add(minutes, 'minute')
  // Seconds only matter in the last minute.
  if (days === 0 && hours === 0 && minutes === 0) add(seconds, 'second')
  return parts.length > 0 ? parts.join(', ') : 'now'
}

/**
 * Milliseconds left until `target` on the server clock, updated every
 * second. Returns 0 once the time has come.
 */
export function useCountdown(target: string, offset: number): number {
  const [now, setNow] = useState(() => Date.now())
  const remaining = msUntil(target, offset, now)
  const done = remaining === 0

  useEffect(() => {
    if (done) return
    const id = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(id)
  }, [done])

  return remaining
}
