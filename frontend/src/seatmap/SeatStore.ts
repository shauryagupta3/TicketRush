import type { Schemas } from '@/api/client'

/**
 * Seat statuses as small numbers, so 20,000 of them fit in a Uint8Array.
 * (A const object rather than an enum: the build only allows syntax that
 * TypeScript can erase.)
 */
export const SeatStatus = { Available: 0, Held: 1, Sold: 2 } as const
export type SeatStatus = (typeof SeatStatus)[keyof typeof SeatStatus]

/** The status letters of the API and the realtime protocol (spec 13.2). */
export type SeatStatusChar = 'A' | 'H' | 'S'

/** One realtime change: `[seat_idx, status, version]` (spec 13.2). */
export type SeatChange = readonly [seatIdx: number, status: SeatStatusChar, version: number]

export interface SeatCounts {
  available: number
  held: number
  sold: number
  total: number
}

/** Data that cannot describe the same seats (lengths or indexes disagree). */
export class SeatDataError extends Error {
  constructor(message: string) {
    super(message)
    this.name = 'SeatDataError'
  }
}

/** What the store is built from; columns in seat_idx order. */
export interface SeatStoreInput {
  x: ArrayLike<number>
  y: ArrayLike<number>
  section: ArrayLike<number>
  row: readonly string[]
  number: ArrayLike<number>
  tier: ArrayLike<number>
  sectionNames: readonly string[]
  tierCount: number
}

/** A seat described for a tooltip or a screen reader. */
export interface SeatInfo {
  index: number
  section: string
  row: string
  number: number
  tier: number
  status: SeatStatus
}

/** Letter → status code; -1 for anything else. */
export function statusFromChar(char: string): SeatStatus | -1 {
  switch (char) {
    case 'A':
      return SeatStatus.Available
    case 'H':
      return SeatStatus.Held
    case 'S':
      return SeatStatus.Sold
    default:
      return -1
  }
}

const NO_VERSION = -1
/** Used when a venue has too few seats to measure their spacing. */
const DEFAULT_SPACING = 10
/** How many seats are sampled to estimate the spacing. */
const SPACING_SAMPLES = 256

/**
 * Every seat of one event, outside React (spec 17.2).
 *
 * Positions, tiers and sections never change after publishing; status and
 * version change with every hold, sale and release. Everything lives in
 * typed arrays indexed by seat_idx, so a 20,000-seat map is a few hundred
 * kilobytes and drawing it allocates nothing per seat.
 *
 * Changes are versioned per seat (ADR-0008): a change is applied only if its
 * version is newer than the one the store holds, so duplicated, late or
 * reordered messages cannot move a seat backwards. Listeners are told once
 * per batch, and the canvas then redraws at most once per animation frame.
 */
export class SeatStore {
  readonly size: number
  readonly x: Int32Array
  readonly y: Int32Array
  readonly section: Uint16Array
  readonly number: Int32Array
  readonly tier: Uint8Array
  readonly status: Uint8Array
  readonly version: Float64Array
  readonly rowLabel: readonly string[]
  readonly sectionNames: readonly string[]
  readonly tierCount: number
  /** Smallest box containing every seat centre (all 0 for an empty venue). */
  readonly bounds: { minX: number; minY: number; maxX: number; maxY: number }
  /** Typical distance between neighbouring seats, in layout units. */
  readonly spacing: number

  // Spatial grid for hit tests: the seats of cell c are
  // cellSeats[cellStart[c] .. cellStart[c + 1]).
  private readonly cellSize: number
  private readonly cols: number
  private readonly rows: number
  private readonly cellStart: Int32Array
  private readonly cellSeats: Int32Array

  private readonly counts = [0, 0, 0]
  private snapshotLoaded = false
  private revision = 0
  private readonly listeners = new Set<() => void>()

