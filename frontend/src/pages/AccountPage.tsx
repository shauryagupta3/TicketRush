import { useQuery } from '@tanstack/react-query'

import { fetchMe } from '@/auth/actions'
import { authErrorMessage } from '@/auth/messages'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'

/** The logged-in user's account, loaded from GET /me. Behind RequireAuth. */
export function AccountPage() {
  const me = useQuery({ queryKey: ['me'], queryFn: fetchMe })

  return (
    <Card className="max-w-md">
      <CardHeader>
        <CardTitle>
          <h1>Your account</h1>
        </CardTitle>
      </CardHeader>
      <CardContent>
        {me.isPending && <p className="text-muted-foreground text-sm">Loading…</p>}
        {me.isError && (
          <Alert variant="destructive">
            <AlertDescription>{authErrorMessage(me.error)}</AlertDescription>
          </Alert>
        )}
        {me.data && (
          <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
            <dt className="text-muted-foreground">Email</dt>
            <dd>{me.data.email}</dd>
            <dt className="text-muted-foreground">Role</dt>
            <dd className="capitalize">{me.data.role}</dd>
            <dt className="text-muted-foreground">Member since</dt>
            <dd>{new Date(me.data.created_at).toLocaleDateString()}</dd>
          </dl>
        )}
      </CardContent>
    </Card>
  )
}
