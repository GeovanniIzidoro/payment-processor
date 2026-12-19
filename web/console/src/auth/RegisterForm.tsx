import { useTranslation } from 'react-i18next'
import { ArrowLeft, ArrowRight, Eye, EyeOff } from 'lucide-react'

type RegisterFormProps = {
  firstName: string
  lastName: string
  email: string
  emailConfirmation: string
  password: string
  passwordConfirmation: string
  showPassword: boolean
  submitting: boolean
  error: string
  onFirstNameChange: (value: string) => void
  onLastNameChange: (value: string) => void
  onEmailChange: (value: string) => void
  onEmailConfirmationChange: (value: string) => void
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
  emailConfirmation,
  password,
  passwordConfirmation,
  showPassword,
  submitting,
  error,
  onFirstNameChange,
  onLastNameChange,
  onEmailChange,
  onEmailConfirmationChange,
  onPasswordChange,
  onPasswordConfirmationChange,
  onTogglePassword,
  onSubmit,
  onBackToLogin,
}: RegisterFormProps) {
  const { t } = useTranslation()

  return (
    <section className="auth-view">
      <h2 className="auth-view-title">{t('auth.registerTitle')}</h2>
      <p className="auth-view-description">{t('auth.registerDescription')}</p>

      {error && (
        <div className="auth-alert auth-alert-error" role="alert">
          {error}
        </div>
      )}

      <form className="auth-form" onSubmit={onSubmit}>
        <div className="auth-name-fields">
          <label className="auth-field">
            {t('auth.firstName')}
            <input required autoComplete="given-name" maxLength={100} value={firstName} onChange={(event) => onFirstNameChange(event.target.value)} />
          </label>
          <label className="auth-field">
            {t('auth.lastName')}
            <input required autoComplete="family-name" maxLength={100} value={lastName} onChange={(event) => onLastNameChange(event.target.value)} />
          </label>
        </div>

        <label className="auth-field">
          {t('auth.email')}
          <input required type="email" autoComplete="email" maxLength={254} value={email} onChange={(event) => onEmailChange(event.target.value)} />
        </label>

        <label className="auth-field">
          {t('auth.confirmEmail')}
          <input required type="email" autoComplete="email" maxLength={254} value={emailConfirmation} onChange={(event) => onEmailConfirmationChange(event.target.value)} />
        </label>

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
          {submitting ? <><span className="button-spinner" />{t('auth.working')}</> : <>{t('auth.submit.register')}<ArrowRight aria-hidden="true" /></>}
        </button>
      </form>

      <div className="auth-switch">
        <button type="button" onClick={onBackToLogin}><ArrowLeft aria-hidden="true" />{t('auth.backToLogin')}</button>
      </div>
    </section>
  )
}
