/**
 * Display formatting shared by every page. Money is integer paise in the API
 * (1 rupee = 100 paise); times are RFC 3339 in UTC and shown in the
 * visitor's own time zone.
 */

const rupees = new Intl.NumberFormat('en-IN', { style: 'currency', currency: 'INR' })
const wholeRupees = new Intl.NumberFormat('en-IN', {
  style: 'currency',
  currency: 'INR',
  minimumFractionDigits: 0,
  maximumFractionDigits: 0,
})

/**
 * Formats paise as rupees with Indian digit grouping: 250000 → "₹2,500",
 * 12345 → "₹123.45", 10000000 → "₹1,00,000". Whole amounts drop ".00",
 * which is how ticket prices are usually written.
 */
export function formatPaise(paise: number): string {
  return paise % 100 === 0 ? wholeRupees.format(paise / 100) : rupees.format(paise / 100)
}

const dateTime = new Intl.DateTimeFormat('en-IN', {
  weekday: 'short',
  day: 'numeric',
  month: 'short',
  year: 'numeric',
  hour: 'numeric',
  minute: '2-digit',
})

/** "Sat, 20 Dec 2026, 7:30 pm" in the visitor's time zone. */
export function formatDateTime(iso: string): string {
  return dateTime.format(new Date(iso))
}

const time = new Intl.DateTimeFormat('en-IN', {
  hour: 'numeric',
  minute: '2-digit',
  second: '2-digit',
})

/** "7:30:05 pm" in the visitor's time zone. */
export function formatTime(iso: string): string {
  return time.format(new Date(iso))
}

const count = new Intl.NumberFormat('en-IN')

/** 20000 → "20,000". */
export function formatCount(n: number): string {
  return count.format(n)
}

/** "music" → "Music". */
export function capitalize(word: string): string {
  return word.charAt(0).toUpperCase() + word.slice(1)
}
