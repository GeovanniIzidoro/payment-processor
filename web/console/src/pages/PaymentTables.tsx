import { useTranslation } from 'react-i18next'
import { ArrowDownUp, ArrowRight, Inbox, Plus } from 'lucide-react'
import type { Payment, Review } from '../domain/models'
import { RiskSignalLabel } from '../ui/RiskSignals'

export function ReviewTable({ reviews, hasAnyReviews, onSelect, onCreate }: {
  reviews: Review[]
  hasAnyReviews: boolean
  onSelect: (review: Review) => void
  onCreate?: () => void
}) {
  const { t, i18n } = useTranslation()
  if (!reviews.length) return <EmptyState kind="review" hasAny={hasAnyReviews} onCreate={onCreate} />
  return <div className="table-scroll"><table><thead><tr><th>{t('reviews.payment')}</th><th>{t('reviews.account')}</th><th>{t('reviews.amount')}</th><th>{t('reviews.risk')}</th><th>{t('reviews.recommendation')}</th><th>{t('reviews.status')}</th><th /></tr></thead><tbody>{reviews.map((review) => <tr key={review.payment_id} onClick={() => onSelect(review)} onKeyDown={(event) => { if (event.key === 'Enter' || event.key === ' ') { event.preventDefault(); onSelect(review) } }} tabIndex={0} className="clickable-row"><td><span className="payment-ref">{shortId(review.payment_id)}</span><small>{review.merchant_category}</small></td><td className="review-account-cell" title={review.account_id || ''}><span>{review.account_name || (review.account_id ? shortId(review.account_id) : t('reviews.notProvided'))}</span>{review.account_name && review.account_id && <small>{shortId(review.account_id)}</small>}</td><td className="amount-cell">{money(review.amount_cents, review.currency, locale(i18n.resolvedLanguage))}</td><td><RiskScore score={review.risk_score} /></td><td><Recommendation value={review.recommendation} /></td><td><StatusBadge value={review.status} /></td><td><button className="row-action" aria-label={t('reviews.open', { id: review.payment_id })}><ArrowRight className="icon" aria-hidden="true" /></button></td></tr>)}</tbody></table></div>
}

export function PaymentTable({ payments, hasAnyPayments, onSelect, onCreate }: {
  payments: Payment[]
  hasAnyPayments: boolean
  onSelect: (payment: Payment) => void
  onCreate?: () => void
}) {
  const { t, i18n } = useTranslation()
  const currentLocale = locale(i18n.resolvedLanguage)
  if (!payments.length) return <EmptyState kind="payment" hasAny={hasAnyPayments} onCreate={onCreate} />
  return <div className="table-scroll"><table><thead><tr><th>{t('reviews.payment')}</th><th>{t('payments.account')}</th><th>{t('reviews.amount')}</th><th>{t('reviews.risk')}</th><th>{t('payments.reasons')}</th><th>{t('payments.decision')}</th><th>{t('payments.time')}</th></tr></thead><tbody>{payments.map((payment) => <tr key={payment.payment_id} className="clickable-row" onClick={() => onSelect(payment)} onKeyDown={(event) => { if (event.key === 'Enter' || event.key === ' ') { event.preventDefault(); onSelect(payment) } }} tabIndex={0}><td><span className="payment-ref">{shortId(payment.payment_id)}</span><small>{payment.merchant_category}</small></td><td className="muted-cell" title={payment.account_id}>{shortId(payment.account_id)}</td><td className="amount-cell">{money(payment.amount_cents, payment.currency, currentLocale)}</td><td><RiskScore score={payment.risk_score} /></td><td><div className="reason-tags">{payment.reasons.length ? payment.reasons.slice(0, 2).map((reason) => <RiskSignalLabel reason={reason} key={reason} />) : <span className="muted-cell">{t('common.notAvailable')}</span>}</div></td><td><StatusBadge value={payment.status} /></td><td className="muted-cell">{relativeTime(payment.created_at_unix_ms, currentLocale, t('common.justNow'))}</td></tr>)}</tbody></table></div>
}

function EmptyState({ kind, hasAny, onCreate }: { kind: 'payment' | 'review'; hasAny: boolean; onCreate?: () => void }) {
  const { t } = useTranslation()
  const title = kind === 'payment' ? (hasAny ? t('payments.noMatchesTitle') : t('payments.emptyTitle')) : (hasAny ? t('reviews.noMatchesTitle') : t('reviews.nothing'))
  const description = kind === 'payment' ? (hasAny ? t('payments.noMatchesDescription') : t('payments.emptyDescription')) : (hasAny ? t('reviews.noMatchesDescription') : t('reviews.empty'))
  return <div className="empty-state compact"><div className="empty-icon" aria-hidden="true">{kind === 'payment' ? <ArrowDownUp className="icon" /> : <Inbox className="icon" />}</div><strong>{title}</strong><p>{description}</p>{onCreate && <button className="button button-primary" type="button" onClick={onCreate}><Plus className="icon" /> {t('page.newPayment')}</button>}</div>
}

function RiskScore({ score }: { score: number }) {
  const { i18n, t } = useTranslation()
  const level = score >= 0.7 ? 'high' : score >= 0.4 ? 'medium' : 'low'
  const formatted = new Intl.NumberFormat(locale(i18n.resolvedLanguage), { style: 'percent', maximumFractionDigits: 0 }).format(score)
  return <span className={`risk-score ${level}`} title={t('tooltips.risk')} aria-label={`${t('reviews.risk')}: ${formatted}. ${t('tooltips.risk')}`}><i aria-hidden="true" />{formatted}</span>
}

function Recommendation({ value }: { value: string }) {
  const { t } = useTranslation()
  const label = value === 'approve' ? t('recommendation.approve') : value === 'deny' ? t('recommendation.deny') : value ? t('recommendation.escalate') : t('recommendation.pending')
  return <span className={`recommendation ${value || 'pending'}`} title={t('tooltips.recommendation')}><span aria-hidden="true" />{label}</span>
}

function StatusBadge({ value }: { value: string }) {
  const { t } = useTranslation()
  return <span className={`status-badge ${value.replaceAll('_', '-')}`} title={t(`tooltips.status.${value}`, { defaultValue: t('tooltips.status.default') })}><i aria-hidden="true" />{t(`status.${value.replaceAll('_', '-')}`, { defaultValue: value.replaceAll('_', ' ') })}</span>
}

function locale(language?: string) { return language === 'pt-BR' ? 'pt-BR' : 'en-US' }
function shortId(value: string) { return value.length > 14 ? `${value.slice(0, 8)}…${value.slice(-4)}` : value }
function money(cents: number, currency: string, currentLocale: string) { try { return new Intl.NumberFormat(currentLocale, { style: 'currency', currency }).format(cents / 100) } catch { return `${currency} ${(cents / 100).toFixed(2)}` } }
function relativeTime(timestamp: number, currentLocale: string, fallback: string) {
  const seconds = Math.round((timestamp - Date.now()) / 1000)
  const divisions: [Intl.RelativeTimeFormatUnit, number][] = [['year', 31_536_000], ['month', 2_592_000], ['day', 86_400], ['hour', 3_600], ['minute', 60]]
  const formatter = new Intl.RelativeTimeFormat(currentLocale, { numeric: 'auto' })
  if (Math.abs(seconds) < 45) return fallback
  for (const [unit, size] of divisions) if (Math.abs(seconds) >= size) return formatter.format(Math.round(seconds / size), unit)
  return formatter.format(seconds, 'second')
}
