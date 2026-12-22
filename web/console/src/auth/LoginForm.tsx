import { useTranslation } from 'react-i18next'
import { Eye, EyeOff, Lock, Mail } from 'lucide-react'

type LoginFormProps = {
  email: string
  password: string
  showPassword: boolean
  submitting: boolean
  error: string
  successMessage?: string
  showResendAction?: boolean
  onEmailChange: (value: string) => void
  onPasswordChange: (value: string) => void
  onTogglePassword: () => void
  onSubmit: (event: React.FormEvent<HTMLFormElement>) => void
  onResend: () => void
  onForgot: () => void
  onCreateAccount: () => void
}

export function LoginForm({
  email,
  password,
  showPassword,
  submitting,
  error,
  successMessage,
  showResendAction = false,
  onEmailChange,
  onPasswordChange,
  onTogglePassword,
  onSubmit,
  onResend,
  onForgot,
  onCreateAccount,
}: LoginFormProps) {
  const { t } = useTranslation()

  return (
    <section className="auth-card">
      <div className="auth-card-header">
        <h2 className="auth-view-title">{t('auth.loginTitle')}</h2>
        <p className="auth-view-description">{t('auth.loginDescription')}</p>
      </div>

      {error && (
        <div className="auth-alert auth-alert-error" role="alert">
          <div>{error}</div>
          {showResendAction && (
            <button
              type="button"
              className="auth-alert-action"
              onClick={onResend}
              disabled={submitting}
            >
              {t('auth.resendNow')}
            </button>
          )}
        </div>
      )}
      {successMessage && (
        <div className="auth-alert auth-alert-success" role="status">
          <div>{successMessage}</div>
        </div>
      )}

      <form className="auth-form" onSubmit={onSubmit}>
        <div className="auth-field">
          <label className="auth-label" htmlFor="login-email">{t('auth.email')}</label>
          <div className="auth-input-wrap">
            <Mail className="auth-input-icon" aria-hidden="true" />
            <input
              id="login-email"
              required
              type="email"
              autoComplete="email"
              maxLength={254}
              value={email}
              onChange={(event) => onEmailChange(event.target.value)}
              placeholder={t('auth.emailPlaceholder')}
            />
          </div>
        </div>

        <div className="auth-field">
          <label className="auth-label" htmlFor="login-password">{t('auth.password')}</label>
          <div className="auth-input-wrap">
            <Lock className="auth-input-icon" aria-hidden="true" />
            <input
              id="login-password"
              required
              type={showPassword ? 'text' : 'password'}
              autoComplete="current-password"
              maxLength={1024}
              minLength={12}
              value={password}
              onChange={(event) => onPasswordChange(event.target.value)}
              placeholder="••••••••••••"
            />
            <button
              type="button"
              className="auth-password-toggle"
              onClick={onTogglePassword}
              aria-label={showPassword ? t('auth.hidePassword') : t('auth.showPassword')}
            >
              {showPassword ? <EyeOff aria-hidden="true" /> : <Eye aria-hidden="true" />}
            </button>
          </div>
          <div className="auth-field-actions">
            <button type="button" className="auth-inline-link" onClick={onForgot}>
              {t('auth.forgotLink')}
            </button>
          </div>
        </div>

        <button className="button button-primary auth-submit" type="submit" disabled={submitting}>
          {submitting ? <><span className="button-spinner" /> {t('auth.working')}</> : t('auth.submit.login')}
        </button>
      </form>

      <p className="auth-switch">
        {t('auth.noAccount')}
        <button type="button" onClick={onCreateAccount}>
          {t('auth.createAccount')}
        </button>
      </p>
    </section>
  )
}
