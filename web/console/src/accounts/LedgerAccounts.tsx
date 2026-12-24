import { useEffect, useState } from 'react'
import type { FormEvent } from 'react'
import { Plus, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { CreateAccountRequest, LedgerAccount } from '../domain/models'

type AccountsPageProps = {
  accounts: LedgerAccount[]
  loading: boolean
  onCreate: () => void
}

type LedgerAccountModalProps = {
  onClose: () => void
  onSubmit: (request: CreateAccountRequest) => Promise<void>
}

export function AccountsPage({ accounts, loading, onCreate }: AccountsPageProps) {
  const { t, i18n } = useTranslation()
  const locale = i18n.resolvedLanguage === 'pt-BR' ? 'pt-BR' : 'en-US'

  return (
    <section className="panel accounts-panel">
      <div className="panel-heading">
        <div>
          <h2>{t('accounts.title')}</h2>
          <p>{t('accounts.subtitle')}</p>
        </div>
        <button className="button button-primary" type="button" onClick={onCreate}>
          <Plus className="icon" aria-hidden="true" />{t('accounts.new')}
        </button>
      </div>

      {loading ? (
        <div className="empty-state compact" role="status">{t('accounts.loading')}</div>
      ) : accounts.length === 0 ? (
        <div className="empty-state compact">
          <strong>{t('accounts.emptyTitle')}</strong>
          <p>{t('accounts.emptyDescription')}</p>
          <button className="button button-primary" type="button" onClick={onCreate}>{t('accounts.new')}</button>
        </div>
      ) : (
        <div className="table-scroll">
          <table className="accounts-table">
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
                <tr key={account.account_id}>
                  <td className="account-owner-cell">{account.owner_name}</td>
                  <td><code className="account-id-value">{account.account_id}</code></td>
                  <td>{account.currency}</td>
                  <td>{account.created_at_unix_ms ? new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short' }).format(account.created_at_unix_ms) : '—'}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  )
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
