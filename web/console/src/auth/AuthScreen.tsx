import { useEffect, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { ArrowLeft, ArrowRight, Eye, EyeOff, KeyRound, MailCheck, ShieldCheck } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useAuth } from './context'
import { LanguageSelector } from '../LanguageSelector'
import { ThemeToggle } from '../theme/ThemeProvider'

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
  const title = view === 'register'
    ? t('auth.registerTitle')
    : view === 'forgot'
      ? t('auth.forgotTitle')
      : view === 'reset'
        ? t('auth.resetTitle')
        : t('auth.loginTitle')

  return (
    <main className="auth-layout">
      <section className="auth-story" aria-label={t('auth.storyLabel')}>
        <a className="auth-brand" href="/" aria-label="Flowstate">
          <span className="brand-mark"><span /><span /><span /><span /></span>
          <span className="brand-copy"><strong>Flowstate</strong><small>{t('app.brandSubtitle')}</small></span>
        </a>
        <div className="auth-story-copy">
          <span className="auth-kicker"><ShieldCheck aria-hidden="true" />{t('auth.storyKicker')}</span>
          <h1>{t('auth.storyTitle')}</h1>
          <p>{t('auth.storyDescription')}</p>
        </div>
        <div className="auth-story-footer">
          <div><strong>{t('auth.storyMetricOne')}</strong><span>{t('auth.storyMetricOneLabel')}</span></div>
          <div><strong>{t('auth.storyMetricTwo')}</strong><span>{t('auth.storyMetricTwoLabel')}</span></div>
        </div>
      </section>

      <section className="auth-panel">
        <div className="auth-toolbar">
          <LanguageSelector />
          <ThemeToggle />
        </div>
        <div className="auth-form-wrap">
          <div className="auth-form-heading">
            <span className="auth-form-icon">{view === 'forgot' || view === 'reset' ? <KeyRound /> : <MailCheck />}</span>
            <span className="auth-eyebrow">{t('auth.eyebrow')}</span>
            <h2>{title}</h2>
            <p>{t(`auth.${view}Description`)}</p>
          </div>
          {errorMessage && <div className="auth-alert auth-alert-error" role="alert">{errorMessage}</div>}
          {successMessage && <div className="auth-alert auth-alert-success" role="status">{successMessage}</div>}

          <form className="auth-form" onSubmit={(event) => void submit(event)}>
            {view === 'register' && (
              <div className="auth-name-fields">
                <label className="auth-field">{t('auth.firstName')}
                  <input required autoComplete="given-name" maxLength={100} value={firstName} onChange={(event) => setFirstName(event.target.value)} />
                </label>
                <label className="auth-field">{t('auth.lastName')}
                  <input required autoComplete="family-name" maxLength={100} value={lastName} onChange={(event) => setLastName(event.target.value)} />
                </label>
              </div>
            )}
            {(view === 'login' || view === 'register' || view === 'forgot') && (
              <label className="auth-field">{t('auth.email')}
                <input required type="email" autoComplete="email" maxLength={254} value={email} onChange={(event) => setEmail(event.target.value)} />
              </label>
            )}
            {view === 'register' && (
              <label className="auth-field">{t('auth.confirmEmail')}
                <input required type="email" autoComplete="email" maxLength={254} value={emailConfirmation} onChange={(event) => setEmailConfirmation(event.target.value)} />
              </label>
            )}
            {(view === 'login' || view === 'register' || view === 'reset') && (
              <>
                <label className="auth-field">{t('auth.password')}
                  <span className="auth-password-wrap">
                    <input
                      required
                      type={showPassword ? 'text' : 'password'}
                      autoComplete={view === 'login' ? 'current-password' : 'new-password'}
                      minLength={view === 'login' ? undefined : 12}
                      maxLength={1024}
                      value={password}
                      onChange={(event) => setPassword(event.target.value)}
                    />
                    <button className="auth-password-toggle" type="button" onClick={() => setShowPassword((shown) => !shown)} aria-label={t(showPassword ? 'auth.hidePassword' : 'auth.showPassword')}>
                      {showPassword ? <EyeOff aria-hidden="true" /> : <Eye aria-hidden="true" />}
                    </button>
                  </span>
                </label>
                {(view === 'register' || view === 'reset') && (
                  <label className="auth-field">{t('auth.confirmPassword')}
                    <input
                      required
                      type={showPassword ? 'text' : 'password'}
                      autoComplete="new-password"
                      minLength={12}
                      maxLength={1024}
                      value={passwordConfirmation}
                      onChange={(event) => setPasswordConfirmation(event.target.value)}
                    />
                  </label>
                )}
              </>
            )}
            {view === 'login' && (
              <div className="auth-inline-links">
                <button type="button" onClick={() => changeView('forgot')}>{t('auth.forgotLink')}</button>
                <button type="button" onClick={() => void resendEmail()} disabled={submitting}>{t('auth.resendVerification')}</button>
              </div>
            )}
            <button className="button button-primary auth-submit" type="submit" disabled={submitting}>
              {submitting ? <><span className="button-spinner" />{t('auth.working')}</> : <>{t(`auth.submit.${view}`)}<ArrowRight aria-hidden="true" /></>}
            </button>
          </form>

          <div className="auth-switch">
            {view === 'login' ? (
              <span>{t('auth.noAccount')} <button type="button" onClick={() => changeView('register')}>{t('auth.createAccount')}</button></span>
            ) : (
              <button type="button" onClick={() => changeView('login')}><ArrowLeft aria-hidden="true" />{t('auth.backToLogin')}</button>
            )}
          </div>
        </div>
        <footer className="auth-footer">{t('app.footer')}</footer>
      </section>
    </main>
  )
}

function errorCode(cause: unknown) {
  return cause instanceof Error ? cause.message : 'request_failed'
}
