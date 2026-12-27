import { useEffect, useState } from 'react'
import type { FormEvent } from 'react'
import { Check, Copy, UserRound, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { CreateAccountRequest, LedgerAccount } from '../domain/models'

type AccountsPageProps = {
  accounts: LedgerAccount[]
  loading: boolean
  hasMore: boolean
  onLoadMore: () => void
}

type LedgerAccountModalProps = {
  onClose: () => void
  onSubmit: (request: CreateAccountRequest) => Promise<void>
}

export function AccountsPage({ accounts, loading, hasMore, onLoadMore }: AccountsPageProps) {
  const { t, i18n } = useTranslation()
  const locale = i18n.resolvedLanguage === 'pt-BR' ? 'pt-BR' : 'en-US'
  const dateFormatter = new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short' })

  return (
    <section className="panel accounts-panel">
      <div className="panel-heading">
        <div className="accounts-panel-title">
          <h2>{t('accounts.title')}</h2>
          <p>{t('accounts.subtitle')}</p>
        </div>
        {!loading && <span className="account-count-badge">{t('accounts.count', { count: accounts.length })}</span>}
      </div>

      {loading ? (
        <div className="accounts-loading" role="status"><span className="button-spinner" />{t('accounts.loading')}</div>
      ) : accounts.length === 0 ? (
        <div className="empty-state compact">
          <span className="accounts-empty-icon"><UserRound aria-hidden="true" /></span>
          <strong>{t('accounts.emptyTitle')}</strong>
          <p>{t('accounts.emptyDescription')}</p>
        </div>
      ) : (
        <>
        <div className="table-scroll">
          <table className="accounts-table">
            <colgroup><col className="accounts-col-owner" /><col className="accounts-col-id" /><col className="accounts-col-currency" /><col className="accounts-col-created" /></colgroup>
            <thead>
              <tr>
                <th>{t('accounts.owner')}</th>
                <th>{t('accounts.id')}</th>
                <th>{t('accounts.currency')}</th>
                <th>{t('accounts.created')}</th>
              </tr>
            </thead>
            <tbody>
              {accounts.map((account) => (
                <AccountTableRow key={account.account_id} account={account} dateFormatter={dateFormatter} />
              ))}
            </tbody>
          </table>
        </div>
        {hasMore && <div className="table-pagination"><button className="button button-secondary" type="button" onClick={onLoadMore}>{t('common.loadMore')}</button></div>}
        </>
      )}
    </section>
  )
}

function AccountTableRow({ account, dateFormatter }: { account: LedgerAccount; dateFormatter: Intl.DateTimeFormat }) {
  const { t } = useTranslation()
  const [copied, setCopied] = useState(false)
  const initials = accountInitials(account.owner_name)

  async function copyAccountId() {
    if (!navigator.clipboard) return
    try {
      await navigator.clipboard.writeText(account.account_id)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1600)
    } catch {
      setCopied(false)
    }
  }

  return (
    <tr>
      <td>
        <div className="account-person">
          <span className="account-avatar" aria-hidden="true">{initials}</span>
          <span className="account-person-copy"><strong>{account.owner_name}</strong><small>{t('accounts.customerAccount')}</small></span>
        </div>
      </td>
      <td>
        <div className="account-id-cell">
          <code className="account-id-value" title={account.account_id}>{account.account_id}</code>
          <button className="account-copy-button" type="button" onClick={() => void copyAccountId()} aria-label={t(copied ? 'accounts.copied' : 'accounts.copyId')} title={t(copied ? 'accounts.copied' : 'accounts.copyId')}>
            {copied ? <Check aria-hidden="true" /> : <Copy aria-hidden="true" />}
          </button>
        </div>
      </td>
      <td><span className="currency-badge">{account.currency}</span></td>
      <td className="account-created-cell">{account.created_at_unix_ms ? dateFormatter.format(account.created_at_unix_ms) : '—'}</td>
    </tr>
  )
}

function accountInitials(name: string) {
  const initials = name.trim().split(/\s+/).slice(0, 2).map((part) => Array.from(part)[0] || '')
  return initials.join('').toLocaleUpperCase() || 'AC'
}

export function LedgerAccountModal({ onClose, onSubmit }: LedgerAccountModalProps) {
  const { t } = useTranslation()
  const [ownerName, setOwnerName] = useState('')
  const [currency, setCurrency] = useState('BRL')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    function handleEscape(event: KeyboardEvent) {
      if (event.key === 'Escape' && !busy) onClose()
    }
    window.addEventListener('keydown', handleEscape)
    return () => window.removeEventListener('keydown', handleEscape)
  }, [busy, onClose])

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const cleanName = ownerName.trim()
    if (!cleanName || Array.from(cleanName).length > 120) {
      setError(t('accounts.invalidName'))
      return
    }

    setBusy(true)
    setError('')
    try {
      await onSubmit({ owner_name: cleanName, currency })
    } catch {
      setError(t('accounts.createFailed'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="modal-backdrop" onMouseDown={(event) => event.target === event.currentTarget && !busy && onClose()}>
      <section className="payment-modal account-form-modal" role="dialog" aria-modal="true" aria-labelledby="ledger-account-title">
        <div className="modal-header">
          <div>
            <span className="eyebrow">{t('accounts.eyebrow')}</span>
            <h2 id="ledger-account-title">{t('accounts.new')}</h2>
            <p>{t('accounts.formDescription')}</p>
          </div>
          <button className="icon-button" type="button" onClick={onClose} disabled={busy} aria-label={t('modal.close')}><X className="icon" aria-hidden="true" /></button>
        </div>
        <form onSubmit={(event) => void submit(event)}>
          <div className="form-grid account-form-grid">
            <label className="field span-two">
              {t('accounts.owner')}
              <input autoFocus required maxLength={120} value={ownerName} onChange={(event) => setOwnerName(event.target.value)} placeholder={t('accounts.ownerPlaceholder')} />
              <small className="field-hint">{t('accounts.ownerHint', { count: Array.from(ownerName).length })}</small>
            </label>
            <label className="field span-two">
              {t('accounts.currency')}
              <select value={currency} onChange={(event) => setCurrency(event.target.value)}>
                <option value="BRL">BRL</option>
                <option value="USD">USD</option>
                <option value="EUR">EUR</option>
              </select>
            </label>
          </div>
          {error && <p className="form-error" role="alert">{error}</p>}
          <div className="modal-footer account-modal-footer">
            <span>{t('accounts.idGenerated')}</span>
            <div className="account-modal-buttons">
              <button className="button button-secondary" type="button" onClick={onClose} disabled={busy}>{t('reviews.confirmCancel')}</button>
              <button className="button button-primary" type="submit" disabled={busy}>
                {busy ? t('modal.sending') : t('accounts.save')}
              </button>
            </div>
          </div>
        </form>
      </section>
    </div>
  )
}
