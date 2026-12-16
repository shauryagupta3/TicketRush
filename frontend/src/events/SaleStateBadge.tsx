import { Badge } from '@/components/ui/badge'

import { SALE_STATES, type SaleState } from './saleState'

export function SaleStateBadge({ state }: { state: SaleState }) {
  const { label, variant } = SALE_STATES[state]
  return <Badge variant={variant}>{label}</Badge>
}
