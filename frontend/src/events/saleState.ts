import type { Schemas } from '@/api/client'

export type SaleState = Schemas['SaleState']

type BadgeVariant = 'default' | 'secondary' | 'destructive' | 'outline'

interface SaleStateInfo {
  label: string
  variant: BadgeVariant
}

/**
 * How each derived sale state (docs/spec.md 5.5) is shown. A Record over the
 * contract's enum, so a new state fails to compile until it has a label.
 */
export const SALE_STATES: Record<SaleState, SaleStateInfo> = {
  DRAFT: { label: 'Draft', variant: 'outline' },
  UPCOMING: { label: 'Sale soon', variant: 'secondary' },
  LOBBY: { label: 'Lobby open', variant: 'default' },
  ON_SALE: { label: 'On sale', variant: 'default' },
  SOLD_OUT: { label: 'Sold out', variant: 'outline' },
  SALE_CLOSED: { label: 'Sale closed', variant: 'outline' },
  CANCELLED: { label: 'Cancelled', variant: 'destructive' },
}

/** States in which the page counts down to `sale_opens_at`. */
export function countsDownToSale(state: SaleState): boolean {
  return state === 'UPCOMING' || state === 'LOBBY'
}
