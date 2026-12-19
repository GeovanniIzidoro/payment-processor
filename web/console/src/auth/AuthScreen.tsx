import { useEffect, useRef, useState } from 'react'
import type { FormEvent } from 'react'

import { useTranslation } from 'react-i18next'
import { useAuth } from './context'
import { AuthLayout } from './AuthLayout'
import { LoginForm } from './LoginForm'
import { RegisterForm } from './RegisterForm'
import { ForgotForm } from './ForgotForm'
import { ResetForm } from './ResetForm'

type AuthView = 'login' | 'register' | 'forgot' | 'reset'

function initialView(): AuthView {
  if (window.location.pathname === '/reset-password') return 'reset'
  return 'login'
}

export function AuthScreen() {
  const { t } = useTranslation()
  const { login, register, verifyEmail, resendVerification, requestPasswordReset, resetPassword } = useAuth()
  const [view, setView] = useState<AuthView>(initialView)
  const [firstName, setFirstName] = useState('')
  const [lastName, setLastName] = useState('')
  const [email, setEmail] = useState('')
  const [emailConfirmation, setEmailConfirmation] = useState('')
  const [password, setPassword] = useState('')
  const [passwordConfirmation, setPasswordConfirmation] = useState('')
  const [showPassword, setShowPassword] = useState(false)
  const [submitting, setSubmitting] = useState(() =>
    window.location.pathname === '/verify-email' && Boolean(new URLSearchParams(window.location.search).get('token')),
  )
  const [error, setError] = useState(() => {
    const token = new URLSearchParams(window.location.search).get('token')
    if (window.location.pathname === '/verify-email' && !token) return 'invalid_email_verification_token'
    if (window.location.pathname === '/reset-password' && !token) return 'invalid_password_reset_token'
    return ''
  })
  const [message, setMessage] = useState('')
  const resetToken = useRef(new URLSearchParams(window.location.search).get('token') || '')
  const verifiedToken = useRef(false)

  useEffect(() => {
    if (window.location.pathname !== '/verify-email' || verifiedToken.current) return
    verifiedToken.current = true
    const token = new URLSearchParams(window.location.search).get('token')
    if (!token) return
    void verifyEmail(token).then(() => {
      setMessage('email_verified')
    }).catch((cause: unknown) => {
      setError(errorCode(cause))
    }).finally(() => {
      setSubmitting(false)
      window.history.replaceState(null, '', '/')
    })
  }, [verifyEmail])

  function changeView(nextView: AuthView) {
    setView(nextView)
    setError('')
    setMessage('')
    setPassword('')
    setPasswordConfirmation('')
    if (nextView !== 'reset' && window.location.pathname !== '/') {
      window.history.replaceState(null, '', '/')
    }
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setError('')
    setMessage('')
    setSubmitting(true)
    try {
      if (view === 'login') {
        await login(email.trim(), password)
        return
      }
      if (view === 'register') {
        if (email.trim().toLowerCase() !== emailConfirmation.trim().toLowerCase()) {
          setError('email_confirmation_mismatch')
          return
        }
        if (password !== passwordConfirmation) {
          setError('password_confirmation_mismatch')
          return
        }
        if (Array.from(password).length < 12) {
          setError('weak_password')
          return
        }
        await register({
          first_name: firstName.trim(),
          last_name: lastName.trim(),
          email: email.trim(),
          password,
        })
        setMessage('email_verification_sent')
        setView('login')
        setPassword('')
        setPasswordConfirmation('')
        return
      }
      if (view === 'forgot') {
        await requestPasswordReset(email.trim())
        setMessage('password_reset_if_account_exists')
        return
      }
      if (!resetToken.current) {
        setError('invalid_password_reset_token')
        return
      }
      if (password !== passwordConfirmation) {
        setError('password_confirmation_mismatch')
        return
      }
      if (Array.from(password).length < 12) {
        setError('weak_password')
        return
      }
      await resetPassword(resetToken.current, password)
      resetToken.current = ''
      setMessage('password_reset_complete')
      setView('login')
      setPassword('')
      setPasswordConfirmation('')
      window.history.replaceState(null, '', '/')
    } catch (cause) {
      setError(errorCode(cause))
    } finally {
      setSubmitting(false)
    }
  }

  async function resendEmail() {
    setError('')
    setMessage('')
    setSubmitting(true)
    try {
      await resendVerification(email.trim())
      setMessage('verification_email_if_needed')
    } catch (cause) {
      setError(errorCode(cause))
    } finally {
      setSubmitting(false)
    }
  }

  const errorMessage = error ? t(`auth.errors.${error}`, { defaultValue: t('errors.requestFailed') }) : ''
  const successMessage = message ? t(`auth.messages.${message}`, { defaultValue: message }) : ''

  return (
    <AuthLayout>
      {view === 'login' ? (
        <LoginForm
          email={email}
          password={password}
          showPassword={showPassword}
          submitting={submitting}
          error={errorMessage || error}
          onEmailChange={setEmail}
          onPasswordChange={setPassword}
          onTogglePassword={() => setShowPassword((shown) => !shown)}
          onSubmit={submit}
          onForgot={() => changeView('forgot')}
          onCreateAccount={() => changeView('register')}
        />
      ) : view === 'register' ? (
        <RegisterForm
          firstName={firstName}
          lastName={lastName}
          email={email}
          emailConfirmation={emailConfirmation}
          password={password}
          passwordConfirmation={passwordConfirmation}
          showPassword={showPassword}
          submitting={submitting}
          error={errorMessage || error}
          onFirstNameChange={setFirstName}
          onLastNameChange={setLastName}
          onEmailChange={setEmail}
          onEmailConfirmationChange={setEmailConfirmation}
          onPasswordChange={setPassword}
          onPasswordConfirmationChange={setPasswordConfirmation}
          onTogglePassword={() => setShowPassword((shown) => !shown)}
          onSubmit={submit}
          onBackToLogin={() => changeView('login')}
        />
      ) : view === 'forgot' ? (
        <ForgotForm
          email={email}
          submitting={submitting}
          error={errorMessage || error}
          message={successMessage}
          onEmailChange={setEmail}
          onSubmit={submit}
          onResend={resendEmail}
          onBackToLogin={() => changeView('login')}
        />
      ) : (
        <ResetForm
          password={password}
          passwordConfirmation={passwordConfirmation}
          showPassword={showPassword}
          submitting={submitting}
          error={errorMessage || error}
          message={successMessage}
          onPasswordChange={setPassword}
          onPasswordConfirmationChange={setPasswordConfirmation}
          onTogglePassword={() => setShowPassword((shown) => !shown)}
          onSubmit={submit}
          onBackToLogin={() => changeView('login')}
        />
      )}
    </AuthLayout>
  )
}

function errorCode(cause: unknown) {
  return cause instanceof Error ? cause.message : 'request_failed'
}
