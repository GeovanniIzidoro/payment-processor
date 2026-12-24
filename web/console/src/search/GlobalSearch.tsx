import { useEffect, useMemo, useRef, useState } from 'react'
import { Search, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { LedgerAccount, Payment, Review } from '../domain/models'
import { useDialogFocus } from '../ui/useDialogFocus'

type Props = {
  payments: Payment[]
  reviews: Review[]
  accounts: LedgerAccount[]
  onClose: () => void
  onPayment: (payment: Payment) => void
  onReview: (review: Review) => void
  onAccounts: () => void
}

type Result =
  | { kind: 'payment'; key: string; title: string; detail: string; value: Payment }
  | { kind: 'review'; key: string; title: string; detail: string; value: Review }
  | { kind: 'account'; key: string; title: string; detail: string; value: LedgerAccount }

export function GlobalSearch({ payments, reviews, accounts, onClose, onPayment, onReview, onAccounts }: Props) {
  const { t, i18n } = useTranslation()
  const [query, setQuery] = useState('')
  const inputRef = useRef<HTMLInputElement>(null)
  const dialogRef = useRef<HTMLElement>(null)
  useDialogFocus(dialogRef)
  const locale = i18n.resolvedLanguage === 'en' ? 'en-US' : 'pt-BR'
  const results = useMemo(() => {
    const needle = query.trim().toLocaleLowerCase(locale)
    if (!needle) return []
    const money = (cents: number, currency: string) => new Intl.NumberFormat(locale, { style: 'currency', currency }).format(cents / 100)
    const matches = (text: string) => text.toLocaleLowerCase(locale).includes(needle)
    const paymentResults: Result[] = payments.filter((item) => matches(`${item.payment_id} ${item.account_id} ${item.merchant_category} ${item.status} ${item.reasons.join(' ')}`)).slice(0, 8).map((value) => ({ kind: 'payment', key: `p-${value.payment_id}`, title: value.payment_id, detail: `${value.merchant_category} · ${money(value.amount_cents, value.currency)}`, value }))
    const reviewResults: Result[] = reviews.filter((item) => matches(`${item.payment_id} ${item.account_id} ${item.account_name ?? ''} ${item.merchant_category} ${item.recommendation} ${item.status} ${item.report}`)).slice(0, 8).map((value) => ({ kind: 'review', key: `r-${value.payment_id}`, title: value.payment_id, detail: `${t('globalSearch.review')} · ${value.merchant_category}`, value }))
    const accountResults: Result[] = accounts.filter((item) => matches(`${item.account_id} ${item.owner_name} ${item.currency}`)).slice(0, 8).map((value) => ({ kind: 'account', key: `a-${value.account_id}`, title: value.owner_name, detail: `${value.account_id} · ${value.currency}`, value }))
    return [...reviewResults, ...paymentResults, ...accountResults].slice(0, 12)
  }, [accounts, locale, payments, query, reviews, t])

  useEffect(() => {
    inputRef.current?.focus()
    const closeOnEscape = (event: KeyboardEvent) => { if (event.key === 'Escape') onClose() }
    window.addEventListener('keydown', closeOnEscape)
    return () => window.removeEventListener('keydown', closeOnEscape)
  }, [onClose])

  function select(result: Result) {
    onClose()
    if (result.kind === 'payment') onPayment(result.value)
    else if (result.kind === 'review') onReview(result.value)
    else onAccounts()
  }

  return <div className="modal-backdrop global-search-backdrop" onMouseDown={(event) => event.target === event.currentTarget && onClose()}>
    <section ref={dialogRef} className="global-search" role="dialog" aria-modal="true" aria-labelledby="global-search-title" tabIndex={-1}>
      <h2 className="sr-only" id="global-search-title">{t('globalSearch.title')}</h2>
      <div className="global-search-input"><Search aria-hidden="true" /><input ref={inputRef} value={query} onChange={(event) => setQuery(event.target.value)} placeholder={t('globalSearch.placeholder')} aria-label={t('globalSearch.placeholder')} /><button className="icon-button" type="button" onClick={onClose} aria-label={t('modal.close')}><X aria-hidden="true" /></button></div>
      <div className="global-search-results" role="listbox" aria-label={t('globalSearch.results')}>
        {!query.trim() ? <p className="global-search-hint">{t('globalSearch.hint')}</p> : results.length === 0 ? <p className="global-search-hint">{t('globalSearch.empty')}</p> : results.map((result) => <button key={result.key} type="button" role="option" aria-selected="false" className="global-search-result" onClick={() => select(result)}><span className={`global-search-kind ${result.kind}`}>{t(`globalSearch.kinds.${result.kind}`)}</span><span className="global-search-copy"><strong>{result.title}</strong><small>{result.detail}</small></span></button>)}
      </div>
      <footer>{t('globalSearch.shortcut')}</footer>
    </section>
  </div>
}