  constructor(input: SeatStoreInput) {
    const n = input.x.length
    for (const [name, column] of [
      ['y', input.y],
      ['section', input.section],
      ['row', input.row],
      ['number', input.number],
      ['tier', input.tier],
    ] as const) {
      if (column.length !== n) {
        throw new SeatDataError(`Seat column "${name}" has ${column.length} entries, expected ${n}`)
      }
    }
    if (input.tierCount > 255) throw new SeatDataError('More than 255 price tiers')

    this.size = n
    this.x = Int32Array.from(input.x)
    this.y = Int32Array.from(input.y)
    this.section = Uint16Array.from(input.section)
    this.number = Int32Array.from(input.number)
    this.tier = Uint8Array.from(input.tier)
    this.rowLabel = input.row
    this.sectionNames = input.sectionNames
    this.tierCount = input.tierCount

    for (let i = 0; i < n; i++) {
      if (input.tier[i] < 0 || input.tier[i] >= input.tierCount) {
        throw new SeatDataError(
          `Seat ${i} has tier ${input.tier[i]}, but there are ${input.tierCount} tiers`,
        )
      }
      if (input.section[i] < 0 || input.section[i] >= input.sectionNames.length) {
        throw new SeatDataError(
          `Seat ${i} has section ${input.section[i]}, but there are ${input.sectionNames.length} sections`,
        )
      }
    }

    // Until a snapshot arrives every seat counts as available with no version,
    // so the first snapshot or change always wins.
    this.status = new Uint8Array(n)
    this.version = new Float64Array(n).fill(NO_VERSION)
    this.counts[SeatStatus.Available] = n

    this.bounds = boundsOf(this.x, this.y)

    const grid = buildGrid(this.x, this.y, this.bounds)
    this.cellSize = grid.cellSize
    this.cols = grid.cols
    this.rows = grid.rows
    this.cellStart = grid.cellStart
    this.cellSeats = grid.cellSeats

    this.spacing = this.measureSpacing()
  }

  /**
   * Joins the venue layout (positions, rows, sections) and the event seat map
   * (tier per seat). Throws SeatDataError if they do not describe the same
   * seats.
   */
  static fromApi(layout: Schemas['VenueLayout'], seatMap: Schemas['EventSeatMap']): SeatStore {
    if (layout.venue_id !== seatMap.venue_id) {
      throw new SeatDataError('The seat map belongs to a different venue than the layout')
    }
    return new SeatStore({
      x: layout.seat_x,
      y: layout.seat_y,
      section: layout.seat_section,
      row: layout.seat_row,
      number: layout.seat_number,
      tier: seatMap.seat_tier,
      sectionNames: layout.sections,
      tierCount: seatMap.tiers.length,
    })
  }

  // -------------------------------------------------------------------------
  // Status updates
  // -------------------------------------------------------------------------

  /**
   * Applies a full snapshot (`GET /events/{id}/seats/status`, or the
   * realtime `snapshot` message). Each seat takes the snapshot's status unless
   * the store already holds a newer version of it: a cached snapshot read
   * before a change the store has seen must not undo that change (spec 13.3).
   * An equal version is taken, which makes applying a snapshot twice harmless.
   *
   * Throws SeatDataError, changing nothing, if the snapshot does not fit.
   * Returns how many seats changed status.
   */
  applySnapshot(status: string, versions: ArrayLike<number>): number {
    const problem = this.checkSnapshot(status, versions)
    if (problem) throw problem

    let changed = 0
    for (let i = 0; i < this.size; i++) {
      if (versions[i] < this.version[i]) continue
      if (this.set(i, statusFromChar(status[i]) as SeatStatus, versions[i])) changed++
    }
    const first = !this.snapshotLoaded
    this.snapshotLoaded = true
    if (changed > 0 || first) this.notify()
    return changed
  }

  /** Why a snapshot does not fit this store, or null if it does. Changes nothing. */
  checkSnapshot(status: string, versions: ArrayLike<number>): SeatDataError | null {
    if (status.length !== this.size || versions.length !== this.size) {
      return new SeatDataError(
        `The snapshot has ${status.length} statuses and ${versions.length} versions for ${this.size} seats`,
      )
    }
    for (let i = 0; i < this.size; i++) {
      if (statusFromChar(status[i]) === -1) {
        return new SeatDataError(`Seat ${i} has an unknown status "${status[i]}"`)
      }
      if (!Number.isFinite(versions[i])) {
        return new SeatDataError(`Seat ${i} has no valid version`)
      }
    }
    return null
  }

