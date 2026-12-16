import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { loadErrorMessage } from '@/lib/loadError'

interface QueryErrorProps {
  title: string
  error: unknown
  onRetry?: () => void
}

/** A failed load, explained by error code, with a "Try again" button. */
export function QueryError({ title, error, onRetry }: QueryErrorProps) {
  return (
    <Alert variant="destructive">
      <AlertTitle>{title}</AlertTitle>
      <AlertDescription>
        <p>{loadErrorMessage(error)}</p>
        {onRetry && (
          <Button variant="outline" size="sm" className="mt-2" onClick={onRetry}>
            Try again
          </Button>
        )}
      </AlertDescription>
    </Alert>
  )
}
