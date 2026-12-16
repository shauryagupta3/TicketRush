import { useSyncExternalStore } from 'react'

import type { SeatStore } from './SeatStore'

/**
 * Re-renders the calling component whenever the store applies a batch of
 * changes, and returns the store's revision number (use it as a memo key).
 * The canvas does not need this: it redraws through its own subscription.
 */
export function useSeatStoreRevision(store: SeatStore): number {
  return useSyncExternalStore(store.subscribe, store.getRevision)
}
