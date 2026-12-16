import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { http, HttpResponse } from 'msw'
import { afterEach, describe, expect, it, vi } from 'vitest'

import {
  catalogueHandlers,
  EVENT_ID,
  eventDetail,
  eventPage,
  eventSummary,
  testEvents,
  testSeatStatus,
  VENUE_ID,
} from '@/test/catalogue'
import { renderApp } from '@/test/render'
import { apiError, apiURL, server } from '@/test/server'

/** Serves GET /events and records each request's query string. */
function recordEventRequests(
  respond: (url: URL) => Response = () => HttpResponse.json(eventPage(testEvents)),
) {
  const requests: URL[] = []
  server.use(
    http.get(apiURL('/events'), ({ request }) => {
      const url = new URL(request.url)
      requests.push(url)
      return respond(url)
    }),
  )
  return requests
}

describe('EventListPage', () => {
  it('shows a card per event', async () => {
    renderApp('/')

    const list = await screen.findByRole('list', { name: 'Events' })
    const cards = within(list).getAllByRole('listitem')
    expect(cards).toHaveLength(3)

    const first = within(cards[0])
    expect(first.getByRole('link', { name: 'Arijit Live in Pune' })).toHaveAttribute(
      'href',
      `/events/${EVENT_ID}`,
    )
    expect(first.getByText('Demo Arena, Pune')).toBeInTheDocument()
    expect(first.getByText('From ₹1,200.50')).toBeInTheDocument()
    expect(first.getByText('Sale soon')).toBeInTheDocument()
    expect(first.getByText('Music')).toBeInTheDocument()
    expect(within(cards[1]).getByText('On sale')).toBeInTheDocument()
    expect(within(cards[1]).getByText('From ₹500')).toBeInTheDocument()
    expect(within(cards[2]).getByText('Cancelled')).toBeInTheDocument()
    expect(within(cards[2]).getByText('Prices coming soon')).toBeInTheDocument()
  })

  it('puts the filters in the address and sends them to the API', async () => {
    const requests = recordEventRequests()
    const { user, router } = renderApp('/')
    await screen.findByRole('list', { name: 'Events' })
    expect(requests[0].searchParams.toString()).toBe('limit=12')

    await user.type(screen.getByLabelText('City'), 'Mumbai')
    await user.type(screen.getByLabelText('Search'), 'derby')
    await user.click(screen.getByRole('button', { name: 'Search' }))

    await waitFor(() => expect(router.state.location.search).toBe('?q=derby&city=Mumbai'))
    await waitFor(() => expect(requests).toHaveLength(2))
    expect(Object.fromEntries(requests[1].searchParams)).toEqual({
      q: 'derby',
      city: 'Mumbai',
      limit: '12',
    })

    // The category applies as soon as it changes.
    await user.selectOptions(screen.getByLabelText('Category'), 'sports')
    await waitFor(() =>
      expect(router.state.location.search).toBe('?q=derby&city=Mumbai&category=sports'),
    )
    await waitFor(() => expect(requests.at(-1)?.searchParams.get('category')).toBe('sports'))

    // Back: the form and the list follow the address.
    await act(() => router.navigate(-1))
    await waitFor(() => expect(screen.getByLabelText('Category')).toHaveValue(''))
    expect(screen.getByLabelText('City')).toHaveValue('Mumbai')
  })

  it('turns a date range into instants, including the whole end day', async () => {
    const requests = recordEventRequests()
    const { router } = renderApp('/?category=theatre')
    await screen.findByRole('list', { name: 'Events' })

    fireEvent.change(screen.getByLabelText('From'), { target: { value: '2026-12-20' } })
    await waitFor(() =>
      expect(router.state.location.search).toBe('?category=theatre&from=2026-12-20'),
    )
    fireEvent.change(screen.getByLabelText('To'), { target: { value: '2026-12-31' } })
    await waitFor(() =>
      expect(router.state.location.search).toBe('?category=theatre&from=2026-12-20&to=2026-12-31'),
    )

    await waitFor(() => expect(requests.at(-1)?.searchParams.get('to')).not.toBeNull())
    const last = requests.at(-1)!.searchParams
    expect(last.get('category')).toBe('theatre')
    expect(last.get('from')).toBe(new Date(2026, 11, 20).toISOString())
    expect(last.get('to')).toBe(new Date(2027, 0, 1).toISOString())
  })

  it('sends filters from a shared link and ignores invalid ones', async () => {
    const requests = recordEventRequests()
    renderApp('/?city=Pune&category=opera&from=yesterday')
    await screen.findByRole('list', { name: 'Events' })
    expect(Object.fromEntries(requests[0].searchParams)).toEqual({ city: 'Pune', limit: '12' })
    expect(screen.getByLabelText('City')).toHaveValue('Pune')
  })

  it('loads more events with the cursor', async () => {
    const more = eventSummary({ id: '01a27811-7c00-7d22-8e33-1a2b3c4d5e99', title: 'Late Show' })
    const requests = recordEventRequests((url) =>
      url.searchParams.get('cursor') === 'page-2'
        ? HttpResponse.json(eventPage([more]))
        : HttpResponse.json(eventPage(testEvents, 'page-2')),
    )
    const { user } = renderApp('/')
    await screen.findByRole('list', { name: 'Events' })

    await user.click(screen.getByRole('button', { name: 'Load more' }))

    expect(await screen.findByRole('link', { name: 'Late Show' })).toBeInTheDocument()
    expect(screen.getAllByRole('listitem')).toHaveLength(4)
    expect(requests[1].searchParams.get('cursor')).toBe('page-2')
    // The last page has no cursor, so the button goes away.
    expect(screen.queryByRole('button', { name: 'Load more' })).not.toBeInTheDocument()
  })

  it('keeps the loaded events when loading more fails', async () => {
    recordEventRequests((url) =>
      url.searchParams.has('cursor')
        ? apiError(503, 'UNAVAILABLE')
        : HttpResponse.json(eventPage(testEvents, 'page-2')),
    )
    const { user } = renderApp('/')
    await screen.findByRole('list', { name: 'Events' })

    await user.click(screen.getByRole('button', { name: 'Load more' }))

    expect(await screen.findByText('Could not load more events')).toBeInTheDocument()
    expect(screen.getAllByRole('listitem')).toHaveLength(3)
  })

  it('says when no events match and clears the filters', async () => {
    recordEventRequests((url) =>
      HttpResponse.json(eventPage(url.searchParams.has('city') ? [] : testEvents)),
    )
    const { user, router } = renderApp('/?city=Nowhere')

    expect(await screen.findByText('No events match these filters.')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Clear filters' }))

    await waitFor(() => expect(router.state.location.search).toBe(''))
    expect(await screen.findByRole('list', { name: 'Events' })).toBeInTheDocument()
  })

  it('says when there are no events at all', async () => {
    recordEventRequests(() => HttpResponse.json(eventPage([])))
    renderApp('/')
    expect(await screen.findByText('No upcoming events yet.')).toBeInTheDocument()
  })

  it('shows loading, then an error with a working retry', async () => {
    let calls = 0
    recordEventRequests(() =>
      ++calls === 1 ? apiError(500, 'INTERNAL') : HttpResponse.json(eventPage(testEvents)),
    )
    const { user } = renderApp('/')
    expect(screen.getByRole('status', { name: 'Loading events' })).toBeInTheDocument()

    expect(await screen.findByText('Could not load events')).toBeInTheDocument()
    expect(screen.getByText('The server had a problem. Please try again.')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Try again' }))

    expect(await screen.findByRole('list', { name: 'Events' })).toBeInTheDocument()
  })
})

describe('EventDetailPage', () => {
  afterEach(() => vi.useRealTimers())

  it('shows the event, its prices and a link to the seats', async () => {
    server.use(...catalogueHandlers())
    renderApp(`/events/${EVENT_ID}`)

    expect(
      await screen.findByRole('heading', { name: 'Arijit Live in Pune', level: 1 }),
    ).toBeInTheDocument()
    expect(screen.getByText('Demo Arena, Pune')).toBeInTheDocument()
    expect(screen.getByText(/An evening of songs/)).toBeInTheDocument()
    expect(screen.getByText('Sale soon')).toBeInTheDocument()

    const tiers = within(screen.getByRole('list', { name: 'Price tiers' })).getAllByRole('listitem')
    expect(tiers.map((li) => li.textContent)).toEqual(['Gold₹2,500', 'Silver₹1,200.50'])
    expect(screen.getByRole('link', { name: 'View seats' })).toHaveAttribute(
      'href',
      `/events/${EVENT_ID}/seats`,
    )
  })

  it('counts down by the server clock and reloads when the sale opens', async () => {
    // The browser clock is five minutes slow. Only setInterval and Date are
    // faked, so MSW and Testing Library keep their real timeouts.
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval', 'Date'] })
    vi.setSystemTime(Date.parse('2026-12-16T09:55:00Z'))
    let calls = 0
    server.use(
      http.get(apiURL(`/events/${EVENT_ID}`), () => {
        calls++
        return HttpResponse.json(
          eventDetail({
            sale_opens_at: '2026-12-16T10:00:10Z',
            server_time: '2026-12-16T10:00:00Z',
            sale_state: calls === 1 ? 'UPCOMING' : 'ON_SALE',
          }),
        )
      }),
    )
    renderApp(`/events/${EVENT_ID}`)

    const timer = await screen.findByRole('timer')
    expect(timer).toHaveTextContent('00:00:10') // not 00:05:10
    expect(timer).toHaveAccessibleName('10 seconds')
    expect(screen.getByText('Sale opens in')).toBeInTheDocument()

    act(() => vi.advanceTimersByTime(1000))
    expect(screen.getByRole('timer')).toHaveTextContent('00:00:09')

    act(() => vi.advanceTimersByTime(9000))
    expect(await screen.findByText('Tickets are on sale now.')).toBeInTheDocument()
    expect(calls).toBe(2)
    expect(screen.queryByRole('timer')).not.toBeInTheDocument()
  })

  it('says the lobby is open during the lobby', async () => {
    server.use(
      ...catalogueHandlers({
        detail: eventDetail({
          high_demand: true,
          sale_state: 'LOBBY',
          sale_opens_at: '2099-01-01T00:00:00Z',
        }),
      }),
    )
    renderApp(`/events/${EVENT_ID}`)
    expect(await screen.findByText('The lobby is open. The sale starts in')).toBeInTheDocument()
    expect(screen.queryByText(/a waiting room opens/)).not.toBeInTheDocument()
  })

  it('announces the waiting room before a high-demand sale', async () => {
    server.use(
      ...catalogueHandlers({
        detail: eventDetail({ high_demand: true, sale_opens_at: '2099-01-01T00:00:00Z' }),
      }),
    )
    renderApp(`/events/${EVENT_ID}`)
    expect(await screen.findByText('Sale opens in')).toBeInTheDocument()
    expect(screen.getByText(/a waiting room opens 15 minutes before the sale/)).toBeInTheDocument()
  })

  it('has no seats link or countdown for a cancelled event', async () => {
    server.use(
      ...catalogueHandlers({
        detail: eventDetail({ status: 'CANCELLED', sale_state: 'CANCELLED' }),
      }),
    )
    renderApp(`/events/${EVENT_ID}`)
    expect(await screen.findByText(/This event has been cancelled/)).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'View seats' })).not.toBeInTheDocument()
    expect(screen.queryByRole('timer')).not.toBeInTheDocument()
  })

  it.each([
    ['an unknown event', 404, 'NOT_FOUND'],
    ['a malformed id', 400, 'VALIDATION_FAILED'],
  ])('shows "not found" for %s', async (_name, status, code) => {
    server.use(http.get(apiURL('/events/:eventId'), () => apiError(status, code)))
    renderApp('/events/nope')
    expect(await screen.findByRole('heading', { name: 'Event not found' })).toBeInTheDocument()
  })

  it('shows other errors with a retry', async () => {
    server.use(http.get(apiURL(`/events/${EVENT_ID}`), () => HttpResponse.error()))
    renderApp(`/events/${EVENT_ID}`)
    expect(await screen.findByText('Could not load this event')).toBeInTheDocument()
    expect(screen.getByText(/Could not reach the server/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument()
  })
})

describe('SeatMapPage', () => {
  it('loads the seat map, layout and status and summarises them', async () => {
    const seen: string[] = []
    server.events.on('request:start', ({ request }) => {
      seen.push(new URL(request.url).pathname)
    })
    server.use(...catalogueHandlers())
    renderApp(`/events/${EVENT_ID}/seats`)
    expect(screen.getByRole('status', { name: 'Loading the seat map' })).toBeInTheDocument()

    const summary = '12 seats: 7 available, 2 held, 3 sold.'
    expect(await screen.findByText(summary)).toBeInTheDocument()
    expect(screen.getByRole('img', { name: `Seat map. ${summary}` })).toBeInTheDocument()
    expect(
      await screen.findByRole('heading', { name: 'Seats for Arijit Live in Pune' }),
    ).toBeInTheDocument()

    const status = within(screen.getByRole('region', { name: 'Seat status' }))
    expect(status.getAllByRole('listitem').map((li) => li.textContent)).toEqual([
      'Available7',
      'Held2',
      'Sold3',
    ])
    const tiers = within(screen.getByRole('region', { name: 'Price tiers' }))
    expect(tiers.getAllByRole('listitem').map((li) => li.textContent)).toEqual([
      'Gold ₹2,5005 of 8 left',
      'Silver ₹1,200.502 of 4 left',
    ])

    // jsdom cannot draw; the page says so instead of failing.
    expect(screen.getByText(/This browser cannot draw the seat map/)).toBeInTheDocument()
    for (const name of ['Zoom in', 'Zoom out', 'Fit to screen']) {
      expect(screen.getByRole('button', { name })).toBeInTheDocument()
    }
    expect(seen).toEqual(
      expect.arrayContaining([
        `/api/v1/events/${EVENT_ID}/seatmap`,
        `/api/v1/events/${EVENT_ID}/seats/status`,
        `/api/v1/venues/${VENUE_ID}/layout`,
      ]),
    )
    server.events.removeAllListeners()
  })

  it('applies a refreshed snapshot', async () => {
    let calls = 0
    // The first matching handler wins, so the override goes first.
    server.use(
      http.get(apiURL(`/events/${EVENT_ID}/seats/status`), () => {
        calls++
        return HttpResponse.json(
          calls === 1
            ? testSeatStatus
            : // Seat 0 sold since; seat 2 is listed with an older version and must not change.
              {
                ...testSeatStatus,
                status: 'SAASAAASAHSA',
                versions: [1, 0, 0, 2, 0, 0, 0, 2, 0, 1, 2, 0],
              },
        )
      }),
      ...catalogueHandlers(),
    )
    const { user } = renderApp(`/events/${EVENT_ID}/seats`)
    expect(await screen.findByText('12 seats: 7 available, 2 held, 3 sold.')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Refresh' }))

    expect(await screen.findByText('12 seats: 6 available, 2 held, 4 sold.')).toBeInTheDocument()
  })

  it('shows an error with a retry when a resource fails', async () => {
    let calls = 0
    server.use(
      http.get(apiURL(`/events/${EVENT_ID}/seats/status`), () =>
        ++calls === 1 ? apiError(503, 'UNAVAILABLE') : HttpResponse.json(testSeatStatus),
      ),
      ...catalogueHandlers(),
    )
    const { user } = renderApp(`/events/${EVENT_ID}/seats`)

    expect(await screen.findByText('Could not load the seat map')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Try again' }))

    expect(await screen.findByText('12 seats: 7 available, 2 held, 3 sold.')).toBeInTheDocument()
  })

  it('shows "not found" for an event without a seat map', async () => {
    server.use(
      http.get(apiURL('/events/:eventId'), () => apiError(404, 'NOT_FOUND')),
      http.get(apiURL('/events/:eventId/seatmap'), () => apiError(404, 'NOT_FOUND')),
      http.get(apiURL('/events/:eventId/seats/status'), () => apiError(404, 'NOT_FOUND')),
    )
    renderApp(`/events/${EVENT_ID}/seats`)
    expect(await screen.findByRole('heading', { name: 'Event not found' })).toBeInTheDocument()
  })

  it('refuses data that does not fit together', async () => {
    server.use(
      ...catalogueHandlers({ status: { ...testSeatStatus, status: 'AAA', versions: [0, 0, 0] } }),
    )
    renderApp(`/events/${EVENT_ID}/seats`)
    expect(await screen.findByText('The seat map could not be drawn')).toBeInTheDocument()
  })
})
