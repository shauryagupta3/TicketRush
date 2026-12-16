import { Link } from 'react-router'

import { buttonVariants } from '@/components/ui/button'

/** Shown for an unknown, draft or malformed event id. */
export function EventNotFound() {
  return (
    <section className="grid justify-items-start gap-3">
      <h1 className="text-xl font-semibold">Event not found</h1>
      <p className="text-muted-foreground text-sm">
        This event does not exist, or it is not published yet.
      </p>
      <Link to="/" className={buttonVariants({ variant: 'outline', size: 'sm' })}>
        Back to events
      </Link>
    </section>
  )
}
