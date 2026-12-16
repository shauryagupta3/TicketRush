import type { operations } from '@/api/schema.gen'
import type { Schemas } from '@/api/client'

type EventCategory = Schemas['EventCategory']
export type ListEventsQuery = NonNullable<operations['listEvents']['parameters']['query']>

/**
 * Every category of the contract, in the order the filter shows them. The
 * `satisfies` check fails to compile if the contract gains or loses one.
 */
export const EVENT_CATEGORIES = [
  'music',
  'sports',
  'comedy',
  'theatre',
  'conference',
  'other',
] as const satisfies readonly EventCategory[]

type MissingCategory = Exclude<EventCategory, (typeof EVENT_CATEGORIES)[number]>
// Compile-time check that the list above is complete.
const categoriesComplete: MissingCategory extends never ? true : false = true
void categoriesComplete

/**
 * The event list filters as they appear in the address bar. Dates are plain
 * calendar days (`2026-12-20`), as a date input produces them; empty means
 * "no filter".
 */
export interface EventFilters {
  q: string
  city: string
  category: EventCategory | ''
  from: string
  to: string
}

export const NO_FILTERS: EventFilters = { q: '', city: '', category: '', from: '', to: '' }

const FILTER_KEYS = ['q', 'city', 'category', 'from', 'to'] as const

const DAY = /^(\d{4})-(\d{2})-(\d{2})$/

/** A local Date for a `YYYY-MM-DD` day, or null if it is not a real day. */
function parseDay(day: string): Date | null {
  const match = DAY.exec(day)
  if (!match) return null
  const [year, month, date] = [Number(match[1]), Number(match[2]) - 1, Number(match[3])]
  const parsed = new Date(year, month, date)
  // new Date(2026, 1, 31) quietly becomes 3 March; reject such days.
  if (parsed.getFullYear() !== year || parsed.getMonth() !== month || parsed.getDate() !== date) {
    return null
  }
  return parsed
}

function isCategory(value: string): value is EventCategory {
  return (EVENT_CATEGORIES as readonly string[]).includes(value)
}

/**
 * Reads the filters from the address bar. Values a person could have typed
 * by hand but the API would reject (an unknown category, a malformed date,
 * text over 100 characters) are dropped instead of turning the page into an
 * error.
 */
export function filtersFromParams(params: URLSearchParams): EventFilters {
  const text = (key: string) => (params.get(key) ?? '').trim().slice(0, 100)
  const category = text('category')
  const day = (key: string) => (parseDay(text(key)) ? text(key) : '')
  return {
    q: text('q'),
    city: text('city'),
    category: isCategory(category) ? category : '',
    from: day('from'),
    to: day('to'),
  }
}

/** The address-bar form of the filters; empty filters are left out. */
export function filtersToParams(filters: EventFilters): URLSearchParams {
  const params = new URLSearchParams()
  for (const key of FILTER_KEYS) {
    const value = filters[key].trim()
    if (value) params.set(key, value)
  }
  return params
}

export function hasFilters(filters: EventFilters): boolean {
  return FILTER_KEYS.some((key) => filters[key] !== '')
}

/**
 * The query parameters for GET /events. Days are turned into instants in the
 * visitor's time zone: `from` is the start of that day, and `to` is the
 * start of the following day, because the API's `to` is exclusive and a
 * person choosing "to 31 December" means "including the 31st".
 */
export function filtersToQuery(filters: EventFilters): ListEventsQuery {
  const query: ListEventsQuery = {}
  if (filters.q) query.q = filters.q
  if (filters.city) query.city = filters.city
  if (filters.category) query.category = filters.category
  const from = parseDay(filters.from)
  if (from) query.from = from.toISOString()
  const to = parseDay(filters.to)
  if (to) {
    to.setDate(to.getDate() + 1)
    query.to = to.toISOString()
  }
  return query
}
