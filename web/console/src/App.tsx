import { useCallback, useEffect, useMemo, useState } from 'react'
import type { FormEvent, ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import {
  Activity,
  ArrowDownUp,
  ArrowRight,
  Bell,
  Check,
  ChevronDown,
  ChevronRight,
  CircleAlert,
  Ellipsis,
  Inbox,
  LayoutDashboard,
  LockKeyhole,
  Plus,
  RefreshCw,
  ShieldCheck,
  Sparkles,
  X,
  Zap,
} from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { PaymentConsole } from './application/console'
import type { ConnectionState } from './application/console'
import { HttpGatewayAdapter } from './infrastructure/http/HttpGatewayAdapter'
import type { Payment, Review, ReviewDecision, ReviewProgress } from './domain/models'
import { ThemeToggle } from './theme/ThemeProvider'
import { LanguageSelector } from './LanguageSelector'
import i18n from './i18n'
import type { TFunction } from 'i18next'
import { AccountModal } from './auth/AccountModal'
import { AuthProvider } from './auth/AuthContext'
import { useAuth } from './auth/context'
import { AuthScreen } from './auth/AuthScreen'

const gateway = new PaymentConsole(new HttpGatewayAdapter())

type Section = 'overview' | 'payments' | 'reviews'
type FeedRow = {
  id: string
  kind: 'payment' | 'review'
  payment?: Payment
  progress?: ReviewProgress
  occurredAt: number
}
type PaymentForm = {
  accountId: string
  cardFingerprint: string
  amount: string
  currency: string
  merchantCategory: string
}

const presets = {
  approved: {
    accountId: '00000000-0000-0000-0000-000000000002',
    cardFingerprint: 'fp_demo_ok',
    amount: '50.00',
    currency: 'BRL',
    merchantCategory: 'electronics',
  },
  denied: {
    accountId: '00000000-0000-0000-0000-000000000002',
    cardFingerprint: 'fp_stolen_card_001',
    amount: '50.00',
    currency: 'BRL',
    merchantCategory: 'electronics',
  },
  review: {
    accountId: '00000000-0000-0000-0000-000000000003',
    cardFingerprint: 'fp_demo_review',
    amount: '1500.00',
    currency: 'BRL',
    merchantCategory: 'gift_cards',
  },
} as const

function App() {
  return (
    <AuthProvider>
      <AuthGate />
    </AuthProvider>
  )
}

function AuthGate() {
  const { t } = useTranslation()
  const { user, loading } = useAuth()
  const authActionRoute = window.location.pathname === '/verify-email' || window.location.pathname === '/reset-password'
  if (loading) {
    return <main className="auth-loading" role="status"><span className="button-spinner" />{t('auth.loading')}</main>
  }
  return user && !authActionRoute ? <PaymentConsoleApp /> : <AuthScreen />
}

function PaymentConsoleApp() {
  const { t, i18n } = useTranslation()
  const { user } = useAuth()
  const locale = intlLocale(i18n.resolvedLanguage)
  const [section, setSection] = useState<Section>('overview')
  const [health, setHealth] = useState<'checking' | 'online' | 'offline'>('checking')
  const [feedState, setFeedState] = useState<ConnectionState>('connecting')
  const [payments, setPayments] = useState<Payment[]>([])
  const [reviews, setReviews] = useState<Review[]>([])
  const [activity, setActivity] = useState<FeedRow[]>([])
  const [selectedReview, setSelectedReview] = useState<Review | null>(null)
  const [progress, setProgress] = useState<ReviewProgress[]>([])
  const [reviewFeedState, setReviewFeedState] = useState<ConnectionState>('connecting')
  const [isPaymentModalOpen, setPaymentModalOpen] = useState(false)
  const [isAccountModalOpen, setAccountModalOpen] = useState(false)
  const [paymentPreset, setPaymentPreset] = useState<keyof typeof presets>('approved')
  const [notice, setNotice] = useState('')
  const [error, setError] = useState('')

  const refreshPayments = useCallback(async () => {
    const result = await gateway.recentPayments()
    setPayments(result)
    setActivity((current) => {
      const liveRows = current.filter((row) => row.kind === 'review')
      const historicalRows = result.map((payment) => ({
        id: `payment-${payment.payment_id}`,
        kind: 'payment' as const,
        payment,
        occurredAt: payment.created_at_unix_ms,
      }))
      const livePayments = current.filter(
        (row) => row.kind === 'payment' && row.payment && !result.some((item) => item.payment_id === row.payment?.payment_id),
      )
      return [...livePayments, ...historicalRows, ...liveRows].sort((a, b) => b.occurredAt - a.occurredAt).slice(0, 30)
    })
  }, [])

  const refreshReviews = useCallback(async () => {
    setReviews(await gateway.listReviews())
  }, [])

  useEffect(() => {
    let active = true
    const initialLoad = window.setTimeout(() => {
      void refreshPayments().catch((cause: unknown) => {
        if (active) setError(errorMessage(cause))
      })
      void refreshReviews().catch((cause: unknown) => {
        if (active) setError(errorMessage(cause))
      })
    }, 0)
    gateway.health().then(
      () => active && setHealth('online'),
      () => active && setHealth('offline'),
    )
    const unsubscribe = gateway.subscribeToFeed(
      (event) => {
        if (event.kind === 'payment') {
          setPayments((current) => upsertPayment(current, event.payment))
          setActivity((current) => upsertPaymentActivity(current, event.payment))
        } else if (event.kind === 'review') {
          setActivity((current) => [
            {
              id: `review-${event.progress.payment_id}-${event.progress.at}-${crypto.randomUUID()}`,
              kind: 'review' as const,
              progress: event.progress,
              occurredAt: Date.parse(event.progress.at) || Date.now(),
            },
            ...current,
          ].slice(0, 30))
        } else {
          setError(event.message)
        }
        void refreshReviews().catch((cause: unknown) => setError(errorMessage(cause)))
      },
      setFeedState,
    )
    return () => {
      active = false
      window.clearTimeout(initialLoad)
      unsubscribe()
    }
  }, [refreshPayments, refreshReviews])

  useEffect(() => {
    if (!selectedReview) return
    const unsubscribe = gateway.subscribeToReview(
      selectedReview.payment_id,
      (event) => {
        if (event.kind === 'review') {
          setProgress((current) => [...current, event.progress].slice(-30))
        } else if (event.kind === 'error') {
          setError(event.message)
        }
      },
      setReviewFeedState,
    )
    return unsubscribe
  }, [selectedReview])

  useEffect(() => {
    if (!notice && !error) return
    const timer = window.setTimeout(() => {
      setNotice('')
      setError('')
    }, 5000)
    return () => window.clearTimeout(timer)
  }, [notice, error])

  const openReviews = useMemo(
    () => reviews.filter((review) => review.status !== 'closed'),
    [reviews],
  )

  async function handleCreatePayment(input: {
    account_id: string
    card_fingerprint: string
    amount_cents: number
    currency: string
    merchant_category: string
  }) {
    setError('')
    try {
      const result = await gateway.createPayment(input)
      setNotice(`${t('activity.payment', { status: formatStatus(result.status, t) })} ${result.payment_id}`)
      setPaymentModalOpen(false)
      await Promise.all([refreshPayments(), refreshReviews()])
    } catch (cause) {
      setError(errorMessage(cause))
    }
  }

  async function handleDecision(decision: ReviewDecision) {
    if (!selectedReview) return
    setError('')
    try {
      const result = await gateway.decideReview(selectedReview.payment_id, decision, 'operator')
      setNotice(`${result.payment_id} · ${formatStatus(result.status, t)}`)
      setSelectedReview(null)
      await Promise.all([refreshPayments(), refreshReviews()])
    } catch (cause) {
      setError(errorMessage(cause))
    }
  }

  const sectionTitle = section === 'overview' ? t('sections.overview') : section === 'payments' ? t('sections.payments') : t('sections.reviews')

  function openPaymentModal(preset: keyof typeof presets = 'approved') {
    setPaymentPreset(preset)
    setPaymentModalOpen(true)
  }

  return (
    <div className="app-shell">
      <aside className="sidebar">
        <a className="brand" href="#" onClick={(event) => { event.preventDefault(); setSection('overview') }}>
          <span className="brand-mark"><span /><span /><span /><span /></span>
          <span className="brand-copy"><strong>Flowstate</strong><small>{t('app.brandSubtitle')}</small></span>
        </a>
        <div className="workspace-label">{t('app.workspace')}</div>
        <div className="workspace-switch"><span className="workspace-avatar">P</span><span><strong>{t('app.paymentsWorkspace')}</strong><small>{t('app.simulator')}</small></span><Icon name="chevrons" /></div>
        <div className="nav-label">{t('app.operations')}</div>
        <nav className="nav-list" aria-label={t('navigation.label')}>
          <NavButton label={t('navigation.overview')} active={section === 'overview'} icon="grid" onClick={() => setSection('overview')}>{t('navigation.overview')}</NavButton>
          <NavButton label={t('navigation.payments')} active={section === 'payments'} icon="arrows" onClick={() => setSection('payments')}>{t('navigation.payments')}<span className="nav-count">{formatNumber(payments.length, locale)}</span></NavButton>
          <NavButton label={t('navigation.reviews')} active={section === 'reviews'} icon="inbox" onClick={() => setSection('reviews')}>{t('navigation.reviews')}<span className="nav-count alert-count">{formatNumber(openReviews.length, locale)}</span></NavButton>
        </nav>
        <div className="sidebar-bottom">
          <div className="system-card">
            <div className="system-card-top"><span className={`status-dot ${health}`} /><strong>{t('app.gateway')}</strong><span className="system-status">{health === 'online' ? t('app.operational') : health === 'offline' ? t('app.offline') : t('app.checking')}</span></div>
            <div className="system-card-line"><span>{t('app.api')}</span><span>localhost:8080</span></div>
            <div className="system-card-line"><span>{t('app.liveEvents')}</span><span className={`live-label ${feedState}`}>{feedState === 'connected' ? t('app.connected') : feedState === 'connecting' ? t('app.connecting') : t('app.reconnecting')}</span></div>
          </div>
          <button className="profile account-profile" type="button" aria-label={t('account.open', { name: `${user?.first_name} ${user?.last_name}` })} onClick={() => setAccountModalOpen(true)}>
            <span className="profile-avatar">{userInitials(user?.first_name || '', user?.last_name || '')}</span>
            <span><strong>{user?.first_name} {user?.last_name}</strong><small>{user?.email}</small></span>
            <Icon name="dots" />
          </button>
        </div>
      </aside>

      <main className="main-content">
        <header className="topbar">
          <div className="breadcrumb"><span>{t('app.workspace')}</span><Icon name="chevron-right" /><strong>{sectionTitle}</strong></div>
          <div className="topbar-actions"><span className="env-badge"><span /> {t('app.localEnvironment')}</span><button className="icon-button notifications-button" aria-label={t('app.notifications')}><Icon name="bell" /></button><LanguageSelector /><ThemeToggle /><button className="avatar-small account-avatar" type="button" aria-label={t('account.open', { name: `${user?.first_name} ${user?.last_name}` })} onClick={() => setAccountModalOpen(true)}>{userInitials(user?.first_name || '', user?.last_name || '')}</button></div>
        </header>

        <div className="page-content">
          <div className="page-heading">
            <div><div className="eyebrow"><span className="eyebrow-line" /> {t('app.paymentControlCenter')}</div><h1>{section === 'overview' ? t('page.greeting') : sectionTitle}<span className="heading-period">.</span></h1><p>{section === 'overview' ? t('page.overviewDescription') : section === 'payments' ? t('page.paymentsDescription') : t('page.reviewsDescription')}</p></div>
            <button className="button button-primary" onClick={() => openPaymentModal()}><Icon name="plus" /> {t('page.newPayment')}</button>
          </div>

          <section className="stats-grid" aria-label={t('stats.label')}>
            <StatCard label={t('stats.observed')} value={formatNumber(payments.length, locale)} detail={t('stats.recentActivity')} icon="pulse" tone="blue" />
            <StatCard label={t('stats.approved')} value={formatNumber(payments.filter((payment) => payment.status === 'approved').length, locale)} detail={t('stats.authorized')} icon="check" tone="green" />
            <StatCard label={t('stats.manualReview')} value={formatNumber(openReviews.length, locale)} detail={openReviews.length ? t('stats.casesNeedAttention') : t('stats.noCasesWaiting')} icon="shield" tone="amber" />
            <StatCard label={t('stats.liveStream')} value={feedState === 'connected' ? t('stats.live') : t('stats.paused')} detail={feedState === 'connected' ? t('stats.receivingEvents') : t('stats.reconnecting')} icon="activity" tone={feedState === 'connected' ? 'green' : 'slate'} />
          </section>

          {section !== 'reviews' && (
            <div className="dashboard-grid">
              <section className="panel activity-panel">
                <PanelHeading title={t('activity.title')} subtitle={t('activity.subtitle')} action={<span className={`stream-pill ${feedState}`}><i />{feedState === 'connected' ? t('activity.live') : feedState === 'connecting' ? t('activity.connecting') : t('activity.reconnecting')}</span>} />
                <ActivityFeed rows={activity} />
              </section>
              <section className="panel quick-panel">
                <PanelHeading title={t('quick.title')} subtitle={t('quick.subtitle')} />
                <div className="quick-intro"><div className="quick-icon"><Icon name="bolt" /></div><div><strong>{t('quick.exercise')}</strong><p>{t('quick.description')}</p></div></div>
                <div className="preset-list">
                  <PresetButton kind="approved" title={t('presets.clean')} note={t('presets.expectedApproved')} icon="check" onClick={() => openPaymentModal('approved')} />
                  <PresetButton kind="denied" title={t('presets.blocklisted')} note={t('presets.expectedDeclined')} icon="close" onClick={() => openPaymentModal('denied')} />
                  <PresetButton kind="review" title={t('presets.ambiguous')} note={t('presets.routeReview')} icon="shield" onClick={() => openPaymentModal('review')} />
                </div>
                <button className="text-button" onClick={() => openPaymentModal()}>{t('quick.configure')} <Icon name="arrow-right" /></button>
              </section>
            </div>
          )}

          {section !== 'payments' && (
            <section className="panel review-panel">
              <PanelHeading title={t('reviews.title')} subtitle={t('reviews.subtitle')} action={<button className="text-button" onClick={() => setSection('reviews')}>{t('reviews.viewAll')} <Icon name="arrow-right" /></button>} />
              <ReviewTable reviews={section === 'overview' ? reviews.slice(0, 5) : reviews} onSelect={setSelectedReview} />
            </section>
          )}

          {section === 'payments' && (
            <section className="panel payments-panel">
              <PanelHeading title={t('payments.title')} subtitle={t('payments.subtitle')} action={<button className="text-button" onClick={() => void refreshPayments().catch((cause: unknown) => setError(errorMessage(cause)))}><Icon name="refresh" /> {t('payments.refresh')}</button>} />
              <PaymentTable payments={payments} />
            </section>
          )}
        </div>
        <footer className="footer"><span>{t('app.footer')}</span><span>{t('app.gatewayConnection')} <i className={`status-dot ${health}`} /></span></footer>
      </main>

      {isPaymentModalOpen && <PaymentModal initialPreset={paymentPreset} onClose={() => setPaymentModalOpen(false)} onSubmit={handleCreatePayment} />}
      {isAccountModalOpen && user && <AccountModal user={user} onClose={() => setAccountModalOpen(false)} />}
      {selectedReview && <ReviewDrawer review={selectedReview} progress={progress} streamState={reviewFeedState} onClose={() => setSelectedReview(null)} onDecision={handleDecision} />}
      {(notice || error) && <div className={`toast ${error ? 'toast-error' : ''}`} role="status"><span className="toast-icon"><Icon name={error ? 'alert' : 'check'} /></span><span>{error || notice}</span><button aria-label={t('app.dismissNotification')} onClick={() => { setNotice(''); setError('') }}><Icon name="close" /></button></div>}
    </div>
  )
}

function userInitials(firstName: string, lastName: string) {
  return `${Array.from(firstName)[0] || ''}${Array.from(lastName)[0] || ''}`.toLocaleUpperCase()
}

function NavButton({ active, icon, label, onClick, children }: { active: boolean; icon: IconName; label: string; onClick: () => void; children: ReactNode }) {
  return <button className={`nav-item ${active ? 'active' : ''}`} aria-label={label} onClick={onClick}><Icon name={icon} /><span>{children}</span>{active && <span className="nav-indicator" />}</button>
}

function StatCard({ label, value, detail, icon, tone }: { label: string; value: string; detail: string; icon: IconName; tone: string }) {
  return <article className="stat-card"><div className="stat-top"><span>{label}</span><span className={`stat-icon ${tone}`}><Icon name={icon} /></span></div><div className="stat-value">{value}</div><div className="stat-detail">{detail}</div><div className={`stat-accent ${tone}`} /></article>
}

function PanelHeading({ title, subtitle, action }: { title: string; subtitle: string; action?: ReactNode }) {
  return <div className="panel-heading"><div><h2>{title}</h2><p>{subtitle}</p></div>{action}</div>
}

function ActivityFeed({ rows }: { rows: FeedRow[] }) {
  const { t, i18n } = useTranslation()
  const locale = intlLocale(i18n.resolvedLanguage)
  if (!rows.length) return <div className="empty-state"><div className="empty-icon"><Icon name="activity" /></div><strong>{t('activity.waiting')}</strong><p>{t('activity.empty')}</p></div>
  return <div className="activity-list">{rows.slice(0, 9).map((row) => {
    const payment = row.payment
    const review = row.progress
    return <article className="activity-row" key={row.id}><div className={`activity-icon ${row.kind === 'review' ? 'review' : payment?.status || 'unknown'}`}><Icon name={row.kind === 'review' ? 'spark' : payment?.status === 'approved' ? 'check' : payment?.status === 'denied' ? 'close' : 'shield'} /></div><div className="activity-copy"><strong>{row.kind === 'review' ? review?.detail || t('activity.investigationUpdated') : t('activity.payment', { status: formatStatus(payment?.status || 'unknown', t) })}</strong><span>{row.kind === 'review' ? t('activity.case', { id: shortId(review?.payment_id || ''), step: review?.step || t('activity.progress') }) : `${shortId(payment?.payment_id || '')} · ${payment?.merchant_category || t('activity.paymentCategory')}`}</span></div><div className="activity-meta"><strong>{payment ? formatMoney(payment.amount_cents, payment.currency, locale) : t('activity.reviewEvent')}</strong><span>{relativeTime(row.occurredAt, locale, t('common.justNow'))}</span></div></article>
  })}</div>
}

function ReviewTable({ reviews, onSelect }: { reviews: Review[]; onSelect: (review: Review) => void }) {
  const { t, i18n } = useTranslation()
  const locale = intlLocale(i18n.resolvedLanguage)
  if (!reviews.length) return <div className="empty-state compact"><div className="empty-icon"><Icon name="inbox" /></div><strong>{t('reviews.nothing')}</strong><p>{t('reviews.empty')}</p></div>
  return <div className="table-scroll"><table><thead><tr><th>{t('reviews.payment')}</th><th>{t('reviews.amount')}</th><th>{t('reviews.risk')}</th><th>{t('reviews.recommendation')}</th><th>{t('reviews.status')}</th><th /></tr></thead><tbody>{reviews.map((review) => <tr key={review.payment_id} onClick={() => onSelect(review)} className="clickable-row"><td><span className="payment-ref">{shortId(review.payment_id)}</span><small>{review.merchant_category}</small></td><td className="amount-cell">{formatMoney(review.amount_cents, review.currency, locale)}</td><td><RiskScore score={review.risk_score} /></td><td><Recommendation value={review.recommendation} /></td><td><StatusBadge value={review.status} /></td><td><button className="row-action" aria-label={t('reviews.open', { id: review.payment_id })}><Icon name="arrow-right" /></button></td></tr>)}</tbody></table></div>
}

function PaymentTable({ payments }: { payments: Payment[] }) {
  const { t, i18n } = useTranslation()
  const locale = intlLocale(i18n.resolvedLanguage)
  if (!payments.length) return <div className="empty-state compact"><div className="empty-icon"><Icon name="arrows" /></div><strong>{t('payments.emptyTitle')}</strong><p>{t('payments.emptyDescription')}</p></div>
  return <div className="table-scroll"><table><thead><tr><th>{t('reviews.payment')}</th><th>{t('payments.account')}</th><th>{t('reviews.amount')}</th><th>{t('reviews.risk')}</th><th>{t('payments.decision')}</th><th>{t('payments.time')}</th></tr></thead><tbody>{payments.map((payment) => <tr key={payment.payment_id}><td><span className="payment-ref">{shortId(payment.payment_id)}</span><small>{payment.merchant_category}</small></td><td className="muted-cell">{shortId(payment.account_id)}</td><td className="amount-cell">{formatMoney(payment.amount_cents, payment.currency, locale)}</td><td><RiskScore score={payment.risk_score} /></td><td><StatusBadge value={payment.status} /></td><td className="muted-cell">{relativeTime(payment.created_at_unix_ms, locale, t('common.justNow'))}</td></tr>)}</tbody></table></div>
}

function RiskScore({ score }: { score: number }) {
  const { i18n } = useTranslation()
  const level = score >= 0.7 ? 'high' : score >= 0.4 ? 'medium' : 'low'
  const formattedScore = new Intl.NumberFormat(intlLocale(i18n.resolvedLanguage), { style: 'percent', maximumFractionDigits: 0 }).format(score)
  return <span className={`risk-score ${level}`}><i />{formattedScore}</span>
}

function Recommendation({ value }: { value: string }) {
  const { t } = useTranslation()
  const label = value === 'approve' ? t('recommendation.approve') : value === 'deny' ? t('recommendation.deny') : value ? t('recommendation.escalate') : t('recommendation.pending')
  return <span className={`recommendation ${value || 'pending'}`}><span />{label}</span>
}

function StatusBadge({ value }: { value: string }) {
  const { t } = useTranslation()
  return <span className={`status-badge ${value.replaceAll('_', '-')}`}><i />{formatStatus(value, t)}</span>
}

function PresetButton({ kind, title, note, icon, onClick }: { kind: keyof typeof presets; title: string; note: string; icon: IconName; onClick: () => void }) {
  return <button className="preset-row" onClick={onClick}><span className={`preset-icon ${kind}`}><Icon name={icon} /></span><span><strong>{title}</strong><small>{note}</small></span><Icon name="arrow-right" /></button>
}

function PaymentModal({ initialPreset, onClose, onSubmit }: { initialPreset: keyof typeof presets; onClose: () => void; onSubmit: (input: { account_id: string; card_fingerprint: string; amount_cents: number; currency: string; merchant_category: string }) => Promise<void> }) {
  const { t } = useTranslation()
  const [preset, setPreset] = useState<keyof typeof presets>(initialPreset)
  const [form, setForm] = useState<PaymentForm>({ ...presets[initialPreset] })
  const [submitting, setSubmitting] = useState(false)
  const [localError, setLocalError] = useState('')
  function choosePreset(value: keyof typeof presets) {
    setPreset(value)
    setForm({ ...presets[value] })
  }
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const amount = Number(form.amount)
    if (!Number.isFinite(amount) || amount <= 0) {
      setLocalError(t('modal.invalidAmount'))
      return
    }
    setSubmitting(true)
    setLocalError('')
    await onSubmit({
      account_id: form.accountId.trim(),
      card_fingerprint: form.cardFingerprint.trim(),
      amount_cents: Math.round(amount * 100),
      currency: form.currency,
      merchant_category: form.merchantCategory.trim(),
    })
    setSubmitting(false)
  }
  return <div className="modal-backdrop" onMouseDown={(event) => event.target === event.currentTarget && onClose()}><section className="payment-modal" role="dialog" aria-modal="true" aria-labelledby="payment-title"><div className="modal-header"><div><span className="eyebrow">{t('modal.eyebrow')}</span><h2 id="payment-title">{t('modal.title')}</h2><p>{t('modal.description')}</p></div><button className="icon-button" onClick={onClose} aria-label={t('modal.close')}><Icon name="close" /></button></div>
    <div className="modal-presets" aria-label={t('quick.title')}>{(['approved', 'denied', 'review'] as const).map((value) => <button key={value} className={preset === value ? 'selected' : ''} onClick={() => choosePreset(value)}>{value === 'approved' ? t('presets.cleanShort') : value === 'denied' ? t('presets.blocklistedShort') : t('presets.manualReviewShort')}</button>)}</div>
    <form onSubmit={(event) => void submit(event)}><div className="form-grid"><label className="field span-two">{t('modal.accountId')}<input required value={form.accountId} onChange={(event) => setForm({ ...form, accountId: event.target.value })} /></label><label className="field span-two">{t('modal.cardFingerprint')}<input required value={form.cardFingerprint} onChange={(event) => setForm({ ...form, cardFingerprint: event.target.value })} /></label><label className="field">{t('modal.amount')}<input required type="number" min="0.01" step="0.01" value={form.amount} onChange={(event) => setForm({ ...form, amount: event.target.value })} /></label><label className="field">{t('modal.currency')}<select value={form.currency} onChange={(event) => setForm({ ...form, currency: event.target.value })}><option>BRL</option><option>USD</option><option>EUR</option></select></label><label className="field span-two">{t('modal.merchantCategory')}<input required value={form.merchantCategory} onChange={(event) => setForm({ ...form, merchantCategory: event.target.value })} /></label></div>{localError && <p className="form-error">{localError}</p>}<div className="modal-footer"><span><Icon name="lock" /> {t('modal.idempotency')}</span><button className="button button-primary" type="submit" disabled={submitting}>{submitting ? <><span className="button-spinner" /> {t('modal.sending')}</> : <><Icon name="bolt" /> {t('modal.authorize')}</>}</button></div></form>
  </section></div>
}

