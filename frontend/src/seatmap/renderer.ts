import { SeatStatus, type SeatStore } from './SeatStore'
import type { Size, View } from './viewport'

/**
 * Drawing the seat map on a 2D canvas.
 *
 * A canvas path filled once is far cheaper than one fill per seat, so seats
 * are first grouped ("bucketed") by how they look: available seats per tier,
 * held seats per tier, and sold seats. Each group is then one path and one
 * fill: about 2 × tiers + 1 fills per frame, whether there are 200 seats or
 * 20,000. The grouping reuses preallocated typed arrays, so a frame creates
 * no objects per seat.
 *
 * Status is never shown by colour alone (spec 17.2): held seats are faded
 * and hatched, sold seats are grey with a cross.
 */

/** The canvas calls the renderer needs; a fake in tests records them. */
export type SeatCanvasContext = Pick<
  CanvasRenderingContext2D,
  | 'setTransform'
  | 'clearRect'
  | 'beginPath'
  | 'moveTo'
  | 'lineTo'
  | 'arc'
  | 'rect'
  | 'fill'
  | 'stroke'
  | 'fillStyle'
  | 'strokeStyle'
  | 'lineWidth'
  | 'globalAlpha'
>

/** Seat radius as a share of the distance between neighbouring seats. */
export const SEAT_RADIUS_RATIO = 0.4
/** Below this on-screen radius seats are drawn as squares (much faster). */
const SQUARE_BELOW_PX = 1.5
/** Seats never get smaller than this on screen, so far zoom-out stays visible. */
const MIN_RADIUS_PX = 0.75
/** The sold cross is drawn once seats are at least this big on screen. */
const CROSS_FROM_PX = 3

export const SOLD_FILL = '#d4d4d8'
export const SOLD_MARK = '#52525b'
const HELD_ALPHA = 0.45
const HOVER_RING = '#0a0a0a'
const FALLBACK_TIER_COLORS = ['#2563eb', '#16a34a', '#d97706', '#9333ea', '#dc2626', '#0891b2']

/** A tier colour from the API, or a fallback if it is not "#rrggbb". */
export function tierColor(color: string, index: number): string {
  return /^#[0-9a-f]{6}$/i.test(color)
    ? color
    : FALLBACK_TIER_COLORS[index % FALLBACK_TIER_COLORS.length]
}

/**
 * Seat indexes grouped by look, reused frame after frame. Group k holds
 * `order[start[k] .. start[k + 1])`. Groups: available seats of tier t are
 * group t, held seats of tier t are group tiers + t, sold seats are the last
 * group (sold seats all look the same).
 */
export class SeatBuckets {
  readonly tierCount: number
  readonly groupCount: number
  readonly order: Int32Array
  readonly start: Int32Array
  private readonly groupOf: Int16Array
  private readonly cursor: Int32Array

  constructor(seatCount: number, tierCount: number) {
    this.tierCount = tierCount
    this.groupCount = 2 * tierCount + 1
    this.order = new Int32Array(seatCount)
    this.start = new Int32Array(this.groupCount + 1)
    this.groupOf = new Int16Array(seatCount)
    this.cursor = new Int32Array(this.groupCount)
  }

  availableGroup(tier: number) {
    return tier
  }

  heldGroup(tier: number) {
    return this.tierCount + tier
  }

  get soldGroup() {
    return 2 * this.tierCount
  }

  /** Number of seats in group `group` after the last fill. */
  sizeOf(group: number) {
    return this.start[group + 1] - this.start[group]
  }

  /**
   * Groups the seats that are on screen (within `margin` pixels of it).
   * A counting sort: one pass to count, one to place. Returns how many seats
   * are visible.
   */
  fill(store: SeatStore, view: View, size: Size, margin: number): number {
    const { x, y, tier, status } = store
    const { scale, tx, ty } = view
    const start = this.start
    start.fill(0)
    const left = -margin
    const top = -margin
    const right = size.width + margin
    const bottom = size.height + margin

    for (let i = 0; i < store.size; i++) {
      const sx = x[i] * scale + tx
      const sy = y[i] * scale + ty
      if (sx < left || sx > right || sy < top || sy > bottom) {
        this.groupOf[i] = -1
        continue
      }
      const s = status[i]
      const group =
        s === SeatStatus.Available
          ? tier[i]
          : s === SeatStatus.Held
            ? this.tierCount + tier[i]
            : 2 * this.tierCount
      this.groupOf[i] = group
      start[group + 1]++
    }

    for (let g = 0; g < this.groupCount; g++) start[g + 1] += start[g]
    const visible = start[this.groupCount]
    // Write position of each group, starting at the group's first slot.
    const cursor = this.cursor
    cursor.set(start.subarray(0, this.groupCount))
    for (let i = 0; i < store.size; i++) {
      const group = this.groupOf[i]
      if (group >= 0) this.order[cursor[group]++] = i
    }
    return visible
  }
}

