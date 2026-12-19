import { useTranslation } from 'react-i18next'
import { Eye, EyeOff, Lock, Mail } from 'lucide-react'

type LoginFormProps = {
  email: string
  password: string
  showPassword: boolean
  submitting: boolean
  error: string
  onEmailChange: (value: string) => void
  onPasswordChange: (value: string) => void
  onTogglePassword: () => void
  onSubmit: (event: React.FormEvent<HTMLFormElement>) => void
  onForgot: () => void
  onCreateAccount: () => void
}

export function LoginForm({
  email,
  password,
  showPassword,
  submitting,
  error,
  onEmailChange,
  onPasswordChange,
  onTogglePassword,
  onSubmit,
  onForgot,
  onCreateAccount,
}: LoginFormProps) {
  const { t } = useTranslation()

  return (
    <section className="login-view">
      <article className="login-card">
        <div className="login-brand">
          <span className="brand-mark"><span /><span /><span /><span /></span>
          <div>
            <strong className="brand-name">Flowstate</strong>
            <span className="brand-sub">{t('app.brandSubtitle')}</span>
          </div>
        </div>

        <h2 className="login-title">{t('auth.loginTitle')}</h2>
        <p className="login-description">{t('auth.loginDescription')}</p>

        {error && (
          <div className="login-alert login-alert-error" role="alert">
            {error}
          </div>
        )}

        <form className="login-form" onSubmit={onSubmit}>
          <div className="login-field">
            <label className="login-label">{t('auth.email')}</label>
            <div className="login-input-wrap">
              <Mail className="login-input-icon" aria-hidden="true" />
              <input
                required
                type="email"
                autoComplete="email"
                maxLength={254}
                value={email}
                onChange={(event) => onEmailChange(event.target.value)}
              />
            </div>
          </div>

          <div className="login-field">
            <label className="login-label">{t('auth.password')}</label>
            <div className="login-input-wrap">
              <Lock className="login-input-icon" aria-hidden="true" />
              <input
                required
                type={showPassword ? 'text' : 'password'}
                autoComplete="current-password"
                maxLength={1024}
                minLength={12}
                value={password}
                onChange={(event) => onPasswordChange(event.target.value)}
              />
              <button
                type="button"
                className="login-password-toggle"
                onClick={onTogglePassword}
                aria-label={showPassword ? t('auth.hidePassword') : t('auth.showPassword')}
              >
                {showPassword ? <EyeOff className="login-toggle-icon" aria-hidden="true" /> : <Eye className="login-toggle-icon" aria-hidden="true" />}
              </button>
            </div>
          </div>

          <div className="login-actions">
            <button type="button" className="login-forgot-link" onClick={onForgot}>
              {t('auth.forgotLink')}
            </button>
          </div>

          <button className="button button-primary login-submit" type="submit" disabled={submitting}>
            {submitting ? <span className="button-spinner" /> : ''}
            {t('auth.submit.login')}
          </button>
        </form>

        <p className="login-footer">
          {t('auth.noAccount')} <button type="button" className="login-register-link" onClick={onCreateAccount}>
            {t('auth.createAccount')}
          </button>
        </p>
      </article>
    </section>
  )
}
