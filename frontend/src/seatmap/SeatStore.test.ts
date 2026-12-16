import { describe, expect, it, vi } from 'vitest'

import { EVENT_ID, testLayout, testSeatMap, testSeatStatus, VENUE_ID } from '@/test/catalogue'
import { gridSeats, gridStore, uniformSnapshot } from '@/test/seats'

import { type SeatChange, SeatDataError, SeatStatus, SeatStore } from './SeatStore'

const { Available, Held, Sold } = SeatStatus

describe('SeatStore.fromApi', () => {
  it('joins the layout and the seat map', () => {
    const store = SeatStore.fromApi(testLayout, testSeatMap)
    expect(store.size).toBe(12)
    expect(store.tierCount).toBe(2)
    expect(store.bounds).toEqual({ minX: 0, minY: 0, maxX: 30, maxY: 40 })
    expect(store.spacing).toBe(10)
    expect(store.describe(9)).toEqual({
      index: 9,
      section: 'Balcony',
      row: 'C',
      number: 2,
      tier: 1,
      status: Available,
    })
  })

  it.each([
    [
      'a column of a different length',
      { ...testLayout, seat_row: testLayout.seat_row.slice(1) },
      testSeatMap,
    ],
    ['a seat map with fewer seats', testLayout, { ...testSeatMap, seat_tier: [0, 1] }],
    [
      'a tier index out of range',
      testLayout,
      { ...testSeatMap, seat_tier: testSeatMap.seat_tier.map(() => 2) },
    ],
    [
      'a section index out of range',
      { ...testLayout, seat_section: testLayout.seat_section.map(() => 5) },
      testSeatMap,
    ],
    [
      'another venue',
      { ...testLayout, venue_id: EVENT_ID },
      { ...testSeatMap, venue_id: VENUE_ID },
    ],
  ])('rejects %s', (_name, layout, seatMap) => {
    expect(() => SeatStore.fromApi(layout, seatMap)).toThrow(SeatDataError)
  })

  it('handles an empty venue', () => {
    const store = gridStore({ cols: 0, rows: 0 })
    expect(store.size).toBe(0)
    expect(store.hitTest(0, 0, 100)).toBe(-1)
    expect(store.getCounts()).toEqual({ available: 0, held: 0, sold: 0, total: 0 })
  })
})

describe('applySnapshot', () => {
  it('sets every status and counts them', () => {
    const store = SeatStore.fromApi(testLayout, testSeatMap)
    expect(store.hasSnapshot).toBe(false)
    store.applySnapshot(testSeatStatus.status, testSeatStatus.versions)
    expect(store.hasSnapshot).toBe(true)
    expect(store.getCounts()).toEqual({ available: 7, held: 2, sold: 3, total: 12 })
    expect(store.getTierCounts()).toEqual([
      { available: 5, held: 1, sold: 2, total: 8 },
      { available: 2, held: 1, sold: 1, total: 4 },
    ])
    expect(Array.from(store.status.subarray(0, 4))).toEqual([Available, Available, Held, Sold])
  })

  it('does not undo a newer change (a cached snapshot read before it)', () => {
    const store = gridStore({ cols: 3, rows: 1 })
    store.applySnapshot('AAA', [0, 0, 0])
    store.applyChanges([[1, 'S', 2]])
    const changed = store.applySnapshot('AHA', [0, 1, 1])
    expect(Array.from(store.status)).toEqual([Available, Sold, Available])
    expect(Array.from(store.version)).toEqual([0, 2, 1])
    expect(changed).toBe(0)
  })

  it('is harmless to apply twice', () => {
    const store = SeatStore.fromApi(testLayout, testSeatMap)
    store.applySnapshot(testSeatStatus.status, testSeatStatus.versions)
    expect(store.applySnapshot(testSeatStatus.status, testSeatStatus.versions)).toBe(0)
    expect(store.getCounts()).toEqual({ available: 7, held: 2, sold: 3, total: 12 })
  })

  it.each([
    ['too short', 'AA', [0, 0]],
    ['too few versions', 'AAA', [0, 0]],
    ['an unknown letter', 'AXA', [0, 0, 0]],
    ['a missing version', 'AAA', [0, Number.NaN, 0]],
  ])('rejects a snapshot that is %s, changing nothing', (_name, status, versions) => {
    const store = gridStore({ cols: 3, rows: 1 })
    store.applySnapshot('SSS', [1, 1, 1])
    expect(store.checkSnapshot(status, versions)).toBeInstanceOf(SeatDataError)
    expect(() => store.applySnapshot(status, versions)).toThrow(SeatDataError)
    expect(store.getCounts().sold).toBe(3)
  })
})

