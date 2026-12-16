import { http, HttpResponse } from 'msw'

import type { Schemas } from '@/api/client'

import { apiURL } from './urls'

/**
 * Catalogue fixtures typed by the OpenAPI schemas (schema.gen.ts), so a
 * contract change that the fixtures no longer match fails the type check.
 */

export const VENUE_ID = '01a27811-6b00-7c11-9d22-0a1b2c3d4e5f'
export const EVENT_ID = '01a27811-7c00-7d22-8e33-1a2b3c4d5e6f'
const ORGANIZER_ID = '01a27811-5a9c-7d08-a213-7196ec6eeb3d'

export const testVenue: Schemas['EventVenue'] = { id: VENUE_ID, name: 'Demo Arena', city: 'Pune' }

export const testTiers: Schemas['PriceTier'][] = [
  {
    id: '01a27811-8d00-7e33-9f44-2a3b4c5d6e70',
    name: 'Gold',
    price_paise: 250000,
    color: '#d4a017',
    sort_order: 0,
  },
  {
    id: '01a27811-8d00-7e33-9f44-2a3b4c5d6e71',
    name: 'Silver',
    price_paise: 120050,
    color: '#8a8f98',
    sort_order: 1,
  },
]

export function eventSummary(
  overrides: Partial<Schemas['EventSummary']> = {},
): Schemas['EventSummary'] {
  return {
    id: EVENT_ID,
    title: 'Arijit Live in Pune',
    category: 'music',
    starts_at: '2027-01-20T14:00:00Z',
    sale_opens_at: '2026-12-20T04:30:00Z',
    status: 'PUBLISHED',
    sale_state: 'UPCOMING',
    high_demand: false,
    venue: testVenue,
    price_from_paise: 120050,
    ...overrides,
  }
}

export const testEvents: Schemas['EventSummary'][] = [
  eventSummary(),
  eventSummary({
    id: '01a27811-7c00-7d22-8e33-1a2b3c4d5e70',
    title: 'Pune Derby',
    category: 'sports',
    sale_state: 'ON_SALE',
    starts_at: '2027-02-01T13:30:00Z',
    venue: { id: VENUE_ID, name: 'City Stadium', city: 'Mumbai' },
    price_from_paise: 50000,
  }),
  eventSummary({
    id: '01a27811-7c00-7d22-8e33-1a2b3c4d5e71',
    title: 'Open Mic Night',
    category: 'comedy',
    sale_state: 'CANCELLED',
    status: 'CANCELLED',
    price_from_paise: null,
  }),
]

export function eventPage(
  items: Schemas['EventSummary'][],
  nextCursor: string | null = null,
): Schemas['EventPage'] {
  return { items, next_cursor: nextCursor }
}

export function eventDetail(
  overrides: Partial<Schemas['EventDetail']> = {},
): Schemas['EventDetail'] {
  return {
    id: EVENT_ID,
    title: 'Arijit Live in Pune',
    description: 'An evening of songs.\nGates open at 6 pm.',
    category: 'music',
    starts_at: '2027-01-20T14:00:00Z',
    sale_opens_at: '2026-12-20T04:30:00Z',
    status: 'PUBLISHED',
    sale_state: 'UPCOMING',
    high_demand: false,
    admission_rate: 20,
    admission_cap: 1000,
    venue: testVenue,
    organizer_id: ORGANIZER_ID,
    price_from_paise: 120050,
    seat_total: 12,
    tiers: testTiers,
    section_tiers: [
      {
        section_id: '01a27811-9e00-7f44-8a55-3a4b5c6d7e80',
        section_name: 'Floor',
        tier_id: testTiers[0].id,
      },
      {
        section_id: '01a27811-9e00-7f44-8a55-3a4b5c6d7e81',
        section_name: 'Balcony',
        tier_id: testTiers[1].id,
      },
    ],
    published_at: '2026-12-15T10:00:00Z',
    cancelled_at: null,
    created_at: '2026-12-14T10:00:00Z',
    server_time: '2026-12-16T10:00:00Z',
    ...overrides,
  }
}

/**
 * A 12-seat venue: Floor rows A and B (4 seats each, Gold) and Balcony row
 * C (4 seats, Silver), 10 layout units apart.
 */
export const testLayout: Schemas['VenueLayout'] = {
  venue_id: VENUE_ID,
  width: 40,
  height: 41,
  sections: ['Floor', 'Balcony'],
  seat_section: [0, 0, 0, 0, 0, 0, 0, 0, 1, 1, 1, 1],
  seat_row: ['A', 'A', 'A', 'A', 'B', 'B', 'B', 'B', 'C', 'C', 'C', 'C'],
  seat_number: [1, 2, 3, 4, 1, 2, 3, 4, 1, 2, 3, 4],
  seat_x: [0, 10, 20, 30, 0, 10, 20, 30, 0, 10, 20, 30],
  seat_y: [0, 0, 0, 0, 10, 10, 10, 10, 40, 40, 40, 40],
}

export const testSeatMap: Schemas['EventSeatMap'] = {
  event_id: EVENT_ID,
  venue_id: VENUE_ID,
  tiers: testTiers,
  seat_tier: [0, 0, 0, 0, 0, 0, 0, 0, 1, 1, 1, 1],
}

/** 7 available, 2 held, 3 sold. */
export const testSeatStatus: Schemas['SeatStatus'] = {
  event_id: EVENT_ID,
  as_of: '2026-12-16T10:00:00Z',
  status: 'AAHSAAASAHSA',
  versions: [0, 0, 1, 2, 0, 0, 0, 2, 0, 1, 2, 0],
}

/** Handlers serving one event, its seat map, layout and status snapshot. */
export function catalogueHandlers({
  detail = eventDetail(),
  layout = testLayout,
  seatMap = testSeatMap,
  status = testSeatStatus,
}: {
  detail?: Schemas['EventDetail']
  layout?: Schemas['VenueLayout']
  seatMap?: Schemas['EventSeatMap']
  status?: Schemas['SeatStatus']
} = {}) {
  return [
    http.get(apiURL(`/events/${EVENT_ID}`), () => HttpResponse.json(detail)),
    http.get(apiURL(`/events/${EVENT_ID}/seatmap`), () => HttpResponse.json(seatMap)),
    http.get(apiURL(`/venues/${VENUE_ID}/layout`), () => HttpResponse.json(layout)),
    http.get(apiURL(`/events/${EVENT_ID}/seats/status`), () => HttpResponse.json(status)),
  ]
}