function ReviewDrawer({ review, progress, streamState, onClose, onDecision }: { review: Review; progress: ReviewProgress[]; streamState: ConnectionState; onClose: () => void; onDecision: (decision: ReviewDecision) => Promise<void> }) {
  const { t, i18n } = useTranslation()
  const locale = intlLocale(i18n.resolvedLanguage)
  const [busy, setBusy] = useState(false)
  async function decide(decision: ReviewDecision) {
    setBusy(true)
    await onDecision(decision)
    setBusy(false)
  }
  return <div className="drawer-backdrop" onMouseDown={(event) => event.target === event.currentTarget && onClose()}><aside className="review-drawer" role="dialog" aria-modal="true" aria-labelledby="review-title"><div className="drawer-top"><div><span className="eyebrow">{t('reviews.details')}</span><div className="drawer-title"><h2 id="review-title">{shortId(review.payment_id)}</h2><StatusBadge value={review.status} /></div></div><button className="icon-button" onClick={onClose} aria-label={t('modal.close')}><Icon name="close" /></button></div>
    <div className="drawer-scroll"><div className="case-summary"><span className="case-icon"><Icon name="shield" /></span><div><strong>{t('reviews.flagged')}</strong><p>{review.merchant_category} · {formatMoney(review.amount_cents, review.currency, locale)}</p></div><RiskScore score={review.risk_score} /></div>
    <div className="detail-grid"><Detail label={t('reviews.paymentId')} value={review.payment_id} /><Detail label={t('reviews.account')} value={review.account_id ? shortId(review.account_id) : t('reviews.notProvided')} /><Detail label={t('reviews.recommendation')} value={review.recommendation ? t(`recommendation.${review.recommendation}`, { defaultValue: review.recommendation }) : t('reviews.awaitingInvestigation')} /><Detail label={t('reviews.decisionBy')} value={review.decided_by || t('reviews.notDecided')} /></div>
    <section className="drawer-section"><div className="drawer-section-title"><div><h3>{t('reviews.report')}</h3><span>{t('reviews.automatedAnalysis')}</span></div></div><div className="report-card">{review.report || t('reviews.reportPending')}</div></section>
    <section className="drawer-section"><div className="drawer-section-title"><div><h3>{t('reviews.liveInvestigation')}</h3><span>{t('reviews.investigatorProgress')}</span></div><span className={`stream-pill ${streamState}`}><i />{streamState === 'connected' ? t('activity.live') : streamState === 'connecting' ? t('activity.connecting') : t('activity.reconnecting')}</span></div>{progress.length ? <div className="timeline">{progress.map((item, index) => <div className="timeline-item" key={`${item.at}-${index}`}><span className="timeline-dot" /><div><strong>{item.step.replaceAll('_', ' ')}</strong><p>{item.detail}</p><small>{new Date(item.at).toLocaleTimeString(locale)}</small></div></div>)}</div> : <div className="timeline-empty"><span className="pulse-ring" />{t('reviews.listening')}</div>}</section>
    </div>
    {review.status !== 'closed' && <div className="drawer-actions"><div><span className="eyebrow">{t('reviews.humanDecision')}</span><small>{t('reviews.chooseOutcome')}</small></div><div className="decision-buttons"><button className="button button-secondary" disabled={busy} onClick={() => void decide('denied')}><Icon name="close" /> {t('reviews.deny')}</button><button className="button button-approve" disabled={busy} onClick={() => void decide('approved')}><Icon name="check" /> {t('reviews.approve')}</button></div></div>}
  </aside></div>
}

