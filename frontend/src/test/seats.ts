import { SeatStore, type SeatStoreInput } from '@/seatmap/SeatStore'

/**
 * A rectangular block of seats for tests: `cols` × `rows` seats `spacing`
 * layout units apart, row by row, in one section per `rowsPerSection` rows,
 * with tiers assigned round-robin per row.
 */
export function gridSeats({
  cols,
  rows,
  spacing = 10,
  tierCount = 1,
  rowsPerSection = rows,
}: {
  cols: number
  rows: number
  spacing?: number
  tierCount?: number
  rowsPerSection?: number
}): SeatStoreInput {
  const n = cols * rows
  const input = {
    x: new Int32Array(n),
    y: new Int32Array(n),
    section: new Uint16Array(n),
    row: new Array<string>(n),
    number: new Int32Array(n),
    tier: new Uint8Array(n),
    sectionNames: Array.from({ length: Math.ceil(rows / rowsPerSection) }, (_, i) => `S${i + 1}`),
    tierCount,
  }
  for (let r = 0; r < rows; r++) {
    for (let c = 0; c < cols; c++) {
      const i = r * cols + c
      input.x[i] = c * spacing
      input.y[i] = r * spacing
      input.section[i] = Math.floor(r / rowsPerSection)
      input.row[i] = `R${r + 1}`
      input.number[i] = c + 1
      input.tier[i] = r % tierCount
    }
  }
  return input
}

export function gridStore(options: Parameters<typeof gridSeats>[0]): SeatStore {
  return new SeatStore(gridSeats(options))
}

/** A snapshot string of `n` seats, all with the same status. */
export function uniformSnapshot(n: number, char: 'A' | 'H' | 'S' = 'A', version = 0) {
  return { status: char.repeat(n), versions: new Array<number>(n).fill(version) }
}