  /**
   * Applies realtime changes, each only if its version is newer than the
   * seat's current one (ADR-0008). Unknown seats and statuses are skipped:
   * one bad entry should not stop the rest of the batch. Listeners hear
   * about the batch once. Returns how many changes were applied.
   */
  applyChanges(changes: Iterable<SeatChange>): number {
    let applied = 0
    for (const [index, char, version] of changes) {
      if (!Number.isInteger(index) || index < 0 || index >= this.size) continue
      const status = statusFromChar(char)
      if (status === -1 || !(version > this.version[index])) continue
      this.set(index, status, version)
      applied++
    }
    if (applied > 0) this.notify()
    return applied
  }

  /** Sets one seat; returns whether its status changed. */
  private set(index: number, status: SeatStatus, version: number): boolean {
    this.version[index] = version
    const previous = this.status[index]
    if (previous === status) return false
    this.counts[previous]--
    this.counts[status]++
    this.status[index] = status
    return true
  }

  get hasSnapshot(): boolean {
    return this.snapshotLoaded
  }

  // -------------------------------------------------------------------------
  // Reading
  // -------------------------------------------------------------------------

  /** Seats per status, kept up to date with every change (O(1)). */
  getCounts(): SeatCounts {
    return {
      available: this.counts[SeatStatus.Available],
      held: this.counts[SeatStatus.Held],
      sold: this.counts[SeatStatus.Sold],
      total: this.size,
    }
  }

  /** Seats per status for each tier, in tier order (one pass over the seats). */
  getTierCounts(): SeatCounts[] {
    const result = Array.from({ length: this.tierCount }, () => ({
      available: 0,
      held: 0,
      sold: 0,
      total: 0,
    }))
    for (let i = 0; i < this.size; i++) {
      const counts = result[this.tier[i]]
      counts.total++
      const status = this.status[i]
      if (status === SeatStatus.Available) counts.available++
      else if (status === SeatStatus.Held) counts.held++
      else counts.sold++
    }
    return result
  }

  describe(index: number): SeatInfo | null {
    if (!Number.isInteger(index) || index < 0 || index >= this.size) return null
    return {
      index,
      section: this.sectionNames[this.section[index]] ?? '',
      row: this.rowLabel[index],
      number: this.number[index],
      tier: this.tier[index],
      status: this.status[index] as SeatStatus,
    }
  }

  /**
   * The seat whose centre is nearest to (x, y), in layout units, if it is
   * within `radius`; otherwise -1. Looks only at the grid cells the circle
   * touches, so it costs a handful of comparisons even for 20,000 seats.
   */
  hitTest(x: number, y: number, radius: number): number {
    return this.nearest(x, y, radius, -1)
  }

  private nearest(x: number, y: number, radius: number, exclude: number): number {
    if (this.size === 0 || !(radius >= 0)) return -1
    const { minX, minY, maxX, maxY } = this.bounds
    if (x + radius < minX || x - radius > maxX || y + radius < minY || y - radius > maxY) return -1

    const c0 = this.clampCol(Math.floor((x - radius - minX) / this.cellSize))
    const c1 = this.clampCol(Math.floor((x + radius - minX) / this.cellSize))
    const r0 = this.clampRow(Math.floor((y - radius - minY) / this.cellSize))
    const r1 = this.clampRow(Math.floor((y + radius - minY) / this.cellSize))

    let best = -1
    let bestDistance = radius * radius
    for (let row = r0; row <= r1; row++) {
      for (let col = c0; col <= c1; col++) {
        const cell = row * this.cols + col
        for (let k = this.cellStart[cell]; k < this.cellStart[cell + 1]; k++) {
          const seat = this.cellSeats[k]
          if (seat === exclude) continue
          const dx = this.x[seat] - x
          const dy = this.y[seat] - y
          const distance = dx * dx + dy * dy
          if (exclude >= 0 && distance === 0) continue // a duplicate position, not a neighbour
          if (distance < bestDistance || (best === -1 && distance === bestDistance)) {
            best = seat
            bestDistance = distance
          }
        }
      }
    }
    return best
  }

