import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import {
  clockOffset,
  describeCountdown,
  formatCountdown,
  msUntil,
  serverNow,
  splitDuration,
  useCountdown,
} from './countdown'

const T = Date.parse('2026-12-16T10:00:00Z')

describe('clockOffset', () => {
  it('is how far the server clock is ahead of the browser clock', () => {
    // The browser clock is 90 s behind the server.
    expect(clockOffset('2026-12-16T10:00:00Z', T - 90_000)).toBe(90_000)
    // The browser clock is 5 s ahead of the server.
    expect(clockOffset('2026-12-16T10:00:00Z', T + 5_000)).toBe(-5_000)
  })

  it('falls back to the browser clock for a malformed time', () => {
    expect(clockOffset('not a time', T)).toBe(0)
  })
})

describe('msUntil', () => {
  it('counts by the server clock, not the browser clock', () => {
    const target = '2026-12-16T10:10:00Z'
    // The browser thinks it is 09:58, but the server is 2 minutes ahead.
    const browserNow = T - 120_000
    const offset = 120_000
    expect(serverNow(offset, browserNow)).toBe(T)
    expect(msUntil(target, offset, browserNow)).toBe(600_000)
    // Without the correction it would show 12 minutes.
    expect(msUntil(target, 0, browserNow)).toBe(720_000)
  })

  it('never goes below zero', () => {
    expect(msUntil('2026-12-16T09:00:00Z', 0, T)).toBe(0)
    expect(msUntil('garbage', 0, T)).toBe(0)
  })
})

describe('splitDuration and formatCountdown', () => {
  it.each([
    [0, '00:00:00', 'now'],
    [1, '00:00:01', '1 second'],
    [999, '00:00:01', '1 second'],
    [1000, '00:00:01', '1 second'],
    [59_000, '00:00:59', '59 seconds'],
    [61_000, '00:01:01', '1 minute'],
    [3_600_000, '01:00:00', '1 hour'],
    [86_400_000, '1d 00:00:00', '1 day'],
    [
      2 * 86_400_000 + 3 * 3_600_000 + 4 * 60_000 + 5_000,
      '2d 03:04:05',
      '2 days, 3 hours, 4 minutes',
    ],
  ])('%i ms → %s (%s)', (ms, text, spoken) => {
    expect(formatCountdown(ms)).toBe(text)
    expect(describeCountdown(ms)).toBe(spoken)
  })

  it('splits into parts', () => {
    expect(splitDuration(90_061_000)).toEqual({ days: 1, hours: 1, minutes: 1, seconds: 1 })
    expect(splitDuration(-5)).toEqual({ days: 0, hours: 0, minutes: 0, seconds: 0 })
  })
})

describe('useCountdown', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.setSystemTime(T)
  })
  afterEach(() => vi.useRealTimers())

  it('ticks every second and stops at zero', () => {
    const { result } = renderHook(() => useCountdown('2026-12-16T10:00:03Z', 0))
    expect(result.current).toBe(3000)

    act(() => vi.advanceTimersByTime(1000))
    expect(result.current).toBe(2000)

    act(() => vi.advanceTimersByTime(2000))
    expect(result.current).toBe(0)
    // Nothing left to tick: the interval was cleared.
    expect(vi.getTimerCount()).toBe(0)
  })

  it('applies the clock offset', () => {
    // The server is 60 s ahead, so a sale at 10:01 by the server opens now.
    const { result } = renderHook(() => useCountdown('2026-12-16T10:01:00Z', 60_000))
    expect(result.current).toBe(0)
  })
})