function Detail({ label, value }: { label: string; value: string }) {
  return <div className="detail-item"><span>{label}</span><strong title={value}>{value}</strong></div>
}

function upsertPayment(items: Payment[], payment: Payment) {
  return [payment, ...items.filter((item) => item.payment_id !== payment.payment_id)].slice(0, 100)
}

function upsertPaymentActivity(items: FeedRow[], payment: Payment) {
  const next = [{
    id: `payment-${payment.payment_id}`,
    kind: 'payment' as const,
    payment,
    occurredAt: payment.created_at_unix_ms || Date.now(),
  }, ...items.filter((row) => row.id !== `payment-${payment.payment_id}`)]
  return next.sort((a, b) => b.occurredAt - a.occurredAt).slice(0, 30)
}

function errorMessage(cause: unknown) {
  if (cause instanceof Error && i18n.exists(`auth.errors.${cause.message}`)) {
    return i18n.t(`auth.errors.${cause.message}`)
  }
  return i18n.t('errors.requestFailed')
}

function formatStatus(value: string, t: TFunction) {
  if (value === 'unknown') return t('common.unknown')
  const key = `status.${value.replaceAll('_', '-')}`
  return t(key, { defaultValue: value.replaceAll('_', ' ').replace(/\b\w/g, (letter) => letter.toUpperCase()) })
}

