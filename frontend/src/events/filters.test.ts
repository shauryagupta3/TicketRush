import { describe, expect, it } from 'vitest'

import {
  filtersFromParams,
  filtersToParams,
  filtersToQuery,
  hasFilters,
  NO_FILTERS,
} from './filters'

describe('filtersFromParams', () => {
  it('reads every filter', () => {
    const params = new URLSearchParams(
      'q=arijit&city=Pune&category=music&from=2026-12-20&to=2026-12-31',
    )
    expect(filtersFromParams(params)).toEqual({
      q: 'arijit',
      city: 'Pune',
      category: 'music',
      from: '2026-12-20',
      to: '2026-12-31',
    })
  })

  it('drops values the API would reject', () => {
    const params = new URLSearchParams(
      `q=${'x'.repeat(150)}&category=opera&from=2026-02-31&to=tomorrow&city=%20%20`,
    )
    expect(filtersFromParams(params)).toEqual({
      ...NO_FILTERS,
      q: 'x'.repeat(100),
    })
  })

  it('treats missing parameters as no filter', () => {
    expect(filtersFromParams(new URLSearchParams())).toEqual(NO_FILTERS)
    expect(hasFilters(NO_FILTERS)).toBe(false)
  })
})

describe('filtersToParams', () => {
  it('leaves empty filters out', () => {
    expect(filtersToParams({ ...NO_FILTERS, city: 'Pune', category: 'sports' }).toString()).toBe(
      'city=Pune&category=sports',
    )
  })

  it('round-trips through the address bar', () => {
    const filters = {
      q: 'live',
      city: 'Mumbai',
      category: 'comedy' as const,
      from: '2027-01-01',
      to: '',
    }
    expect(filtersFromParams(filtersToParams(filters))).toEqual(filters)
  })
})

describe('filtersToQuery', () => {
  it('sends local day boundaries, with an inclusive end day', () => {
    const query = filtersToQuery({ ...NO_FILTERS, from: '2026-12-20', to: '2026-12-31' })
    expect(query).toEqual({
      from: new Date(2026, 11, 20).toISOString(),
      to: new Date(2027, 0, 1).toISOString(),
    })
  })

  it('sends only the filters that are set', () => {
    expect(filtersToQuery({ ...NO_FILTERS, q: 'derby', category: 'sports' })).toEqual({
      q: 'derby',
      category: 'sports',
    })
    expect(filtersToQuery(NO_FILTERS)).toEqual({})
  })
})
