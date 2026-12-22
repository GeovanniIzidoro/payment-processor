import { useTranslation } from 'react-i18next'
import { ArrowLeft, Mail } from 'lucide-react'

type ForgotFormProps = {
  email: string
  submitting: boolean
  error: string
  message: string
  onEmailChange: (value: string) => void
  onSubmit: (event: React.FormEvent<HTMLFormElement>) => void
  onBackToLogin: () => void
}

export function ForgotForm({
  email,
  submitting,
  error,
  message,
  onEmailChange,
  onSubmit,
  onBackToLogin,
}: ForgotFormProps) {
  const { t } = useTranslation()

  return (
    <section className="auth-card">
      <div className="auth-card-header">
        <h2 className="auth-view-title">{t('auth.forgotTitle')}</h2>
        <p className="auth-view-description">{t('auth.forgotDescription')}</p>
      </div>

      {error && (
        <div className="auth-alert auth-alert-error" role="alert">
          {error}
        </div>
      )}
      {message && (
        <div className="auth-alert auth-alert-success" role="status">
          {message}
        </div>
      )}

      <form className="auth-form" onSubmit={onSubmit}>
        <div className="auth-field">
          <label className="auth-label" htmlFor="forgot-email">{t('auth.email')}</label>
          <div className="auth-input-wrap">
            <Mail className="auth-input-icon" aria-hidden="true" />
            <input
              id="forgot-email"
              required
              type="email"
              autoComplete="email"
              maxLength={254}
              placeholder={t('auth.emailPlaceholder')}
              value={email}
              onChange={(event) => onEmailChange(event.target.value)}
            />
          </div>
        </div>

        <button className="button button-primary auth-submit" type="submit" disabled={submitting}>
          {submitting ? <><span className="button-spinner" /> {t('auth.working')}</> : t('auth.submit.forgot')}
        </button>
      </form>

      <div className="auth-switch">
        <button type="button" onClick={onBackToLogin}><ArrowLeft aria-hidden="true" />{t('auth.backToLogin')}</button>
      </div>
    </section>
  )
}
