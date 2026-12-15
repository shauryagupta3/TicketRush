import { screen, waitFor } from '@testing-library/react'
import { http, HttpResponse } from 'msw'
import { describe, expect, it } from 'vitest'

import { useAuthStore } from '@/auth/store'
import { renderApp } from '@/test/render'
import { apiError, apiURL, server, sessionWith, testUser } from '@/test/server'

describe('LoginPage', () => {
  it('logs in and goes to the page that asked for it', async () => {
    server.use(
      http.post(apiURL('/auth/login'), async ({ request }) => {
        expect(await request.json()).toEqual({
          email: 'ana@example.com',
          password: 'correct horse battery',
        })
        return HttpResponse.json(sessionWith('token-1'))
      }),
      http.get(apiURL('/me'), () => HttpResponse.json(testUser)),
    )
    const { user, router } = renderApp('/login?next=%2Faccount')

    await user.type(screen.getByLabelText('Email'), 'ana@example.com')
    await user.type(screen.getByLabelText('Password'), 'correct horse battery')
    await user.click(screen.getByRole('button', { name: 'Log in' }))

    expect(await screen.findByRole('heading', { name: 'Your account' })).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/account')
    expect(screen.getByRole('link', { name: 'ana@example.com' })).toBeInTheDocument()
  })

  it('shows one message for a wrong email or password', async () => {
    server.use(http.post(apiURL('/auth/login'), () => apiError(401, 'INVALID_CREDENTIALS')))
    const { user } = renderApp('/login')

    await user.type(screen.getByLabelText('Email'), 'ana@example.com')
    await user.type(screen.getByLabelText('Password'), 'wrong')
    await user.click(screen.getByRole('button', { name: 'Log in' }))

    expect(await screen.findByText('The email or password is not correct.')).toBeInTheDocument()
    expect(useAuthStore.getState().status).toBe('anonymous')
  })

  it('says how long a locked account must wait', async () => {
    server.use(
      http.post(apiURL('/auth/login'), () =>
        HttpResponse.json(
          { error: { code: 'ACCOUNT_LOCKED', message: 'Locked.' } },
          { status: 403, headers: { 'Retry-After': '840' } },
        ),
      ),
    )
    const { user } = renderApp('/login')

    await user.type(screen.getByLabelText('Email'), 'ana@example.com')
    await user.type(screen.getByLabelText('Password'), 'whatever')
    await user.click(screen.getByRole('button', { name: 'Log in' }))

    expect(
      await screen.findByText('Too many failed attempts. Try again in 14 minutes.'),
    ).toBeInTheDocument()
  })

  it('ignores a next parameter that points to another site', async () => {
    server.use(http.post(apiURL('/auth/login'), () => HttpResponse.json(sessionWith('token-1'))))
    const { user, router } = renderApp('/login?next=%2F%2Fevil.example')

    await user.type(screen.getByLabelText('Email'), 'ana@example.com')
    await user.type(screen.getByLabelText('Password'), 'correct horse battery')
    await user.click(screen.getByRole('button', { name: 'Log in' }))

    await waitFor(() => expect(router.state.location.pathname).toBe('/'))
  })

  it('sends a logged-in user straight on', async () => {
    const { router } = renderApp('/login?next=%2Faccount', { auth: 'authenticated' })
    server.use(http.get(apiURL('/me'), () => HttpResponse.json(testUser)))
    await waitFor(() => expect(router.state.location.pathname).toBe('/account'))
  })
})

describe('RegisterPage', () => {
  it('creates the account and logs in', async () => {
    server.use(
      http.post(apiURL('/auth/register'), () =>
        HttpResponse.json(sessionWith('token-1'), { status: 201 }),
      ),
    )
    const { user, router } = renderApp('/register')

    await user.type(screen.getByLabelText('Email'), 'ana@example.com')
    await user.type(screen.getByLabelText('Password'), 'correct horse battery')
    await user.click(screen.getByRole('button', { name: 'Create account' }))

    await waitFor(() => expect(router.state.location.pathname).toBe('/'))
    expect(useAuthStore.getState().status).toBe('authenticated')
  })

  it('keeps the button disabled until the password is long enough', async () => {
    const { user } = renderApp('/register')

    await user.type(screen.getByLabelText('Email'), 'ana@example.com')
    await user.type(screen.getByLabelText('Password'), 'short')

    expect(screen.getByRole('button', { name: 'Create account' })).toBeDisabled()
    expect(screen.getByText('Use at least 10 characters.')).toBeInTheDocument()
  })

  it('shows a taken email on the email field', async () => {
    server.use(http.post(apiURL('/auth/register'), () => apiError(409, 'EMAIL_TAKEN')))
    const { user } = renderApp('/register')

    await user.type(screen.getByLabelText('Email'), 'ana@example.com')
    await user.type(screen.getByLabelText('Password'), 'correct horse battery')
    await user.click(screen.getByRole('button', { name: 'Create account' }))

    const email = screen.getByLabelText('Email')
    await waitFor(() => expect(email).toHaveAttribute('aria-invalid', 'true'))
    expect(email).toHaveAccessibleDescription('An account with this email already exists.')
  })

  it('shows server-side field errors next to the fields', async () => {
    server.use(
      http.post(apiURL('/auth/register'), () =>
        apiError(400, 'VALIDATION_FAILED', 'Invalid.', {
          fields: { email: 'string doesn\'t match the format "email"' },
        }),
      ),
    )
    const { user } = renderApp('/register')

    await user.type(screen.getByLabelText('Email'), 'not-an-email')
    await user.type(screen.getByLabelText('Password'), 'correct horse battery')
    await user.click(screen.getByRole('button', { name: 'Create account' }))

    expect(await screen.findByText('Please correct the highlighted fields.')).toBeInTheDocument()
    expect(screen.getByLabelText('Email')).toHaveAttribute('aria-invalid', 'true')
  })
})

describe('protected pages', () => {
  it('sends anonymous visitors to the login page and back afterwards', async () => {
    const { router } = renderApp('/account?tab=profile')
    await waitFor(() => expect(router.state.location.pathname).toBe('/login'))
    expect(router.state.location.search).toBe('?next=%2Faccount%3Ftab%3Dprofile')
  })

  it('waits while the session is being checked', () => {
    renderApp('/account', { auth: 'unknown' })
    expect(screen.getByRole('status')).toHaveTextContent('Checking your session')
  })

  it('shows the account of a logged-in user', async () => {
    server.use(http.get(apiURL('/me'), () => HttpResponse.json(testUser)))
    renderApp('/account', { auth: 'authenticated' })
    expect(await screen.findByText('ana@example.com', { selector: 'dd' })).toBeInTheDocument()
  })
})

describe('AppShell', () => {
  it('logs out', async () => {
    let loggedOut = false
    server.use(
      http.post(apiURL('/auth/logout'), () => {
        loggedOut = true
        return new HttpResponse(null, { status: 204 })
      }),
    )
    const { user } = renderApp('/', { auth: 'authenticated' })

    await user.click(screen.getByRole('button', { name: 'Log out' }))

    expect(await screen.findByRole('link', { name: 'Log in' })).toBeInTheDocument()
    expect(loggedOut).toBe(true)
    expect(useAuthStore.getState().accessToken).toBeNull()
  })

  it('shows the API version on the home page', async () => {
    renderApp('/')
    expect(await screen.findByText('API dev (abc1234) running in development')).toBeInTheDocument()
  })

  it('shows a not-found page for unknown addresses', () => {
    renderApp('/nowhere')
    expect(screen.getByRole('heading', { name: 'Page not found' })).toBeInTheDocument()
  })
})
