import { useCallback, useEffect, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { addWorkspaceMember, cancelWorkspaceInvitation, listWorkspaceInvitations, listWorkspaceMembers, resendWorkspaceInvitation, setWorkspaceMemberRole } from '../application/workspace-access'
import type { WorkspaceInvitation, WorkspaceMember, WorkspaceRole } from '../application/workspace-access'

type AssignableRole = Exclude<WorkspaceRole, 'owner'>

export function WorkspaceMembersModal({ actorRole, onClose }: { actorRole: WorkspaceRole; onClose: () => void }) {
  const { t } = useTranslation()
  const [members, setMembers] = useState<WorkspaceMember[]>([])
  const [invitations, setInvitations] = useState<WorkspaceInvitation[]>([])
  const [email, setEmail] = useState('')
  const [role, setRole] = useState<AssignableRole>('operator')
  const [loading, setLoading] = useState(true)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const dialogRef = useRef<HTMLElement>(null)

  const refresh = useCallback(async () => {
    setLoading(true)
    try {
      const [nextMembers, nextInvitations] = await Promise.all([listWorkspaceMembers(), listWorkspaceInvitations()])
      setMembers(nextMembers)
      setInvitations(nextInvitations)
      setError('')
    } catch (cause) {
      setError(message(cause, t))
    } finally {
      setLoading(false)
    }
  }, [t])

  useEffect(() => {
    let active = true
    Promise.all([listWorkspaceMembers(), listWorkspaceInvitations()]).then(
      ([result, pending]) => { if (active) { setMembers(result); setInvitations(pending); setError('') } },
      (cause: unknown) => { if (active) setError(message(cause, t)) },
    ).finally(() => { if (active) setLoading(false) })
    return () => { active = false }
  }, [t])
  useEffect(() => {
    const dialog = dialogRef.current
    if (!dialog) return
    const previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
    const focusable = () => Array.from(dialog.querySelectorAll<HTMLElement>('button:not([disabled]), a[href], input:not([disabled]), select:not([disabled]), textarea:not([disabled])'))
    focusable()[0]?.focus()
    function handleKeyDown(event: KeyboardEvent) {
      if (event.key === 'Escape' && !busy) { onClose(); return }
      if (event.key !== 'Tab') return
      const elements = focusable()
      if (!elements.length) return
      if (event.shiftKey && document.activeElement === elements[0]) { event.preventDefault(); elements[elements.length - 1]?.focus() }
      else if (!event.shiftKey && document.activeElement === elements[elements.length - 1]) { event.preventDefault(); elements[0]?.focus() }
    }
    dialog.addEventListener('keydown', handleKeyDown)
    return () => {
      dialog.removeEventListener('keydown', handleKeyDown)
      if (previousFocus?.isConnected) previousFocus.focus()
    }
  }, [busy, onClose])

  async function add(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError('')
    try {
      const result = await addWorkspaceMember(email.trim(), role)
      setEmail('')
      setNotice(t(result === 'invited' ? 'account.invitationSent' : 'account.accessSaved'))
      await refresh()
    } catch (cause) {
      setError(message(cause, t))
    } finally {
      setBusy(false)
    }
  }

  async function change(member: WorkspaceMember, nextRole: AssignableRole) {
    setBusy(true)
    setError('')
    try {
      await setWorkspaceMemberRole(member.id, nextRole)
      setNotice(t('account.accessSaved'))
      await refresh()
    } catch (cause) {
      setError(message(cause, t))
    } finally {
      setBusy(false)
    }
  }

  async function invitationAction(invitation: WorkspaceInvitation, action: 'cancel' | 'resend') {
    setBusy(true); setError('')
    try {
      if (action === 'cancel') { await cancelWorkspaceInvitation(invitation.id); setNotice(t('account.invitationCancelled')) }
      else { await resendWorkspaceInvitation(invitation.id); setNotice(t('account.invitationResent')) }
      await refresh()
    } catch (cause) { setError(message(cause, t)) } finally { setBusy(false) }
  }

  return <div className="modal-backdrop workspace-access-backdrop" onMouseDown={(event) => event.target === event.currentTarget && !busy && onClose()}>
    <section ref={dialogRef} className="account-modal workspace-access-modal" role="dialog" aria-modal="true" aria-labelledby="workspace-access-title">
      <div className="account-modal-header"><div><span className="eyebrow">{t('account.role')}</span><h2 id="workspace-access-title">{t('account.accessTitle')}</h2></div><button className="icon-button" type="button" onClick={onClose} aria-label={t('modal.close')}><span aria-hidden="true">×</span></button></div>
      <p>{t('account.accessDescription')}</p>
      <form className="workspace-member-form" onSubmit={(event) => void add(event)}>
        <label>{t('account.memberEmail')}<input type="email" required value={email} onChange={(event) => setEmail(event.target.value)} placeholder="operador@exemplo.com" /></label>
        <label>{t('account.role')}<select value={role} onChange={(event) => setRole(event.target.value as AssignableRole)}><option value="operator">{t('account.roles.operator')}</option><option value="viewer">{t('account.roles.viewer')}</option>{actorRole === 'owner' && <option value="admin">{t('account.roles.admin')}</option>}</select></label>
        <button className="button button-primary" type="submit" disabled={busy}>{t('account.addMember')}</button>
      </form>
      {error && <p className="form-error" role="alert">{error}</p>}
      {notice && <p className="form-success" role="status">{notice}</p>}
      {loading ? <p role="status">{t('auth.loading')}</p> : <div className="workspace-member-list">{members.map((member) => <div className="workspace-member-row" key={member.id}><span><strong>{member.first_name} {member.last_name}</strong><small>{member.email}</small></span>{member.role === 'owner' ? <strong>{t('account.roles.owner')}</strong> : <select aria-label={t('account.changeRole', { name: member.email })} value={member.role} disabled={busy || (actorRole === 'admin' && member.role === 'admin')} onChange={(event) => void change(member, event.target.value as AssignableRole)}><option value="admin" disabled={actorRole !== 'owner'}>{t('account.roles.admin')}</option><option value="operator">{t('account.roles.operator')}</option><option value="viewer">{t('account.roles.viewer')}</option></select>}</div>)}</div>}
      {invitations.length > 0 && <section className="workspace-member-list" aria-label={t('account.pendingInvitations')}><h3>{t('account.pendingInvitations')}</h3>{invitations.map((invitation) => <div className="workspace-member-row" key={invitation.id}><span><strong>{invitation.email}</strong><small>{t(`account.roles.${invitation.role}`)} · {t('account.invitationExpires', { date: new Date(invitation.expires_at).toLocaleDateString() })}</small></span><span><button className="button button-secondary" type="button" disabled={busy} onClick={() => void invitationAction(invitation, 'resend')}>{t('account.resendInvitation')}</button> <button className="button button-secondary" type="button" disabled={busy} onClick={() => void invitationAction(invitation, 'cancel')}>{t('account.cancelInvitation')}</button></span></div>)}</section>}
      <div className="account-actions"><button className="button button-secondary" type="button" onClick={onClose}>{t('account.close')}</button></div>
    </section>
  </div>
}

function message(cause: unknown, t: (key: string) => string) {
  if (!(cause instanceof Error)) return t('errors.requestFailed')
  if (cause.message === 'workspace_invitation_delivery_failed') return t('account.invitationFailed')
  if (cause.message === 'invalid_email') return t('auth.errors.invalid_email')
  if (cause.message === 'workspace_member_not_found') return t('account.memberNotFound')
  if (cause.message === 'workspace_role_forbidden' || cause.message === 'workspace_owner_role_protected') return t('errors.workspaceRoleForbidden')
  return t('errors.requestFailed')
}
