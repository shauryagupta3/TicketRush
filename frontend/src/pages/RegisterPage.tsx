import { useMutation } from '@tanstack/react-query'
import { type FormEvent, useState } from 'react'
import { Link, Navigate, useNavigate, useSearchParams } from 'react-router'

import { register, safeNext } from '@/auth/actions'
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

/** Must match RegisterRequest.password in backend/api/openapi.yaml. */
const MIN_PASSWORD = 10

export function RegisterPage() {
  const [searchParams] = useSearchParams()
  const next = safeNext(searchParams.get('next'))
  const navigate = useNavigate()
  const status = useAuthStore((s) => s.status)
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')

  const mutation = useMutation({
    mutationFn: () => register(email, password),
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
  const tooShort = password.length > 0 && password.length < MIN_PASSWORD

  return (
    <Card className="mx-auto w-full max-w-sm">
      <CardHeader>
        <CardTitle>
          <h1>Create an account</h1>
        </CardTitle>
        <CardDescription>Book seats in a few clicks.</CardDescription>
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
            autoComplete="new-password"
            required
            minLength={MIN_PASSWORD}
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            hint={`At least ${MIN_PASSWORD} characters. A short sentence works well.`}
            error={
              fields['password'] ??
              (tooShort ? `Use at least ${MIN_PASSWORD} characters.` : undefined)
            }
          />
        </CardContent>
        <CardFooter className="mt-4 flex flex-col items-stretch gap-3">
          <Button
            type="submit"
            disabled={mutation.isPending || !email || password.length < MIN_PASSWORD}
          >
            {mutation.isPending ? 'Creating account…' : 'Create account'}
          </Button>
          <p className="text-muted-foreground text-center text-sm">
            Already have an account?{' '}
            <Link to={`/login?next=${encodeURIComponent(next)}`} className="underline">
              Log in
            </Link>
          </p>
        </CardFooter>
      </form>
    </Card>
  )
}
