import { describe, expect, it } from 'vitest'

import { gridStore, uniformSnapshot } from '@/test/seats'

import {
  drawSeatMap,
  SeatBuckets,
  type SeatCanvasContext,
  seatRadiusPx,
  SOLD_FILL,
  SOLD_MARK,
  tierColor,
} from './renderer'
import type { SeatStore } from './SeatStore'
import { fitView } from './viewport'

/** Records what the renderer asks the canvas to do. */
function fakeContext() {
  const fills: { style: unknown; alpha: number; shapes: number }[] = []
  const strokes: { style: unknown; segments: number }[] = []
  let shapes = 0
  let segments = 0
  const ctx: SeatCanvasContext & { arcs: number; rects: number } = {
    fillStyle: '',
    strokeStyle: '',
    lineWidth: 1,
    globalAlpha: 1,
    arcs: 0,
    rects: 0,
    setTransform: () => undefined,
    clearRect: () => undefined,
    beginPath: () => {
      shapes = 0
      segments = 0
    },
    moveTo: () => undefined,
    lineTo: () => {
      segments++
    },
    arc: () => {
      ctx.arcs++
      shapes++
    },
    rect: () => {
      ctx.rects++
      shapes++
    },
    fill: () => {
      fills.push({ style: ctx.fillStyle, alpha: ctx.globalAlpha, shapes })
    },
    stroke: () => {
      strokes.push({ style: ctx.strokeStyle, segments })
    },
  } as SeatCanvasContext & { arcs: number; rects: number }
  return { ctx, fills, strokes }
}

const size = { width: 800, height: 600 }
const style = (tiers: number) => ({
  tierColors: Array.from({ length: tiers }, (_, i) => tierColor('', i)),
  // Any non-null value stands in for a CanvasPattern here.
  heldPattern: {} as CanvasPattern,
})

function fitted(store: SeatStore) {
  return fitView(store.bounds, size, store.spacing)
}

describe('SeatBuckets', () => {
  it('groups visible seats by tier and status', () => {
    const store = gridStore({ cols: 4, rows: 2, tierCount: 2 }) // row 0 tier 0, row 1 tier 1
    store.applySnapshot('AHSAAHHS', [0, 0, 0, 0, 0, 0, 0, 0])
    const buckets = new SeatBuckets(store.size, store.tierCount)
    const visible = buckets.fill(store, fitted(store), size, 5)

    expect(visible).toBe(8)
    const group = (g: number) =>
      Array.from(buckets.order.subarray(buckets.start[g], buckets.start[g + 1]))
    expect(group(buckets.availableGroup(0))).toEqual([0, 3])
    expect(group(buckets.availableGroup(1))).toEqual([4])
    expect(group(buckets.heldGroup(0))).toEqual([1])
    expect(group(buckets.heldGroup(1))).toEqual([5, 6])
    expect(group(buckets.soldGroup)).toEqual([2, 7])
  })

  it('leaves out seats outside the canvas', () => {
    const store = gridStore({ cols: 100, rows: 1, spacing: 10 })
    const buckets = new SeatBuckets(store.size, 1)
    // 1 pixel per unit, seats at x = 0, 10, … 990 on an 800-pixel canvas.
    const visible = buckets.fill(store, { scale: 1, tx: 0, ty: 10 }, size, 0)
    expect(visible).toBe(81)
    const panned = buckets.fill(store, { scale: 1, tx: -500, ty: 10 }, size, 0)
    expect(panned).toBe(50)
  })
})

describe('drawSeatMap', () => {
  it('fills each look once, however many seats there are', () => {
    const store = gridStore({ cols: 200, rows: 100, tierCount: 4 })
    const { status, versions } = uniformSnapshot(store.size)
    // Mark every 7th seat held and every 5th sold.
    const chars = status.split('')
    for (let i = 0; i < store.size; i++) {
      if (i % 5 === 0) chars[i] = 'S'
      else if (i % 7 === 0) chars[i] = 'H'
    }
    store.applySnapshot(chars.join(''), versions)
    const { ctx, fills, strokes } = fakeContext()
    const view = fitView(store.bounds, { width: 2000, height: 1000 }, store.spacing)

    const stats = drawSeatMap(
      ctx,
      store,
      view,
      { width: 2000, height: 1000 },
      2,
      style(4),
      new SeatBuckets(store.size, 4),
      -1,
    )

    expect(stats.visible).toBe(20_000)
    // 4 tiers × (available + held faded + held stripes) + sold = 13 fills.
    expect(fills).toHaveLength(13)
    expect(stats.fills).toBe(13)
    expect(fills.reduce((sum, f) => sum + (f.style === SOLD_FILL ? f.shapes : 0), 0)).toBe(4000)
    // Every seat is traced once, held seats twice (colour, then stripes).
    const held = store.getCounts().held
    expect(fills.reduce((sum, f) => sum + f.shapes, 0)).toBe(20_000 + held)
    // Held seats are faded, not only a different colour.
    expect(fills.filter((f) => f.alpha < 1)).toHaveLength(4)
    // Sold seats get a cross: two line segments each, in one stroke.
    expect(strokes).toEqual([{ style: SOLD_MARK, segments: 8000 }])
  })

  it('draws squares instead of circles when seats are tiny on screen', () => {
    const store = gridStore({ cols: 200, rows: 100 })
    const sold = uniformSnapshot(store.size, 'S')
    store.applySnapshot(sold.status, sold.versions)
    const { ctx, strokes } = fakeContext()
    const view = { scale: 0.2, tx: 0, ty: 0 }
    expect(seatRadiusPx(store, view)).toBeLessThan(1.5)

    drawSeatMap(ctx, store, view, size, 1, style(1), new SeatBuckets(store.size, 1), -1)

    expect(ctx.arcs).toBe(0)
    expect(ctx.rects).toBe(20_000)
    // Too small for a visible cross.
    expect(strokes).toHaveLength(0)
  })

  it('rings the hovered seat', () => {
    const store = gridStore({ cols: 3, rows: 1 })
    store.applySnapshot('AAA', [0, 0, 0])
    const { ctx, strokes } = fakeContext()
    drawSeatMap(ctx, store, fitted(store), size, 1, style(1), new SeatBuckets(3, 1), 1)
    expect(strokes).toHaveLength(1)
    expect(ctx.arcs).toBe(4) // three seats and the ring
  })

  it('skips the stripes where patterns are unavailable', () => {
    const store = gridStore({ cols: 3, rows: 1 })
    store.applySnapshot('HHH', [0, 0, 0])
    const { ctx, fills } = fakeContext()
    drawSeatMap(
      ctx,
      store,
      fitted(store),
      size,
      1,
      { tierColors: ['#000000'], heldPattern: null },
      new SeatBuckets(3, 1),
      -1,
    )
    expect(fills).toEqual([{ style: '#000000', alpha: 0.45, shapes: 3 }])
  })
})

describe('tierColor', () => {
  it('uses the API colour or a fallback', () => {
    expect(tierColor('#d4a017', 0)).toBe('#d4a017')
    expect(tierColor('gold', 0)).toMatch(/^#[0-9a-f]{6}$/)
    expect(tierColor('', 1)).not.toBe(tierColor('', 0))
  })
})