describe('applyChanges', () => {
  it('applies only versions newer than the current one (ADR-0008)', () => {
    const store = gridStore({ cols: 4, rows: 1 })
    store.applySnapshot('AAAA', [5, 5, 5, 5])
    const applied = store.applyChanges([
      [0, 'H', 6], // newer: applied
      [1, 'H', 5], // same version: a duplicate, ignored
      [2, 'S', 4], // older: arrived late, ignored
      [3, 'S', 7],
      [3, 'A', 6], // older than the change just before it
    ])
    expect(applied).toBe(2)
    expect(Array.from(store.status)).toEqual([Held, Available, Available, Sold])
    expect(Array.from(store.version)).toEqual([6, 5, 5, 7])
    expect(store.getCounts()).toEqual({ available: 2, held: 1, sold: 1, total: 4 })
  })

  it('ends in the same state whatever order the changes arrive in', () => {
    const changes: SeatChange[] = [
      [0, 'H', 1],
      [0, 'S', 2],
      [1, 'H', 1],
      [1, 'A', 2],
      [2, 'H', 1],
    ]
    const expected = gridStore({ cols: 3, rows: 1 })
    expected.applyChanges(changes)
    for (const order of [
      [...changes].reverse(),
      [changes[3], changes[0], changes[4], changes[1], changes[2]],
    ]) {
      const store = gridStore({ cols: 3, rows: 1 })
      store.applyChanges(order)
      store.applyChanges(order) // and again: duplicates change nothing
      expect(Array.from(store.status)).toEqual(Array.from(expected.status))
      expect(store.getCounts()).toEqual(expected.getCounts())
    }
    expect(Array.from(expected.status)).toEqual([Sold, Available, Held])
  })

  it('skips unknown seats and statuses but applies the rest of the batch', () => {
    const store = gridStore({ cols: 2, rows: 1 })
    const bad = [
      [-1, 'S', 1],
      [2, 'S', 1],
      [0.5, 'S', 1],
      [0, 'X', 1],
      [0, 'S', Number.NaN],
      [1, 'S', 1],
    ] as unknown as SeatChange[] // deliberately malformed input
    expect(store.applyChanges(bad)).toBe(1)
    expect(Array.from(store.status)).toEqual([Available, Sold])
  })

  it('applies changes that arrive before the first snapshot', () => {
    const store = gridStore({ cols: 2, rows: 1 })
    store.applyChanges([[0, 'H', 3]])
    store.applySnapshot('AA', [2, 0])
    expect(Array.from(store.status)).toEqual([Held, Available])
  })
})

describe('subscribe', () => {
  it('notifies once per batch, and not for batches that change nothing', () => {
    const store = gridStore({ cols: 3, rows: 1 })
    const listener = vi.fn()
    const unsubscribe = store.subscribe(listener)

    store.applySnapshot('AAA', [0, 0, 0]) // first snapshot always notifies
    expect(listener).toHaveBeenCalledTimes(1)
    store.applyChanges([
      [0, 'H', 1],
      [1, 'H', 1],
      [2, 'S', 1],
    ])
    expect(listener).toHaveBeenCalledTimes(2)
    store.applyChanges([[0, 'H', 1]]) // a duplicate
    store.applySnapshot('HHS', [1, 1, 1]) // nothing new
    expect(listener).toHaveBeenCalledTimes(2)
    expect(store.getRevision()).toBe(2)

    unsubscribe()
    store.applyChanges([[0, 'A', 2]])
    expect(listener).toHaveBeenCalledTimes(2)
  })
})

