import { Search } from 'lucide-react'
import { type FormEvent, useId, useState } from 'react'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { capitalize } from '@/lib/format'

import { EVENT_CATEGORIES, type EventFilters, hasFilters, NO_FILTERS } from './filters'

interface EventFilterFormProps {
  /** The filters in the address bar; the form starts from them. */
  filters: EventFilters
  onApply: (filters: EventFilters) => void
}

/** Native select styled like the shadcn input; works everywhere, also in tests. */
const selectClass =
  'h-8 w-full min-w-0 rounded-lg border border-input bg-transparent px-2 py-1 text-base outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 md:text-sm dark:bg-input/30'

/**
 * Search and filters for the event list. Text fields apply on submit (Enter
 * or the Search button), so typing does not send a request per keystroke;
 * the category and dates apply as soon as they change. The parent remounts
 * the form when the address changes (back button), so it always shows what
 * the list shows.
 */
export function EventFilterForm({ filters, onApply }: EventFilterFormProps) {
  const [draft, setDraft] = useState(filters)
  const id = useId()

  function apply(next: EventFilters) {
    setDraft(next)
    onApply(next)
  }

  function onSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    apply(draft)
  }

  const set = <K extends keyof EventFilters>(key: K, value: EventFilters[K]) =>
    setDraft((d) => ({ ...d, [key]: value }))

  return (
    <form
      role="search"
      aria-label="Find events"
      onSubmit={onSubmit}
      className="grid gap-3 sm:grid-cols-2 lg:grid-cols-[2fr_1fr_1fr_1fr_1fr_auto] lg:items-end"
    >
      <div className="grid gap-1.5 sm:col-span-2 lg:col-span-1">
        <Label htmlFor={`${id}-q`}>Search</Label>
        <Input
          id={`${id}-q`}
          type="search"
          placeholder="Artist, team, show…"
          maxLength={100}
          value={draft.q}
          onChange={(e) => set('q', e.target.value)}
        />
      </div>
      <div className="grid gap-1.5">
        <Label htmlFor={`${id}-city`}>City</Label>
        <Input
          id={`${id}-city`}
          placeholder="Any city"
          maxLength={100}
          value={draft.city}
          onChange={(e) => set('city', e.target.value)}
        />
      </div>
      <div className="grid gap-1.5">
        <Label htmlFor={`${id}-category`}>Category</Label>
        <select
          id={`${id}-category`}
          className={selectClass}
          value={draft.category}
          onChange={(e) =>
            apply({ ...draft, category: e.target.value as EventFilters['category'] })
          }
        >
          <option value="">All categories</option>
          {EVENT_CATEGORIES.map((category) => (
            <option key={category} value={category}>
              {capitalize(category)}
            </option>
          ))}
        </select>
      </div>
      <div className="grid gap-1.5">
        <Label htmlFor={`${id}-from`}>From</Label>
        <Input
          id={`${id}-from`}
          type="date"
          value={draft.from}
          max={draft.to || undefined}
          onChange={(e) => apply({ ...draft, from: e.target.value })}
        />
      </div>
      <div className="grid gap-1.5">
        <Label htmlFor={`${id}-to`}>To</Label>
        <Input
          id={`${id}-to`}
          type="date"
          value={draft.to}
          min={draft.from || undefined}
          onChange={(e) => apply({ ...draft, to: e.target.value })}
        />
      </div>
      <div className="flex gap-2 sm:col-span-2 lg:col-span-1">
        <Button type="submit" className="flex-1 lg:flex-none">
          <Search aria-hidden />
          Search
        </Button>
        {hasFilters(filters) && (
          <Button type="button" variant="ghost" onClick={() => apply(NO_FILTERS)}>
            Clear
          </Button>
        )}
      </div>
    </form>
  )
}
