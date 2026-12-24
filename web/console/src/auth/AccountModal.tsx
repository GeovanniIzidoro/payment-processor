import { useEffect, useRef, useState } from 'react'
import { X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { AuthUser } from '../domain/auth'
import { useAuth } from './context'
import { WorkspaceMembersModal } from './WorkspaceMembersModal'

export function AccountModal({ user, onClose }: { user: AuthUser; onClose: () => void }) {
  const { t, i18n } = useTranslation()
  const { logout } = useAuth()
  const [confirmLogout, setConfirmLogout] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [manageMembers, setManageMembers] = useState(false)
  const dialogRef = useRef<HTMLElement>(null)
  const locale = i18n.resolvedLanguage === 'en' ? 'en-US' : 'pt-BR'
  const createdAt = new Intl.DateTimeFormat(locale, { dateStyle: 'long' }).format(new Date(user.created_at))
  const displayName = `${user.first_name} ${user.last_name}`

  useEffect(() => {
    const dialog = dialogRef.current
    if (!dialog) return
    const previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
    const focusable = () => Array.from(dialog.querySelectorAll<HTMLElement>(
      'button:not([disabled]), a[href], input:not([disabled]), select:not([disabled]), textarea:not([disabled])',
    ))
    focusable()[0]?.focus()
    function handleKeyDown(event: KeyboardEvent) {
      if (event.key === 'Escape' && !busy) {
        onClose()
        return
      }
      if (event.key !== 'Tab') return
      const elements = focusable()
      if (elements.length === 0) return
      if (event.shiftKey && document.activeElement === elements[0]) {
        event.preventDefault()
        elements[elements.length - 1]?.focus()
      } else if (!event.shiftKey && document.activeElement === elements[elements.length - 1]) {
        event.preventDefault()
        elements[0]?.focus()
      }
    }
    dialog.addEventListener('keydown', handleKeyDown)
    return () => {
      dialog.removeEventListener('keydown', handleKeyDown)
      if (previousFocus?.isConnected) previousFocus.focus()
    }
  }, [busy, onClose])

  async function confirmSignOut() {
    setBusy(true)
    setError('')
    try {
      await logout()
      onClose()
    } catch {
      setError(t('auth.errors.logout_failed'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="modal-backdrop" onMouseDown={(event) => event.target === event.currentTarget && onClose()}>
      <section ref={dialogRef} className="account-modal" role="dialog" aria-modal="true" aria-labelledby="account-title">
        <div className="account-modal-header">
          <div>
            <span className="eyebrow">{t('account.eyebrow')}</span>
            <h2 id="account-title">{t('account.title')}</h2>
          </div>
          <button className="icon-button" onClick={onClose} aria-label={t('modal.close')}><X aria-hidden="true" /></button>
        </div>
        <div className="account-identity">
          <span className="account-initials">{initials(user.first_name, user.last_name)}</span>
          <div><strong>{displayName}</strong><span>{user.email}</span></div>
        </div>
        <dl className="account-details">
          <div><dt>{t('account.emailStatus')}</dt><dd className={user.email_verified ? 'account-verified' : 'account-unverified'}>{t(user.email_verified ? 'account.verified' : 'account.unverified')}</dd></div>
          <div><dt>{t('account.memberSince')}</dt><dd>{createdAt}</dd></div>
          <div><dt>{t('account.accountId')}</dt><dd>{user.id}</dd></div>
          <div><dt>{t('account.role')}</dt><dd>{t(`account.roles.${user.role}`)}</dd></div>
        </dl>
        {(user.role === 'owner' || user.role === 'admin') && <div className="account-actions"><button className="button button-secondary" type="button" onClick={() => setManageMembers(true)}>{t('account.manageAccess')}</button></div>}
        {error && <p className="form-error" role="alert">{error}</p>}
        {!confirmLogout ? (
          <div className="account-actions">
            <button className="button button-secondary" onClick={onClose}>{t('account.close')}</button>
            <button className="button account-logout" onClick={() => setConfirmLogout(true)}>{t('account.signOut')}</button>
          </div>
        ) : (
          <div className="account-confirm">
            <p>{t('account.confirmSignOut')}</p>
            <div className="account-actions">
              <button className="button button-secondary" onClick={() => setConfirmLogout(false)} disabled={busy}>{t('account.cancel')}</button>
              <button className="button account-logout" onClick={() => void confirmSignOut()} disabled={busy}>
                {busy ? t('auth.working') : t('account.confirmSignOutButton')}
              </button>
            </div>
          </div>
        )}
      </section>
      {manageMembers && (user.role === 'owner' || user.role === 'admin') && <WorkspaceMembersModal actorRole={user.role} onClose={() => setManageMembers(false)} />}
    </div>
  )
}

function initials(firstName: string, lastName: string) {
  return `${Array.from(firstName)[0] || ''}${Array.from(lastName)[0] || ''}`.toLocaleUpperCase()
}