function formatMoney(cents: number, currency: string, locale: string) {
  if (!/^[A-Z]{3}$/.test(currency)) {
    return `${currency} ${formatNumber(cents / 100, locale)}`
  }
  return new Intl.NumberFormat(locale, { style: 'currency', currency }).format(cents / 100)
}

function formatNumber(value: number, locale: string) {
  return new Intl.NumberFormat(locale).format(value)
}

function intlLocale(language?: string) {
  return language === 'en' ? 'en-US' : 'pt-BR'
}

function shortId(value: string) {
  if (value.length < 15) return value
  return `${value.slice(0, 8)}…${value.slice(-4)}`
}

function relativeTime(timestamp: number, locale: string, justNow: string) {
  if (!timestamp) return i18n.t('common.notAvailable')
  const seconds = Math.max(0, Math.floor((Date.now() - timestamp) / 1000))
  if (seconds < 10) return justNow
  const formatter = new Intl.RelativeTimeFormat(locale, { numeric: 'auto' })
  if (seconds < 60) return formatter.format(-seconds, 'second')
  if (seconds < 3600) return formatter.format(-Math.floor(seconds / 60), 'minute')
  if (seconds < 86400) return formatter.format(-Math.floor(seconds / 3600), 'hour')
  return formatter.format(-Math.floor(seconds / 86400), 'day')
}

type IconName = 'grid' | 'arrows' | 'inbox' | 'chevrons' | 'dots' | 'chevron-right' | 'bell' | 'plus' | 'pulse' | 'check' | 'shield' | 'activity' | 'bolt' | 'arrow-right' | 'spark' | 'close' | 'refresh' | 'lock' | 'alert'

const iconComponents: Record<IconName, LucideIcon> = {
  grid: LayoutDashboard,
  arrows: ArrowDownUp,
  inbox: Inbox,
  chevrons: ChevronDown,
  dots: Ellipsis,
  'chevron-right': ChevronRight,
  bell: Bell,
  plus: Plus,
  pulse: Activity,
  check: Check,
  shield: ShieldCheck,
  activity: Activity,
  bolt: Zap,
  'arrow-right': ArrowRight,
  spark: Sparkles,
  close: X,
  refresh: RefreshCw,
  lock: LockKeyhole,
  alert: CircleAlert,
}

function Icon({ name }: { name: IconName }) {
  const Component = iconComponents[name]
  return <Component className="icon" aria-hidden="true" />
}

export default App
