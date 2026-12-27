import { useState } from 'react'
import type { FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { AuthLayout } from './AuthLayout'
import { acceptWorkspaceInvitation } from '../application/workspace-access'

export function WorkspaceInvitationPage() {
  const { t } = useTranslation()
  const params = new URLSearchParams(window.location.search)
  const token = params.get('token') || ''
  const [email, setEmail] = useState(params.get('email') || '')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [accepted, setAccepted] = useState(false)

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setBusy(true)
    setError('')
    try {
      await acceptWorkspaceInvitation(email.trim(), token)
      setAccepted(true)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'request_failed')
    } finally {
      setBusy(false)
    }
  }

  return <AuthLayout>
    <section className="auth-card">
      <span className="eyebrow">{t('account.invitationEyebrow')}</span>
      <h2 className="auth-view-title">{t(accepted ? 'account.invitationAcceptedTitle' : 'account.invitationTitle')}</h2>
      <p className="auth-view-description">{t(accepted ? 'account.invitationAccepted' : 'account.invitationDescription')}</p>
      {!accepted && <form className="auth-form" onSubmit={(event) => void submit(event)}>
        <div className="auth-field"><label className="auth-label" htmlFor="invitation-email">{t('auth.email')}</label><div className="auth-input-wrap"><input id="invitation-email" type="email" required autoComplete="email" value={email} onChange={(event) => setEmail(event.target.value)} /></div></div>
        {error && <p className="form-error" role="alert">{t(`auth.errors.${error}`, { defaultValue: t('errors.requestFailed') })}</p>}
        <button className="button button-primary auth-submit" type="submit" disabled={busy || !token}>{busy ? t('auth.loading') : t('account.acceptInvitation')}</button>
      </form>}
      {accepted && <a className="button button-primary auth-submit" href="/">{t('auth.backToLogin')}</a>}
      {!token && <p className="form-error" role="alert">{t('auth.errors.invalid_workspace_invitation')}</p>}
    </section>
  </AuthLayout>
}
