import { useMutation } from '@tanstack/react-query'
import { type FormEvent, useState } from 'react'
import { Link, Navigate, useNavigate, useSearchParams } from 'react-router'

import { login, safeNext } from '@/auth/actions'
import { authErrorMessage, authFieldErrors } from '@/auth/messages'
import { useAuthStore } from '@/auth/store'
import { FormField } from '@/components/FormField'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'

export function LoginPage() {
  const [searchParams] = useSearchParams()
  const next = safeNext(searchParams.get('next'))
  const navigate = useNavigate()
  const status = useAuthStore((s) => s.status)
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')

  const mutation = useMutation({
    mutationFn: () => login(email, password),
    onSuccess: () => void navigate(next, { replace: true }),
  })

  if (status === 'authenticated' && !mutation.isSuccess) {
    return <Navigate to={next} replace />
  }

  function onSubmit(e: FormEvent) {
    e.preventDefault()
    mutation.mutate()
  }

  const fields = authFieldErrors(mutation.error)

  return (
    <Card className="mx-auto w-full max-w-sm">
      <CardHeader>
        <CardTitle>
          <h1>Log in</h1>
        </CardTitle>
        <CardDescription>Welcome back.</CardDescription>
      </CardHeader>
      <form onSubmit={onSubmit} noValidate>
        <CardContent className="grid gap-4">
          {mutation.isError && (
            <Alert variant="destructive">
              <AlertDescription>{authErrorMessage(mutation.error)}</AlertDescription>
            </Alert>
          )}
          <FormField
            id="email"
            label="Email"
            type="email"
            autoComplete="email"
            required
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            error={fields['email']}
          />
          <FormField
            id="password"
            label="Password"
            type="password"
            autoComplete="current-password"
            required
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            error={fields['password']}
          />
        </CardContent>
        <CardFooter className="mt-4 flex flex-col items-stretch gap-3">
          <Button type="submit" disabled={mutation.isPending || !email || !password}>
            {mutation.isPending ? 'Logging in…' : 'Log in'}
          </Button>
          <p className="text-muted-foreground text-center text-sm">
            No account?{' '}
            <Link to={`/register?next=${encodeURIComponent(next)}`} className="underline">
              Sign up
            </Link>
          </p>
        </CardFooter>
      </form>
    </Card>
  )
}