export interface DrawStyle {
  /** One CSS colour per tier, in tier order. */
  tierColors: readonly string[]
  /** Diagonal stripes laid over held seats; null where patterns are unavailable. */
  heldPattern: CanvasPattern | null
}

export interface DrawStats {
  visible: number
  fills: number
  radius: number
}

/** On-screen seat radius in CSS pixels for a view. */
export function seatRadiusPx(store: SeatStore, view: View): number {
  return Math.max(MIN_RADIUS_PX, store.spacing * SEAT_RADIUS_RATIO * view.scale)
}

/**
 * Draws one frame. `size` is in CSS pixels; the context is scaled by
 * `pixelRatio`, so the canvas backing store has width × pixelRatio pixels and
 * stays sharp on high-density screens.
 */
export function drawSeatMap(
  ctx: SeatCanvasContext,
  store: SeatStore,
  view: View,
  size: Size,
  pixelRatio: number,
  style: DrawStyle,
  buckets: SeatBuckets,
  hovered: number,
): DrawStats {
  ctx.setTransform(pixelRatio, 0, 0, pixelRatio, 0, 0)
  ctx.clearRect(0, 0, size.width, size.height)

  const r = seatRadiusPx(store, view)
  const visible = buckets.fill(store, view, size, r)
  const square = r < SQUARE_BELOW_PX
  let fills = 0

  const traceGroup = (group: number) => {
    const { x, y } = store
    const { scale, tx, ty } = view
    ctx.beginPath()
    for (let k = buckets.start[group]; k < buckets.start[group + 1]; k++) {
      const i = buckets.order[k]
      const sx = x[i] * scale + tx
      const sy = y[i] * scale + ty
      if (square) {
        ctx.rect(sx - r, sy - r, 2 * r, 2 * r)
      } else {
        ctx.moveTo(sx + r, sy)
        ctx.arc(sx, sy, r, 0, 2 * Math.PI)
      }
    }
  }

  for (let t = 0; t < store.tierCount; t++) {
    const color = style.tierColors[t] ?? tierColor('', t)

    const available = buckets.availableGroup(t)
    if (buckets.sizeOf(available) > 0) {
      traceGroup(available)
      ctx.fillStyle = color
      ctx.fill()
      fills++
    }

    const held = buckets.heldGroup(t)
    if (buckets.sizeOf(held) > 0) {
      traceGroup(held)
      ctx.globalAlpha = HELD_ALPHA
      ctx.fillStyle = color
      ctx.fill()
      ctx.globalAlpha = 1
      fills++
      if (style.heldPattern && !square) {
        // The same path again, with stripes on top of the faded colour.
        ctx.fillStyle = style.heldPattern
        ctx.fill()
        fills++
      }
    }
  }

  const sold = buckets.soldGroup
  if (buckets.sizeOf(sold) > 0) {
    traceGroup(sold)
    ctx.fillStyle = SOLD_FILL
    ctx.fill()
    fills++
    if (r >= CROSS_FROM_PX) {
      ctx.beginPath()
      const d = r * 0.5
      for (let k = buckets.start[sold]; k < buckets.start[sold + 1]; k++) {
        const i = buckets.order[k]
        const sx = store.x[i] * view.scale + view.tx
        const sy = store.y[i] * view.scale + view.ty
        ctx.moveTo(sx - d, sy - d)
        ctx.lineTo(sx + d, sy + d)
        ctx.moveTo(sx + d, sy - d)
        ctx.lineTo(sx - d, sy + d)
      }
      ctx.strokeStyle = SOLD_MARK
      ctx.lineWidth = Math.max(1, r * 0.18)
      ctx.stroke()
    }
  }

  if (hovered >= 0 && hovered < store.size) {
    const sx = store.x[hovered] * view.scale + view.tx
    const sy = store.y[hovered] * view.scale + view.ty
    ctx.beginPath()
    ctx.arc(sx, sy, r + 2, 0, 2 * Math.PI)
    ctx.strokeStyle = HOVER_RING
    ctx.lineWidth = 2
    ctx.stroke()
  }

  return { visible, fills, radius: r }
}

/**
 * A small tile of diagonal stripes, repeated over held seats. Returns null
 * if the browser cannot make an offscreen canvas.
 */
export function createHeldPattern(ctx: CanvasRenderingContext2D): CanvasPattern | null {
  const tile = document.createElement('canvas')
  tile.width = 6
  tile.height = 6
  const t = tile.getContext('2d')
  if (!t) return null
  t.strokeStyle = 'rgba(0, 0, 0, 0.6)'
  t.lineWidth = 1.5
  t.beginPath()
  // Three segments so the stripes join seamlessly across tiles.
  t.moveTo(0, 6)
  t.lineTo(6, 0)
  t.moveTo(-1, 1)
  t.lineTo(1, -1)
  t.moveTo(5, 7)
  t.lineTo(7, 5)
  t.stroke()
  return ctx.createPattern(tile, 'repeat')
}
