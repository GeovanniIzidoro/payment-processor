import { useTranslation } from 'react-i18next'
import { ArrowLeft, Eye, EyeOff } from 'lucide-react'

type ResetFormProps = {
  password: string
  passwordConfirmation: string
  showPassword: boolean
  submitting: boolean
  error: string
  message: string
  onPasswordChange: (value: string) => void
  onPasswordConfirmationChange: (value: string) => void
  onTogglePassword: () => void
  onSubmit: (event: React.FormEvent<HTMLFormElement>) => void
  onBackToLogin: () => void
}

export function ResetForm({
  password,
  passwordConfirmation,
  showPassword,
  submitting,
  error,
  message,
  onPasswordChange,
  onPasswordConfirmationChange,
  onTogglePassword,
  onSubmit,
  onBackToLogin,
}: ResetFormProps) {
  const { t } = useTranslation()

  return (
    <section className="auth-view">
      <h2 className="auth-view-title">{t('auth.resetTitle')}</h2>
      <p className="auth-view-description">{t('auth.resetDescription')}</p>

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
          {t('auth.password')}
          <span className="auth-password-wrap">
            <input
              required
              type={showPassword ? 'text' : 'password'}
              autoComplete="new-password"
              minLength={12}
              maxLength={1024}
              value={password}
              onChange={(event) => onPasswordChange(event.target.value)}
            />
            <button className="auth-password-toggle" type="button" onClick={onTogglePassword} aria-label={showPassword ? t('auth.hidePassword') : t('auth.showPassword')}>
              {showPassword ? <EyeOff aria-hidden="true" /> : <Eye aria-hidden="true" />}
            </button>
          </span>
        </label>

        <label className="auth-field">
          {t('auth.confirmPassword')}
          <input required type={showPassword ? 'text' : 'password'} autoComplete="new-password" minLength={12} maxLength={1024} value={passwordConfirmation} onChange={(event) => onPasswordConfirmationChange(event.target.value)} />
        </label>

        <button className="button button-primary auth-submit" type="submit" disabled={submitting}>
          {submitting ? <><span className="button-spinner" />{t('auth.working')}</> : <>{t('auth.submit.reset')}</>}
        </button>
      </form>

      <div className="auth-switch">
        <button type="button" onClick={onBackToLogin}><ArrowLeft aria-hidden="true" />{t('auth.backToLogin')}</button>
      </div>
    </section>
  )
}
