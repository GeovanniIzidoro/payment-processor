import { useTranslation } from 'react-i18next'
import { ArrowLeft, ArrowRight, Eye, EyeOff } from 'lucide-react'

type RegisterFormProps = {
  firstName: string
  lastName: string
  email: string
  password: string
  passwordConfirmation: string
  showPassword: boolean
  submitting: boolean
  error: string
  onFirstNameChange: (value: string) => void
  onLastNameChange: (value: string) => void
  onEmailChange: (value: string) => void
  onPasswordChange: (value: string) => void
  onPasswordConfirmationChange: (value: string) => void
  onTogglePassword: () => void
  onSubmit: (event: React.FormEvent<HTMLFormElement>) => void
  onBackToLogin: () => void
}

export function RegisterForm({
  firstName,
  lastName,
  email,
  password,
  passwordConfirmation,
  showPassword,
  submitting,
  error,
  onFirstNameChange,
  onLastNameChange,
  onEmailChange,
  onPasswordChange,
  onPasswordConfirmationChange,
  onTogglePassword,
  onSubmit,
  onBackToLogin,
}: RegisterFormProps) {
  const { t } = useTranslation()
  const passwordLength = Array.from(password).length
  const passwordReady = passwordLength >= 12

  return (
    <section className="auth-card">
      <div className="auth-card-header">
        <h2 className="auth-view-title">{t('auth.registerTitle')}</h2>
        <p className="auth-view-description">{t('auth.registerDescription')}</p>
      </div>

      {error && (
        <div className="auth-alert auth-alert-error" role="alert">
          {error}
        </div>
      )}

      <form className="auth-form" onSubmit={onSubmit}>
        <div className="auth-name-fields">
          <label className="auth-field">
            <span>{t('auth.firstName')}</span>
            <input
              required
              autoComplete="given-name"
              maxLength={100}
              value={firstName}
              onChange={(event) => onFirstNameChange(event.target.value)}
            />
          </label>
          <label className="auth-field">
            <span>{t('auth.lastName')}</span>
            <input
              required
              autoComplete="family-name"
              maxLength={100}
              value={lastName}
              onChange={(event) => onLastNameChange(event.target.value)}
            />
          </label>
        </div>

        <label className="auth-field">
          <span>{t('auth.email')}</span>
          <input
            required
            type="email"
            autoComplete="email"
            maxLength={254}
            placeholder={t('auth.emailPlaceholder')}
            value={email}
            onChange={(event) => onEmailChange(event.target.value)}
          />
        </label>

        <label className="auth-field">
          <span>{t('auth.password')}</span>
          <span className="auth-password-wrap">
            <input
              required
              type={showPassword ? 'text' : 'password'}
              autoComplete="new-password"
              minLength={12}
              maxLength={1024}
              placeholder="••••••••••••"
              aria-describedby="register-password-hint"
              value={password}
              onChange={(event) => onPasswordChange(event.target.value)}
            />
            <button
              className="auth-password-toggle"
              type="button"
              onClick={onTogglePassword}
              aria-label={showPassword ? t('auth.hidePassword') : t('auth.showPassword')}
            >
              {showPassword ? <EyeOff aria-hidden="true" /> : <Eye aria-hidden="true" />}
            </button>
          </span>
          <small id="register-password-hint" className={`auth-hint ${passwordReady ? 'ready' : ''}`}>
            {passwordReady ? t('auth.passwordReady') : t('auth.passwordHint', { count: passwordLength })}
          </small>
        </label>

        <label className="auth-field">
          <span>{t('auth.confirmPassword')}</span>
          <input
            required
            type={showPassword ? 'text' : 'password'}
            autoComplete="new-password"
            minLength={12}
            maxLength={1024}
            placeholder="••••••••••••"
            value={passwordConfirmation}
            onChange={(event) => onPasswordConfirmationChange(event.target.value)}
          />
        </label>

        <button className="button button-primary auth-submit" type="submit" disabled={submitting}>
          {submitting ? <><span className="button-spinner" /> {t('auth.working')}</> : <>{t('auth.submit.register')}<ArrowRight aria-hidden="true" /></>}
        </button>
      </form>

      <div className="auth-switch">
        <button type="button" onClick={onBackToLogin}><ArrowLeft aria-hidden="true" />{t('auth.backToLogin')}</button>
      </div>
    </section>
  )
}