describe('hitTest', () => {
  it('finds the nearest seat within the radius', () => {
    const store = gridStore({ cols: 10, rows: 10, spacing: 10 })
    expect(store.hitTest(30, 40, 4)).toBe(43)
    expect(store.hitTest(33, 41, 4)).toBe(43)
    expect(store.hitTest(36, 41, 5)).toBe(44)
    expect(store.hitTest(35, 45, 3)).toBe(-1) // in the gap between seats
    expect(store.hitTest(-20, -20, 5)).toBe(-1) // outside the venue
    expect(store.hitTest(-3, 0, 4)).toBe(0) // just outside, but within reach
  })

  it('agrees with a brute-force search on an irregular 20,000-seat layout', () => {
    // Seats on curved rows with gaps, like a real arena.
    const n = 20_000
    const input = gridSeats({ cols: 200, rows: 100, spacing: 12, tierCount: 4 })
    const x = new Int32Array(n)
    const y = new Int32Array(n)
    for (let i = 0; i < n; i++) {
      const angle = (input.x[i] / 2400) * Math.PI
      const radius = 400 + input.y[i] + (i % 200 > 100 ? 80 : 0)
      x[i] = Math.round(3000 + Math.cos(angle) * radius)
      y[i] = Math.round(3000 + Math.sin(angle) * radius)
    }
    const store = new SeatStore({ ...input, x, y })

    let seed = 42
    const random = () => (seed = (seed * 1_103_515_245 + 12_345) % 2 ** 31) / 2 ** 31
    for (let k = 0; k < 500; k++) {
      const px = 1600 + random() * 2800
      const py = 2900 + random() * 1700
      const radius = 1 + random() * 30
      let best = -1
      let bestDistance = radius * radius
      for (let i = 0; i < n; i++) {
        const d = (x[i] - px) ** 2 + (y[i] - py) ** 2
        if (d < bestDistance || (best === -1 && d === bestDistance)) {
          best = i
          bestDistance = d
        }
      }
      const found = store.hitTest(px, py, radius)
      if (found !== best) {
        // Ties at the same distance may pick either seat.
        const df = (x[found] - px) ** 2 + (y[found] - py) ** 2
        expect(df).toBe(bestDistance)
      }
    }
  })

  it('stays fast for 20,000 seats', () => {
    const store = gridStore({ cols: 200, rows: 100, spacing: 10, tierCount: 4 })
    const started = performance.now()
    let found = 0
    for (let k = 0; k < 100_000; k++) {
      if (store.hitTest((k * 7) % 2000, (k * 13) % 1000, 5) >= 0) found++
    }
    const elapsed = performance.now() - started
    expect(found).toBeGreaterThan(0)
    // About 1 µs each on a laptop; the bound leaves plenty of room for slow CI.
    expect(elapsed).toBeLessThan(1000)
  })
})

describe('spacing', () => {
  it.each([
    [10, 10],
    [40, 40],
    [3, 3],
  ])('measures seats %i units apart as %i', (spacing, expected) => {
    expect(gridStore({ cols: 50, rows: 20, spacing }).spacing).toBe(expected)
  })

  it('ignores seats at the same position and copes with a single seat', () => {
    const store = new SeatStore({
      ...gridSeats({ cols: 3, rows: 1 }),
      x: [0, 0, 25],
      y: [0, 0, 0],
    })
    expect(store.spacing).toBe(25)
    expect(gridStore({ cols: 1, rows: 1 }).spacing).toBe(10)
  })
})

describe('building a 20,000-seat store', () => {
  it('takes well under a frame budget per update', () => {
    const started = performance.now()
    const store = gridStore({ cols: 200, rows: 100, tierCount: 5 })
    const built = performance.now() - started
    const snapshot = uniformSnapshot(store.size, 'A', 1)
    const t1 = performance.now()
    store.applySnapshot(snapshot.status, snapshot.versions)
    const snapshotTime = performance.now() - t1
    expect(store.getCounts().available).toBe(20_000)
    expect(built).toBeLessThan(500)
    expect(snapshotTime).toBeLessThan(100)
  })
})