  private clampCol(col: number): number {
    return Math.min(this.cols - 1, Math.max(0, col))
  }

  private clampRow(row: number): number {
    return Math.min(this.rows - 1, Math.max(0, row))
  }

  /**
   * The median distance from a sample of seats to their nearest neighbour.
   * The renderer sizes seats from it, so layouts drawn in any unit (seats
   * 10 apart or 40 apart) look the same.
   */
  private measureSpacing(): number {
    if (this.size < 2) return DEFAULT_SPACING
    const step = Math.max(1, Math.floor(this.size / SPACING_SAMPLES))
    const distances: number[] = []
    const { maxX, minX, maxY, minY } = this.bounds
    const extent = Math.max(maxX - minX, maxY - minY)
    for (let i = 0; i < this.size; i += step) {
      for (let radius = this.cellSize; radius <= extent * 2; radius *= 2) {
        const j = this.nearest(this.x[i], this.y[i], radius, i)
        if (j >= 0) {
          distances.push(Math.hypot(this.x[j] - this.x[i], this.y[j] - this.y[i]))
          break
        }
      }
    }
    if (distances.length === 0) return DEFAULT_SPACING
    distances.sort((a, b) => a - b)
    return distances[Math.floor(distances.length / 2)]
  }

  // -------------------------------------------------------------------------
  // Subscriptions (useSyncExternalStore-compatible)
  // -------------------------------------------------------------------------

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener)
    return () => this.listeners.delete(listener)
  }

  /** Increases with every applied batch; a cheap "has anything changed". */
  getRevision = (): number => this.revision

  private notify() {
    this.revision++
    for (const listener of this.listeners) listener()
  }
}

function boundsOf(x: Int32Array, y: Int32Array) {
  if (x.length === 0) return { minX: 0, minY: 0, maxX: 0, maxY: 0 }
  let minX = Infinity
  let minY = Infinity
  let maxX = -Infinity
  let maxY = -Infinity
  for (let i = 0; i < x.length; i++) {
    if (x[i] < minX) minX = x[i]
    if (x[i] > maxX) maxX = x[i]
    if (y[i] < minY) minY = y[i]
    if (y[i] > maxY) maxY = y[i]
  }
  return { minX, minY, maxX, maxY }
}

/**
 * Buckets seats into square cells (a counting sort, two passes, no per-seat
 * objects). Cells are sized for about one seat each on average, and doubled
 * while there would be more than four cells per seat, so a layout with huge
 * empty areas does not allocate a huge grid.
 */
function buildGrid(x: Int32Array, y: Int32Array, bounds: SeatStore['bounds']) {
  const n = x.length
  const width = bounds.maxX - bounds.minX
  const height = bounds.maxY - bounds.minY
  let cellSize = Math.max(1, Math.sqrt((Math.max(width, 1) * Math.max(height, 1)) / Math.max(n, 1)))
  let cols = Math.floor(width / cellSize) + 1
  let rows = Math.floor(height / cellSize) + 1
  while (cols * rows > 4 * n + 16) {
    cellSize *= 2
    cols = Math.floor(width / cellSize) + 1
    rows = Math.floor(height / cellSize) + 1
  }

  const cellOf = new Int32Array(n)
  const cellStart = new Int32Array(cols * rows + 1)
  for (let i = 0; i < n; i++) {
    const col = Math.min(cols - 1, Math.floor((x[i] - bounds.minX) / cellSize))
    const row = Math.min(rows - 1, Math.floor((y[i] - bounds.minY) / cellSize))
    cellOf[i] = row * cols + col
    cellStart[cellOf[i] + 1]++
  }
  for (let c = 0; c < cols * rows; c++) cellStart[c + 1] += cellStart[c]
  const fill = cellStart.slice(0, cols * rows)
  const cellSeats = new Int32Array(n)
  for (let i = 0; i < n; i++) cellSeats[fill[cellOf[i]]++] = i

  return { cellSize, cols, rows, cellStart, cellSeats }
}
