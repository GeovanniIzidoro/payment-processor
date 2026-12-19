import { useTranslation } from 'react-i18next'
import { ArrowLeft } from 'lucide-react'

type ForgotFormProps = {
  email: string
  submitting: boolean
  error: string
  message: string
  onEmailChange: (value: string) => void
  onSubmit: (event: React.FormEvent<HTMLFormElement>) => void
  onResend: () => void
  onBackToLogin: () => void
}

export function ForgotForm({
  email,
  submitting,
  error,
  message,
  onEmailChange,
  onSubmit,
  onResend,
  onBackToLogin,
}: ForgotFormProps) {
  const { t } = useTranslation()

  return (
    <section className="auth-view">
      <h2 className="auth-view-title">{t('auth.forgotTitle')}</h2>
      <p className="auth-view-description">{t('auth.forgotDescription')}</p>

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
        <label className="auth-field">
          {t('auth.email')}
          <input required type="email" autoComplete="email" maxLength={254} value={email} onChange={(event) => onEmailChange(event.target.value)} />
        </label>

        <button className="button button-primary auth-submit" type="submit" disabled={submitting}>
          {submitting ? <><span className="button-spinner" />{t('auth.working')}</> : <>{t('auth.submit.forgot')}</>}
        </button>
      </form>

      <div className="auth-switch">
        <button type="button" onClick={onBackToLogin}><ArrowLeft aria-hidden="true" />{t('auth.backToLogin')}</button>
      </div>

      {message && (
        <div className="auth-resend">
          <button type="button" onClick={onResend} disabled={submitting}>
            {t('auth.resendVerification')}
          </button>
        </div>
      )}
    </section>
  )
}
