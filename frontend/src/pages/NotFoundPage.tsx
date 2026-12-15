import { Link } from 'react-router'

import { buttonVariants } from '@/components/ui/button'

export function NotFoundPage() {
  return (
    <section className="grid justify-items-start gap-3">
      <h1 className="text-xl font-semibold">Page not found</h1>
      <p className="text-muted-foreground text-sm">There is nothing at this address.</p>
      <Link to="/" className={buttonVariants({ variant: 'outline', size: 'sm' })}>
        Back to events
      </Link>
    </section>
  )
}
