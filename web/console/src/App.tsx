import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { FormEvent, ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import {
  Activity,
  ArrowDownUp,
  ArrowRight,
  BarChart3,
  Bell,
  Check,
  ChevronRight,
  CircleAlert,
  Copy,
  Ellipsis,
  ExternalLink,
  Gauge,
  Inbox,
  LayoutDashboard,
  LockKeyhole,
  Mail,
  Plus,
  RefreshCw,
  Search,
  ShieldCheck,
  Sparkles,
  UsersRound,
  X,
  Zap,
} from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { isUserFacingReviewProgress, PaymentConsole } from './application/console'
import type { ConnectionState } from './application/console'
import { HttpGatewayAdapter } from './infrastructure/http/HttpGatewayAdapter'
import type { CreateAccountRequest, LedgerAccount, Payment, Review, ReviewDecision, ReviewProgress } from './domain/models'
import { AccountsPage, LedgerAccountModal } from './accounts/LedgerAccounts'
import { ThemeToggle } from './theme/ThemeProvider'
import { LanguageSelector } from './LanguageSelector'
import i18n from './i18n'
import type { TFunction } from 'i18next'
import { AccountModal } from './auth/AccountModal'
import { AuthProvider } from './auth/AuthContext'
import { useAuth } from './auth/context'
import { AuthScreen } from './auth/AuthScreen'

const gateway = new PaymentConsole(new HttpGatewayAdapter())

type Section = 'overview' | 'payments' | 'reviews' | 'accounts'
type PaymentFilter = 'all' | 'approved' | 'denied' | 'manual_review'
type ReviewFilter = 'all' | 'open' | 'closed'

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

const uuidPattern = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i

const presets = {
  approved: {
    accountId: '',
    cardFingerprint: 'fp_demo_ok',
    amount: '50.00',
    currency: 'BRL',
    merchantCategory: 'electronics',
  },
  denied: {
    accountId: '',
    cardFingerprint: 'fp_stolen_card_001',
    amount: '50.00',
    currency: 'BRL',
    merchantCategory: 'electronics',
  },
  review: {
    accountId: '',
    cardFingerprint: 'fp_demo_review',
    amount: '1500.00',
    currency: 'BRL',
    merchantCategory: 'gift_cards',
  },
} as const

function App() {
  return (
    <AuthProvider>
      <ErrorBoundary><AuthGate /></ErrorBoundary>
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
  const isLocalHost = window.location.hostname === 'localhost' || window.location.hostname === '127.0.0.1'

  const [section, setSection] = useState<Section>('overview')
  const [health, setHealth] = useState<'checking' | 'online' | 'offline'>('checking')
  const [feedState, setFeedState] = useState<ConnectionState>('connecting')
  const [payments, setPayments] = useState<Payment[]>([])
  const [reviews, setReviews] = useState<Review[]>([])
  const [accounts, setAccounts] = useState<LedgerAccount[]>([])
  const [activity, setActivity] = useState<FeedRow[]>([])
  const [paymentsLoading, setPaymentsLoading] = useState(false)
  const [reviewsLoading, setReviewsLoading] = useState(false)
  const [accountsLoading, setAccountsLoading] = useState(false)
  const [offline, setOffline] = useState(false)
  const [selectedReviewId, setSelectedReviewId] = useState<string | null>(null)
  const [selectedPayment, setSelectedPayment] = useState<Payment | null>(null)
  const [isPaymentModalOpen, setPaymentModalOpen] = useState(false)
  const [isLedgerAccountModalOpen, setLedgerAccountModalOpen] = useState(false)
  const [isAccountModalOpen, setAccountModalOpen] = useState(false)
  const [isNotificationsOpen, setNotificationsOpen] = useState(false)
  const [paymentPreset, setPaymentPreset] = useState<keyof typeof presets>('approved')
  const [greetingPeriod] = useState<'morning' | 'afternoon' | 'evening'>(() => {
    const hour = new Date().getHours()
    return hour < 12 ? 'morning' : hour < 18 ? 'afternoon' : 'evening'
  })
  const [paymentFilter, setPaymentFilter] = useState<PaymentFilter>('all')
  const [paymentSearch, setPaymentSearch] = useState('')
  const [reviewFilter, setReviewFilter] = useState<ReviewFilter>('all')
  const [reviewSearch, setReviewSearch] = useState('')
  const [notice, setNotice] = useState('')
  const [error, setError] = useState('')

  const notificationsRef = useRef<HTMLDivElement>(null)

  const refreshPayments = useCallback(async () => {
    const result = await gateway.recentPayments()
    setPayments(result)
    setActivity((current) => {
      const historicalRows = result.map((payment) => ({
        id: `payment-${payment.payment_id}`,
        kind: 'payment' as const,
        payment,
        progress: current.find((row) => row.progress?.payment_id === payment.payment_id)?.progress,
        occurredAt: payment.created_at_unix_ms,
      }))
      const livePayments = current.filter(
        (row) => row.kind === 'payment' && row.payment && !result.some((item) => item.payment_id === row.payment?.payment_id),
      )
      const pendingReviewRows = current.filter(
        (row) => row.kind === 'review' && row.progress && !result.some((payment) => payment.payment_id === row.progress?.payment_id),
      )
      return [...livePayments, ...historicalRows, ...pendingReviewRows].sort((a, b) => b.occurredAt - a.occurredAt).slice(0, 30)
    })
  }, [])

  const refreshReviews = useCallback(async () => {
    setReviews(await gateway.listReviews())
  }, [])

  const refreshAccounts = useCallback(async () => {
    setAccountsLoading(true)
    try {
      setAccounts(await gateway.listAccounts())
    } finally {
      setAccountsLoading(false)
    }
  }, [])

  useEffect(() => {
    let active = true
    const checkHealth = () => {
      void gateway.health().then(
        () => active && setHealth('online'),
        () => active && setHealth('offline'),
      )
    }

    const initialLoad = window.setTimeout(async () => {
      try {
        setPaymentsLoading(true)
        setReviewsLoading(true)
        await Promise.all([refreshPayments(), refreshReviews(), refreshAccounts()])
      } catch (cause: unknown) {
        if (active) setError(errorMessage(cause))
      } finally {
        if (active) {
          setPaymentsLoading(false)
          setReviewsLoading(false)
        }
      }
      checkHealth()
    }, 0)

    const healthInterval = window.setInterval(checkHealth, 30_000)

    const unsubscribe = gateway.subscribeToFeed(
      (event) => {
        if (event.kind === 'payment') {
          setPayments((current) => upsertPayment(current, event.payment))
          setActivity((current) => upsertPaymentActivity(current, event.payment))
        } else if (event.kind === 'review') {
          if (isUserFacingReviewProgress(event.progress)) {
              setActivity((current) => upsertReviewProgress(current, event.progress))
          }
        } else {
          setError(event.message)
          setOffline(true)
        }
        void refreshReviews().catch((cause: unknown) => setError(errorMessage(cause)))
      },
      (state) => {
        setFeedState(state)
        setOffline(state === 'disconnected')
      },
    )
    return () => {
      active = false
      window.clearTimeout(initialLoad)
      window.clearInterval(healthInterval)
      unsubscribe()
    }
  }, [refreshAccounts, refreshPayments, refreshReviews])

  useEffect(() => {
    if (!isNotificationsOpen) return
    function handleOutsideClick(event: MouseEvent) {
      if (notificationsRef.current && !notificationsRef.current.contains(event.target as Node)) {
        setNotificationsOpen(false)
      }
    }
    function handleEscape(event: KeyboardEvent) {
      if (event.key === 'Escape') setNotificationsOpen(false)
    }
    document.addEventListener('mousedown', handleOutsideClick)
    document.addEventListener('keydown', handleEscape)
    return () => {
      document.removeEventListener('mousedown', handleOutsideClick)
      document.removeEventListener('keydown', handleEscape)
    }
  }, [isNotificationsOpen])

  useEffect(() => {
    function handleKeyDown(event: KeyboardEvent) {
      // Ignore shortcuts when typing in an input
      if (event.target instanceof HTMLInputElement || event.target instanceof HTMLSelectElement || event.target instanceof HTMLTextAreaElement) {
        return
      }
      if (event.key === 'n' || event.key === 'N') {
        openPaymentModal()
      }
      if (event.key === '/') {
        event.preventDefault()
        const searchInput = document.querySelector('.search-input') as HTMLInputElement | null
        searchInput?.focus()
      }
    }
    window.addEventListener('keydown', handleKeyDown)
    return () => window.removeEventListener('keydown', handleKeyDown)
  }, [])

  useEffect(() => {
    if (!notice && !error) return
    const timer = window.setTimeout(() => {
      setNotice('')
      setError('')
    }, 5500)
    return () => window.clearTimeout(timer)
  }, [notice, error])

  const openReviews = useMemo(
    () => reviews.filter((review) => review.status !== 'closed' && !review.decision),
    [reviews],
  )

  const selectedReview = useMemo(
    () => (selectedReviewId ? reviews.find((review) => review.payment_id === selectedReviewId) || null : null),
    [reviews, selectedReviewId],
  )

  const selectedReviewPayment = useMemo(
    () => (selectedReview ? payments.find((payment) => payment.payment_id === selectedReview.payment_id) : undefined),
    [payments, selectedReview],
  )

  const enrichedSelectedReview = useMemo(() => {
    if (!selectedReview) return null
    if (selectedReview.account_id || !selectedReviewPayment?.account_id) return selectedReview
    return { ...selectedReview, account_id: selectedReviewPayment.account_id }
  }, [selectedReview, selectedReviewPayment])

  const filteredPayments = useMemo(() => {
    const query = paymentSearch.trim().toLowerCase()
    return payments.filter((payment) => {
      if (paymentFilter !== 'all' && payment.status !== paymentFilter) return false
      if (!query) return true
      return (
        payment.payment_id.toLowerCase().includes(query)
        || payment.account_id.toLowerCase().includes(query)
        || payment.merchant_category.toLowerCase().includes(query)
        || payment.reasons.some((reason) => reason.toLowerCase().includes(query))
      )
    })
  }, [payments, paymentFilter, paymentSearch])

  const filteredReviews = useMemo(() => {
    const query = reviewSearch.trim().toLowerCase()
    return reviews.filter((review) => {
      if (reviewFilter === 'open' && review.status === 'closed') return false
      if (reviewFilter === 'closed' && review.status !== 'closed') return false
      if (!query) return true
      return (
        review.payment_id.toLowerCase().includes(query)
        || review.merchant_category.toLowerCase().includes(query)
        || review.recommendation.toLowerCase().includes(query)
      )
    })
  }, [reviews, reviewFilter, reviewSearch])

  async function handleCreatePayment(input: {
    account_id: string
    card_fingerprint: string
    amount_cents: number
    currency: string
    merchant_category: string
  }) {
    setError('')
    const result = await gateway.createPayment(input)
    setNotice(`${t('activity.payment', { status: formatStatus(result.status, t) })} ${shortId(result.payment_id)}`)
    setPaymentModalOpen(false)
    await Promise.all([refreshPayments(), refreshReviews(), refreshAccounts()])
  }

  async function handleCreateLedgerAccount(request: CreateAccountRequest) {
    const created = await gateway.createAccount(request)
    setAccounts((current) => [created, ...current.filter((account) => account.account_id !== created.account_id)].slice(0, 100))
    setLedgerAccountModalOpen(false)
    setSection('accounts')
    setNotice(t('accounts.createdMessage', { name: created.owner_name }))
  }

  async function handleDecision(decision: ReviewDecision) {
    if (!selectedReview) return
    setError('')
    const paymentId = selectedReview.payment_id
    const operatorName = user ? `${user.first_name} ${user.last_name}`.trim() : 'operator'
    await gateway.decideReview(paymentId, decision, operatorName)
    setNotice(t(decision === 'approved' ? 'reviews.decisionApproved' : 'reviews.decisionDenied', { id: shortId(paymentId) }))
    setReviews((current) => current.filter((review) => review.payment_id !== paymentId))
    setSelectedReviewId(null)
    setNotificationsOpen(false)
    void Promise.all([refreshPayments(), refreshReviews()]).catch((cause: unknown) => setError(errorMessage(cause)))
  }

  const sectionTitle = section === 'overview' ? t('sections.overview') : section === 'payments' ? t('sections.payments') : section === 'reviews' ? t('sections.reviews') : t('sections.accounts')
  const operatorGreeting = useMemo(() => {
    const key = greetingPeriod === 'morning' ? 'page.greetingMorning' : greetingPeriod === 'afternoon' ? 'page.greetingAfternoon' : 'page.greetingEvening'
    const name = user?.first_name?.trim() || t('page.operatorFallback')
    return t(key, { name })
  }, [greetingPeriod, t, user?.first_name])

  function openPaymentModal(preset: keyof typeof presets = 'approved') {
    setPaymentPreset(preset)
    setPaymentModalOpen(true)
  }

  function openLedgerAccountFromPayment() {
    setPaymentModalOpen(false)
    setSection('accounts')
    setLedgerAccountModalOpen(true)
  }

  return (
    <div className="app-shell">
      <aside className="sidebar">
        <a className="brand" href="#" onClick={(event) => { event.preventDefault(); setSection('overview') }}>
          <span className="brand-mark"><span /><span /><span /><span /></span>
          <span className="brand-copy"><strong>Flowstate</strong><small>{t('app.brandSubtitle')}</small></span>
        </a>
        <div className="workspace-label">{t('app.workspace')}</div>
        <div className="workspace-switch">
          <span className="workspace-avatar">P</span>
          <span><strong>{t('app.paymentsWorkspace')}</strong><small>{t('app.simulator')}</small></span>
        </div>
        <div className="nav-label">{t('app.operations')}</div>
        <nav className="nav-list" aria-label={t('navigation.label')}>
          <NavButton label={t('navigation.overview')} active={section === 'overview'} icon="grid" onClick={() => setSection('overview')}>{t('navigation.overview')}</NavButton>
          <NavButton label={t('navigation.payments')} active={section === 'payments'} icon="arrows" onClick={() => setSection('payments')}>{t('navigation.payments')}<span className="nav-count">{formatNumber(payments.length, locale)}</span></NavButton>
          <NavButton label={t('navigation.reviews')} active={section === 'reviews'} icon="inbox" onClick={() => setSection('reviews')}>{t('navigation.reviews')}<span className="nav-count alert-count">{formatNumber(openReviews.length, locale)}</span></NavButton>
          <NavButton label={t('navigation.accounts')} active={section === 'accounts'} icon="users" onClick={() => setSection('accounts')}>{t('navigation.accounts')}<span className="nav-count">{formatNumber(accounts.length, locale)}</span></NavButton>
        </nav>

        <div className="observability-section">
          <div className="nav-label">{t('app.observability')}</div>
          <div className="observability-links">
            <a className="obs-link" href="http://localhost:3000/d/payment-processor" target="_blank" rel="noopener noreferrer">
              <span className="obs-link-left"><BarChart3 className="icon" aria-hidden="true" />{t('app.grafana')}</span>
              <ExternalLink size={12} aria-hidden="true" />
            </a>
            <a className="obs-link" href="http://localhost:9090" target="_blank" rel="noopener noreferrer">
              <span className="obs-link-left"><Gauge className="icon" aria-hidden="true" />{t('app.prometheus')}</span>
              <ExternalLink size={12} aria-hidden="true" />
            </a>
            {isLocalHost && (
              <a className="obs-link" href="http://localhost:8025" target="_blank" rel="noopener noreferrer">
                <span className="obs-link-left"><Mail className="icon" aria-hidden="true" />{t('app.mailpit')}</span>
                <ExternalLink size={12} aria-hidden="true" />
              </a>
            )}
          </div>
        </div>

        <div className="sidebar-bottom">
          <div className="system-card">
            <div className="system-card-top">
              <span className={`status-dot ${health}`} />
              <strong>{t('app.gateway')}</strong>
              <span className={`system-status ${health === 'offline' ? 'offline' : ''}`}>
                {health === 'online' ? t('app.operational') : health === 'offline' ? t('app.offline') : t('app.checking')}
              </span>
            </div>
            <div className="system-card-line"><span>{t('app.api')}</span><span>{t('app.proxyRoute')}</span></div>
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
          <div className="topbar-actions">
            <span className="env-badge"><span /> {t('app.localEnvironment')}</span>
            <div className="notifications-wrap" ref={notificationsRef}>
              <button
                className="icon-button notifications-button"
                aria-label={t('app.notifications')}
                aria-expanded={isNotificationsOpen}
                onClick={() => setNotificationsOpen((open) => !open)}
              >
                <Icon name="bell" />
                {openReviews.length > 0 && <span className="notif-badge">{openReviews.length}</span>}
              </button>
              {isNotificationsOpen && (
                <div className="notifications-popover" role="region" aria-label={t('app.notifications')}>
                  <div className="notifications-popover-head">
                    <span>{openReviews.length > 0 ? t('app.pendingReviewsNotice', { count: openReviews.length }) : t('app.notifications')}</span>
                    <button
                      type="button"
                      className="text-button"
                      onClick={() => { setNotificationsOpen(false); setSection('reviews') }}
                    >
                      {t('app.openReviewQueue')}
                    </button>
                  </div>
                  {openReviews.length === 0 ? (
                    <p className="notifications-empty">{t('app.noNotifications')}</p>
                  ) : (
                    <div className="notifications-list">
                      {openReviews.slice(0, 5).map((rv) => (
                        <button
                          key={rv.payment_id}
                          type="button"
                          className="notification-item"
                          onClick={() => {
                            setNotificationsOpen(false)
                            setSelectedReviewId(rv.payment_id)
                          }}
                        >
                          <span>
                            <strong>{shortId(rv.payment_id)}</strong>
                            <small>{rv.merchant_category} · {formatMoney(rv.amount_cents, rv.currency, locale)}</small>
                          </span>
                          <StatusBadge value={rv.status} />
                        </button>
                      ))}
                    </div>
                  )}
                </div>
              )}
            </div>
            <LanguageSelector />
            <ThemeToggle />
            <button className="avatar-small account-avatar" type="button" aria-label={t('account.open', { name: `${user?.first_name} ${user?.last_name}` })} onClick={() => setAccountModalOpen(true)}>{userInitials(user?.first_name || '', user?.last_name || '')}</button>
          </div>
        </header>

        {offline && (
          <div className="offline-banner" role="alert">
            <span className="offline-icon"><Icon name="alert" /></span>
            <span>{t('app.offline')}</span>
            <button className="button button-secondary" type="button" onClick={() => { setOffline(false); void refreshPayments().catch(() => {}); void refreshReviews().catch(() => {}) }}>
              {t('app.retry')}
            </button>
          </div>
        )}

        <div className="page-content">
          <div className="page-heading">
            <div><div className="eyebrow"><span className="eyebrow-line" /> {t('app.paymentControlCenter')}</div><h1>{section === 'overview' ? operatorGreeting : sectionTitle}<span className="heading-period">.</span></h1><p>{section === 'overview' ? t('page.overviewDescription') : section === 'payments' ? t('page.paymentsDescription') : section === 'reviews' ? t('page.reviewsDescription') : t('page.accountsDescription')}</p></div>
            {section === 'accounts' ? (
              <button className="button button-primary" type="button" onClick={() => setLedgerAccountModalOpen(true)}><Icon name="plus" /> {t('accounts.new')}</button>
            ) : (
              <button className="button button-primary" type="button" onClick={() => openPaymentModal()}><Icon name="plus" /> {t('page.newPayment')}</button>
            )}
          </div>

          {section !== 'accounts' && <section className="stats-grid" aria-label={t('stats.label')}>
            {paymentsLoading || reviewsLoading ? (
              <div className="skeleton-row">
                <div className="skeleton skeleton-stat" />
                <div className="skeleton skeleton-stat" />
                <div className="skeleton skeleton-stat" />
                <div className="skeleton skeleton-stat" />
              </div>
            ) : (
              <>
                <StatCard label={t('stats.observed')} value={formatNumber(payments.length, locale)} detail={t('stats.recentActivity')} icon="pulse" tone="blue" />
                <StatCard label={t('stats.approved')} value={formatNumber(payments.filter((payment) => payment.status === 'approved').length, locale)} detail={t('stats.authorized')} icon="check" tone="green" />
                <StatCard label={t('stats.manualReview')} value={formatNumber(openReviews.length, locale)} detail={openReviews.length ? t('stats.casesNeedAttention') : t('stats.noCasesWaiting')} icon="shield" tone="amber" />
                <StatCard label={t('stats.liveStream')} value={feedState === 'connected' ? t('stats.live') : t('stats.paused')} detail={feedState === 'connected' ? t('stats.receivingEvents') : t('stats.reconnecting')} icon="activity" tone={feedState === 'connected' ? 'green' : 'slate'} />
              </>
            )}
          </section>}

          {section !== 'reviews' && section !== 'accounts' && (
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

          {section !== 'payments' && section !== 'accounts' && (
            <section className="panel review-panel">
              <PanelHeading
                title={t('reviews.title')}
                subtitle={t('reviews.subtitle')}
                action={section === 'overview' ? <button className="text-button" onClick={() => setSection('reviews')}>{t('reviews.viewAll')} <Icon name="arrow-right" /></button> : undefined}
              />
              {section === 'reviews' && (
                <div className="table-controls">
                  <div className="filter-pills">
                    {(['all', 'open', 'closed'] as const).map((filter) => (
                      <button
                        key={filter}
                        type="button"
                        className={`filter-pill ${reviewFilter === filter ? 'active' : ''}`}
                        onClick={() => setReviewFilter(filter)}
                      >
                        {filter === 'all' ? t('reviews.filterAll') : filter === 'open' ? t('reviews.filterOpen') : t('reviews.filterClosed')}
                      </button>
                    ))}
                  </div>
                  <div className="search-input-wrap">
                    <Search className="icon" aria-hidden="true" />
                    <input
                      className="search-input"
                      type="search"
                      value={reviewSearch}
                      onChange={(event) => setReviewSearch(event.target.value)}
                      placeholder={t('reviews.searchPlaceholder')}
                      aria-label={t('reviews.searchPlaceholder')}
                    />
                  </div>
                </div>
              )}
              <ReviewTable
                reviews={section === 'overview' ? reviews.slice(0, 5) : filteredReviews}
                hasAnyReviews={reviews.length > 0}
                onSelect={(review) => setSelectedReviewId(review.payment_id)}
                onCreate={() => openPaymentModal()}
              />
            </section>
          )}

          {section === 'payments' && (
            <section className="panel payments-panel">
              <PanelHeading
                title={t('payments.title')}
                subtitle={t('payments.subtitle')}
                action={<button className="text-button" onClick={() => void refreshPayments().catch((cause: unknown) => setError(errorMessage(cause)))}><Icon name="refresh" /> {t('payments.refresh')}</button>}
              />
              <div className="table-controls">
                <div className="filter-pills">
                  {(['all', 'approved', 'denied', 'manual_review'] as const).map((filter) => (
                    <button
                      key={filter}
                      type="button"
                      className={`filter-pill ${paymentFilter === filter ? 'active' : ''}`}
                      onClick={() => setPaymentFilter(filter)}
                    >
                      {filter === 'all' ? t('payments.filterAll') : formatStatus(filter, t)}
                    </button>
                  ))}
                </div>
                <div className="search-input-wrap">
                  <Search className="icon" aria-hidden="true" />
                  <input
                    className="search-input"
                    type="search"
                    value={paymentSearch}
                    onChange={(event) => setPaymentSearch(event.target.value)}
                    placeholder={t('payments.searchPlaceholder')}
                    aria-label={t('payments.searchPlaceholder')}
                  />
                </div>
              </div>
              <PaymentTable
                payments={filteredPayments}
                hasAnyPayments={payments.length > 0}
                onSelect={setSelectedPayment}
                onCreate={() => openPaymentModal()}
              />
            </section>
          )}

          {section === 'accounts' && (
            <AccountsPage accounts={accounts} loading={accountsLoading} onCreate={() => setLedgerAccountModalOpen(true)} />
          )}
        </div>
        <footer className="footer"><span>{t('app.footer')}</span><span>{t('app.gatewayConnection')} <i className={`status-dot ${health}`} /></span></footer>
      </main>

      {isPaymentModalOpen && (
        <PaymentModal
          initialPreset={paymentPreset}
          accounts={accounts}
          onClose={() => setPaymentModalOpen(false)}
          onSubmit={handleCreatePayment}
          onManageAccounts={openLedgerAccountFromPayment}
        />
      )}
      {isLedgerAccountModalOpen && (
        <LedgerAccountModal
          onClose={() => setLedgerAccountModalOpen(false)}
          onSubmit={handleCreateLedgerAccount}
        />
      )}
      {selectedPayment && (
        <PaymentDetailModal
          payment={selectedPayment}
          onClose={() => setSelectedPayment(null)}
        />
      )}
      {isAccountModalOpen && user && <AccountModal user={user} onClose={() => setAccountModalOpen(false)} />}
      {enrichedSelectedReview && (
        <ReviewDrawer
          review={enrichedSelectedReview}
          reasons={selectedReviewPayment?.reasons}
          onClose={() => setSelectedReviewId(null)}
          onDecision={handleDecision}
        />
      )}
      {(notice || error) && (
        <div className={`toast ${error ? 'toast-error' : ''}`} role="status">
          <span className="toast-icon"><Icon name={error ? 'alert' : 'check'} /></span>
          <span>{error || notice}</span>
          <button aria-label={t('app.dismissNotification')} onClick={() => { setNotice(''); setError('') }}><Icon name="close" /></button>
        </div>
      )}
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
  const paymentRows = rows.filter((row) => row.kind === 'payment' && row.payment)
  if (!paymentRows.length) return <div className="empty-state"><div className="empty-icon"><Icon name="activity" /></div><strong>{t('activity.waiting')}</strong><p>{t('activity.empty')}</p></div>
  return <div className="activity-list">{paymentRows.slice(0, 9).map((row) => {
    const payment = row.payment
    const review = row.progress
    return <article className="activity-row" key={row.id}><div className={`activity-icon ${payment?.status || 'unknown'}`}><Icon name={payment?.status === 'approved' ? 'check' : payment?.status === 'denied' ? 'close' : 'shield'} /></div><div className="activity-copy"><strong>{t('activity.payment', { status: formatStatus(payment?.status || 'unknown', t) })}</strong><span>{`${shortId(payment?.payment_id || '')} · ${payment?.merchant_category || t('activity.paymentCategory')}`}</span></div><div className="activity-meta"><strong className="activity-meta-value">{payment ? formatMoney(payment.amount_cents, payment.currency, locale) : t('activity.reviewEvent')}{review && <span className="activity-progress-inline">{reviewActivityLabel(review.step, t)}</span>}</strong><span>{relativeTime(row.occurredAt, locale, t('common.justNow'))}</span></div></article>
  })}</div>
}

function reviewActivityLabel(step: string, t: TFunction) {
  return step === 'investigation_started'
    ? t('activity.investigationStarted')
    : step === 'investigation_completed'
      ? t('activity.investigationCompleted')
      : t('activity.investigationUpdated')
}

function ReviewTable({ reviews, hasAnyReviews, onSelect, onCreate }: { reviews: Review[]; hasAnyReviews: boolean; onSelect: (review: Review) => void; onCreate?: () => void }) {
  const { t, i18n } = useTranslation()
  const locale = intlLocale(i18n.resolvedLanguage)
  if (!reviews.length) {
    return (
      <div className="empty-state compact">
        <div className="empty-icon"><Icon name="inbox" /></div>
        <strong>{hasAnyReviews ? t('reviews.noMatchesTitle') : t('reviews.nothing')}</strong>
        <p>{hasAnyReviews ? t('reviews.noMatchesDescription') : t('reviews.empty')}</p>
        {onCreate && (
          <button className="button button-primary" type="button" onClick={onCreate}>
            <Icon name="plus" /> {t('page.newPayment')}
          </button>
        )}
      </div>
    )
  }
  return <div className="table-scroll"><table><thead><tr><th>{t('reviews.payment')}</th><th>{t('reviews.account')}</th><th>{t('reviews.amount')}</th><th>{t('reviews.risk')}</th><th>{t('reviews.recommendation')}</th><th>{t('reviews.status')}</th><th /></tr></thead><tbody>{reviews.map((review) => <tr key={review.payment_id} onClick={() => onSelect(review)} className="clickable-row"><td><span className="payment-ref">{shortId(review.payment_id)}</span><small>{review.merchant_category}</small></td><td className="review-account-cell" title={review.account_id || ''}><span>{review.account_name || (review.account_id ? shortId(review.account_id) : t('reviews.notProvided'))}</span>{review.account_name && review.account_id && <small>{shortId(review.account_id)}</small>}</td><td className="amount-cell">{formatMoney(review.amount_cents, review.currency, locale)}</td><td><RiskScore score={review.risk_score} /></td><td><Recommendation value={review.recommendation} /></td><td><StatusBadge value={review.status} /></td><td><button className="row-action" aria-label={t('reviews.open', { id: review.payment_id })}><Icon name="arrow-right" /></button></td></tr>)}</tbody></table></div>
}

function PaymentTable({ payments, hasAnyPayments, onSelect, onCreate }: { payments: Payment[]; hasAnyPayments: boolean; onSelect: (payment: Payment) => void; onCreate?: () => void }) {
  const { t, i18n } = useTranslation()
  const locale = intlLocale(i18n.resolvedLanguage)
  if (!payments.length) {
    return (
      <div className="empty-state compact">
        <div className="empty-icon"><Icon name="arrows" /></div>
        <strong>{hasAnyPayments ? t('payments.noMatchesTitle') : t('payments.emptyTitle')}</strong>
        <p>{hasAnyPayments ? t('payments.noMatchesDescription') : t('payments.emptyDescription')}</p>
        {onCreate && (
          <button className="button button-primary" type="button" onClick={onCreate}>
            <Icon name="plus" /> {t('page.newPayment')}
          </button>
        )}
      </div>
    )
  }
  return (
    <div className="table-scroll">
      <table>
        <thead>
          <tr>
            <th>{t('reviews.payment')}</th>
            <th>{t('payments.account')}</th>
            <th>{t('reviews.amount')}</th>
            <th>{t('reviews.risk')}</th>
            <th>{t('payments.reasons')}</th>
            <th>{t('payments.decision')}</th>
            <th>{t('payments.time')}</th>
          </tr>
        </thead>
        <tbody>
          {payments.map((payment) => (
            <tr key={payment.payment_id} className="clickable-row" onClick={() => onSelect(payment)}>
              <td><span className="payment-ref">{shortId(payment.payment_id)}</span><small>{payment.merchant_category}</small></td>
              <td className="muted-cell" title={payment.account_id}>{shortId(payment.account_id)}</td>
              <td className="amount-cell">{formatMoney(payment.amount_cents, payment.currency, locale)}</td>
              <td><RiskScore score={payment.risk_score} /></td>
              <td>
                <div className="reason-tags">
                  {payment.reasons.length ? payment.reasons.slice(0, 2).map((reason) => (
                    <span className="reason-pill" key={reason}>{reason}</span>
                  )) : <span className="muted-cell">{t('common.notAvailable')}</span>}
                </div>
              </td>
              <td><StatusBadge value={payment.status} /></td>
              <td className="muted-cell">{relativeTime(payment.created_at_unix_ms, locale, t('common.justNow'))}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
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

function PaymentModal({
  initialPreset,
  accounts,
  onClose,
  onSubmit,
  onManageAccounts,
}: {
  initialPreset: keyof typeof presets
  accounts: LedgerAccount[]
  onClose: () => void
  onSubmit: (input: { account_id: string; card_fingerprint: string; amount_cents: number; currency: string; merchant_category: string }) => Promise<void>
  onManageAccounts: () => void
}) {
  const { t } = useTranslation()
  const [preset, setPreset] = useState<keyof typeof presets>(initialPreset)
  const [form, setForm] = useState<PaymentForm>(() => ({ ...presets[initialPreset], accountId: accounts[0]?.account_id || '' }))
  const [submitting, setSubmitting] = useState(false)
  const [localError, setLocalError] = useState('')
  const [lastInput, setLastInput] = useState<{ account_id: string; card_fingerprint: string; amount_cents: number; currency: string; merchant_category: string } | null>(null)

  useEffect(() => {
    function handleKeyDown(event: KeyboardEvent) {
      if (event.key === 'Escape' && !submitting) onClose()
    }
    window.addEventListener('keydown', handleKeyDown)
    return () => window.removeEventListener('keydown', handleKeyDown)
  }, [onClose, submitting])

  function choosePreset(value: keyof typeof presets) {
    setPreset(value)
    setForm({ ...presets[value], accountId: form.accountId || accounts[0]?.account_id || '' })
    setLocalError('')
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const accountId = form.accountId.trim()
    if (!uuidPattern.test(accountId)) {
      setLocalError(t('modal.invalidUuid'))
      return
    }
    const amount = Number(form.amount)
    if (!Number.isFinite(amount) || amount <= 0) {
      setLocalError(t('modal.invalidAmount'))
      return
    }
    setSubmitting(true)
    setLocalError('')
    const input = {
      account_id: accountId,
      card_fingerprint: form.cardFingerprint.trim(),
      amount_cents: Math.round(amount * 100),
      currency: form.currency,
      merchant_category: form.merchantCategory.trim(),
    }
    setLastInput(input)
    try {
      await onSubmit(input)
    } catch (cause) {
      setLocalError(errorMessage(cause))
    } finally {
      setSubmitting(false)
    }
  }

  async function retry() {
    if (!lastInput) return
    setSubmitting(true)
    setLocalError('')
    try {
      await onSubmit(lastInput)
    } catch (cause) {
      setLocalError(errorMessage(cause))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <div className="modal-backdrop" onMouseDown={(event) => event.target === event.currentTarget && !submitting && onClose()}>
      <section className="payment-modal" role="dialog" aria-modal="true" aria-labelledby="payment-title">
        <div className="modal-header">
          <div>
            <span className="eyebrow">{t('modal.eyebrow')}</span>
            <h2 id="payment-title">{t('modal.title')}</h2>
            <p>{t('modal.description')}</p>
          </div>
          <button className="icon-button" onClick={onClose} disabled={submitting} aria-label={t('modal.close')}><Icon name="close" /></button>
        </div>

        <div className="modal-presets" aria-label={t('quick.title')}>
          {(['approved', 'denied', 'review'] as const).map((value) => (
            <button key={value} type="button" className={preset === value ? 'selected' : ''} onClick={() => choosePreset(value)}>
              {value === 'approved' ? t('presets.cleanShort') : value === 'denied' ? t('presets.blocklistedShort') : t('presets.manualReviewShort')}
            </button>
          ))}
        </div>

        <form onSubmit={(event) => void submit(event)}>
          <div className="form-grid">
            <label className="field span-two">
              {t('modal.accountId')}
              <input
                required
                placeholder={t('modal.accountPlaceholder')}
                maxLength={36}
                value={form.accountId}
                onChange={(event) => setForm({ ...form, accountId: event.target.value })}
              />
              <span className="account-id-guidance">
                <small className="field-hint">{t('modal.accountFormatHint')}</small>
                <small className="account-character-count">
                  {t('modal.accountCharacterCount', { count: form.accountId.length })}
                </small>
              </span>
            </label>

            <div className="account-chooser span-two">
              <div className="account-chooser-heading">
                <strong>{t('modal.registeredAccounts')}</strong>
                <button className="text-button" type="button" onClick={onManageAccounts}>{t('modal.manageAccounts')}</button>
              </div>
              {accounts.length ? (
                <div className="account-choice-list">
                  {accounts.map((account) => (
                    <button
                      key={account.account_id}
                      type="button"
                      className={`account-choice ${form.accountId === account.account_id ? 'selected' : ''}`}
                      onClick={() => setForm({ ...form, accountId: account.account_id })}
                      title={account.account_id}
                    >
                      <span>{account.owner_name}</span><small>{account.currency} · …{account.account_id.slice(-4)}</small>
                    </button>
                  ))}
                </div>
              ) : (
                <p className="account-chooser-empty">{t('modal.noRegisteredAccounts')}</p>
              )}
            </div>

            <label className="field span-two">
              {t('modal.cardFingerprint')}
              <input required value={form.cardFingerprint} onChange={(event) => setForm({ ...form, cardFingerprint: event.target.value })} />
            </label>

            <label className="field">
              {t('modal.amount')}
              <input required type="number" min="0.01" step="0.01" value={form.amount} onChange={(event) => setForm({ ...form, amount: event.target.value })} />
            </label>

            <label className="field">
              {t('modal.currency')}
              <select value={form.currency} onChange={(event) => setForm({ ...form, currency: event.target.value })}>
                <option>BRL</option>
                <option>USD</option>
                <option>EUR</option>
              </select>
            </label>

            <label className="field span-two">
              {t('modal.merchantCategory')}
              <select
                required
                value={form.merchantCategory}
                onChange={(event) => setForm({ ...form, merchantCategory: event.target.value })}
              >
                <option value="electronics">{t('modal.categories.electronics')}</option>
                <option value="gift_cards">{t('modal.categories.giftCards')}</option>
                <option value="groceries">{t('modal.categories.groceries')}</option>
                <option value="travel">{t('modal.categories.travel')}</option>
                <option value="digital_goods">{t('modal.categories.digitalGoods')}</option>
              </select>
            </label>
          </div>

          {localError && (
            <div className="form-error-wrap" role="alert">
              <p className="form-error">{localError}</p>
              {lastInput && (
                <button type="button" className="button button-secondary" onClick={retry} disabled={submitting}>
                  <Icon name="refresh-cw" /> {t('modal.retry')}
                </button>
              )}
            </div>
          )}

          <div className="modal-footer">
            <span><Icon name="lock" /> {t('modal.idempotency')}</span>
            <button className="button button-primary" type="submit" disabled={submitting}>
              {submitting ? <><span className="button-spinner" /> {t('modal.sending')}</> : <><Icon name="bolt" /> {t('modal.authorize')}</>}
            </button>
          </div>
        </form>
      </section>
    </div>
  )
}

function PaymentDetailModal({ payment, onClose }: { payment: Payment; onClose: () => void }) {
  const { t, i18n } = useTranslation()
  const locale = intlLocale(i18n.resolvedLanguage)
  const [copied, setCopied] = useState(false)

  useEffect(() => {
    function handleKeyDown(event: KeyboardEvent) {
      if (event.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', handleKeyDown)
    return () => window.removeEventListener('keydown', handleKeyDown)
  }, [onClose])

  async function copyPaymentId() {
    if (!navigator.clipboard) return
    await navigator.clipboard.writeText(payment.payment_id)
    setCopied(true)
    window.setTimeout(() => setCopied(false), 2000)
  }

  return (
    <div className="modal-backdrop" onMouseDown={(event) => event.target === event.currentTarget && onClose()}>
      <section className="account-modal" role="dialog" aria-modal="true" aria-labelledby="payment-detail-title">
        <div className="account-modal-header">
          <div>
            <span className="eyebrow">{t('payments.details')}</span>
            <h2 id="payment-detail-title">{shortId(payment.payment_id)}</h2>
          </div>
          <button className="icon-button" onClick={onClose} aria-label={t('modal.close')}><Icon name="close" /></button>
        </div>

        <div className="account-identity">
          <StatusBadge value={payment.status} />
          <div>
            <strong>{formatMoney(payment.amount_cents, payment.currency, locale)}</strong>
            <span>{payment.merchant_category} · {relativeTime(payment.created_at_unix_ms, locale, t('common.justNow'))}</span>
          </div>
        </div>

        <dl className="account-details">
          <div><dt>{t('reviews.paymentId')}</dt><dd>{payment.payment_id}</dd></div>
          <div><dt>{t('reviews.account')}</dt><dd>{payment.account_id}</dd></div>
          <div><dt>{t('reviews.risk')}</dt><dd><RiskScore score={payment.risk_score} /></dd></div>
          <div>
            <dt>{t('reviews.reasons')}</dt>
            <dd>
              {payment.reasons.length ? (
                <span className="reason-tags">
                  {payment.reasons.map((reason) => <span className="reason-pill" key={reason}>{reason}</span>)}
                </span>
              ) : t('payments.noReasons')}
            </dd>
          </div>
        </dl>

        <div className="account-actions">
          <button type="button" className="button button-secondary" onClick={() => void copyPaymentId()}>
            {copied ? <Check className="icon" aria-hidden="true" /> : <Copy className="icon" aria-hidden="true" />}
            {copied ? t('payments.copied') : t('payments.copyId')}
          </button>
          <button type="button" className="button button-primary" onClick={onClose}>{t('account.close')}</button>
        </div>
      </section>
    </div>
  )
}

function ReviewDrawer({
  review,
  reasons,
  onClose,
  onDecision,
}: {
  review: Review
  reasons?: string[]
  onClose: () => void
  onDecision: (decision: ReviewDecision) => Promise<void>
}) {
  const { t, i18n } = useTranslation()
  const locale = intlLocale(i18n.resolvedLanguage)
  const [busy, setBusy] = useState(false)
  const [localError, setLocalError] = useState('')
  const [confirmDecision, setConfirmDecision] = useState(false)
  const [pendingDecision, setPendingDecision] = useState<ReviewDecision | null>(null)
  const [copied, setCopied] = useState(false)

  async function copyPaymentId() {
    if (!navigator.clipboard) return
    await navigator.clipboard.writeText(review.payment_id)
    setCopied(true)
    window.setTimeout(() => setCopied(false), 2000)
  }

  useEffect(() => {
    function handleKeyDown(event: KeyboardEvent) {
      if (event.key === 'Escape' && !busy && !confirmDecision) onClose()
    }
    window.addEventListener('keydown', handleKeyDown)
    return () => window.removeEventListener('keydown', handleKeyDown)
  }, [busy, onClose, confirmDecision])

  async function decide(decision: ReviewDecision) {
    setBusy(true)
    setLocalError('')
    try {
      await onDecision(decision)
    } catch (cause) {
      setLocalError(errorMessage(cause))
    } finally {
      setBusy(false)
    }
  }

  function requestDecision(decision: ReviewDecision) {
    setPendingDecision(decision)
    setConfirmDecision(true)
  }

  function cancelDecision() {
    setPendingDecision(null)
    setConfirmDecision(false)
  }

  async function executeDecision() {
    if (!pendingDecision) return
    setConfirmDecision(false)
    setPendingDecision(null)
    await decide(pendingDecision)
  }

  return (
    <div className="drawer-backdrop" onMouseDown={(event) => event.target === event.currentTarget && !busy && onClose()}>
      <aside className="review-drawer" role="dialog" aria-modal="true" aria-labelledby="review-title">
        <div className="drawer-top">
          <div>
            <span className="eyebrow">{t('reviews.details')}</span>
            <div className="drawer-title">
              <h2 id="review-title">{shortId(review.payment_id)}</h2>
              <StatusBadge value={review.status} />
            </div>
          </div>
          <button type="button" className="icon-button" onClick={copyPaymentId} disabled={busy} aria-label={t('payments.copyId')}>
            {copied ? <Check className="icon" aria-hidden="true" /> : <Copy className="icon" aria-hidden="true" />}
          </button>
          <button className="icon-button" onClick={onClose} disabled={busy} aria-label={t('modal.close')}><Icon name="close" /></button>
        </div>

        <div className="drawer-scroll">
          <div className="case-summary">
            <span className="case-icon"><Icon name="shield" /></span>
            <div>
              <strong>{t('reviews.flagged')}</strong>
              <p>{review.merchant_category} · {formatMoney(review.amount_cents, review.currency, locale)}</p>
            </div>
            <RiskScore score={review.risk_score} />
          </div>

          <div className="detail-grid">
            <Detail label={t('reviews.paymentId')} value={review.payment_id} />
            <Detail label={t('reviews.account')} value={review.account_name && review.account_id ? `${review.account_name} · ${shortId(review.account_id)}` : review.account_id ? shortId(review.account_id) : t('reviews.notProvided')} />
            <Detail label={t('reviews.recommendation')} value={review.recommendation ? t(`recommendation.${review.recommendation}`, { defaultValue: review.recommendation }) : t('reviews.awaitingInvestigation')} />
            <Detail label={t('reviews.decisionBy')} value={review.decided_by || t('reviews.notDecided')} />
          </div>

          {reasons && reasons.length > 0 && (
            <section className="drawer-section">
              <div className="drawer-section-title">
                <div><h3>{t('reviews.reasons')}</h3></div>
              </div>
              <div className="reason-tags">
                {reasons.map((reason) => <span className="reason-pill" key={reason}>{reason}</span>)}
              </div>
            </section>
          )}

          <section className="drawer-section">
            <div className="drawer-section-title">
              <div>
                <h3>{t('reviews.report')}</h3>
                <span>{t('reviews.automatedAnalysis')}</span>
              </div>
            </div>
            <div className="report-card">{review.report || t('reviews.reportPending')}</div>
          </section>
        </div>

        {review.status !== 'closed' && (
          <div className="drawer-actions">
            <div>
              <span className="eyebrow">{t('reviews.humanDecision')}</span>
              <small>{t('reviews.chooseOutcome')}</small>
            </div>
            <div className="decision-buttons">
              {localError && <p className="form-error" role="alert">{localError}</p>}
              <button className="button button-secondary" disabled={busy || confirmDecision} onClick={() => requestDecision('denied')}><Icon name="close" /> {t('reviews.deny')}</button>
              <button className="button button-approve" disabled={busy || confirmDecision} onClick={() => requestDecision('approved')}><Icon name="check" /> {t('reviews.approve')}</button>
            </div>
          </div>
        )}

      </aside>
      {confirmDecision && pendingDecision && createPortal(
        <div className="decision-confirm-backdrop" onMouseDown={(event) => event.target === event.currentTarget && cancelDecision()}>
          <section className="decision-confirmation" role="dialog" aria-modal="true" aria-labelledby="decision-confirm-title">
            <span className="eyebrow">{t('reviews.confirmTitle')}</span>
            <h2 id="decision-confirm-title">{t('reviews.confirmMessage', { decision: pendingDecision === 'approved' ? t('reviews.approve') : t('reviews.deny') })}</h2>
            <div className="decision-confirm-actions">
              <button className="button button-secondary" type="button" onClick={cancelDecision} disabled={busy}>{t('reviews.confirmCancel')}</button>
              <button className="button button-primary" type="button" onClick={executeDecision} disabled={busy}>{t('reviews.confirmAction')}</button>
            </div>
          </section>
        </div>,
        document.body,
      )}
    </div>
  )
}

function Detail({ label, value }: { label: string; value: string }) {
  return <div className="detail-item"><span>{label}</span><strong title={value}>{value}</strong></div>
}

function upsertPayment(items: Payment[], payment: Payment) {
  return [payment, ...items.filter((item) => item.payment_id !== payment.payment_id)].slice(0, 100)
}

function upsertPaymentActivity(items: FeedRow[], payment: Payment) {
  const progress = items.find((row) => row.progress?.payment_id === payment.payment_id)?.progress
  const next = [{
    id: `payment-${payment.payment_id}`,
    kind: 'payment' as const,
    payment,
    progress,
    occurredAt: payment.created_at_unix_ms || Date.now(),
  }, ...items.filter((row) => row.payment?.payment_id !== payment.payment_id && row.progress?.payment_id !== payment.payment_id)]
  return next.sort((a, b) => b.occurredAt - a.occurredAt).slice(0, 30)
}

function upsertReviewProgress(items: FeedRow[], progress: ReviewProgress) {
  const paymentIndex = items.findIndex((row) => row.payment?.payment_id === progress.payment_id)
  if (paymentIndex >= 0) {
    return items.map((row, index) => index === paymentIndex ? { ...row, progress } : row)
  }

  return [
    {
      id: `review-${progress.payment_id}`,
      kind: 'review' as const,
      progress,
      occurredAt: Date.parse(progress.at) || Date.now(),
    },
    ...items.filter((row) => row.progress?.payment_id !== progress.payment_id),
  ].slice(0, 30)
}

function errorMessage(cause: unknown) {
  if (!(cause instanceof Error)) return i18n.t('errors.requestFailed')
  const code = cause.message
  if (i18n.exists(`auth.errors.${code}`)) {
    return i18n.t(`auth.errors.${code}`)
  }
  switch (code) {
    case 'authorization unavailable':
      return i18n.t('errors.authorizationUnavailable')
    case 'authorization timed out':
      return i18n.t('errors.authorizationTimedOut')
    case 'rate limit exceeded':
      return i18n.t('errors.rateLimitExceeded')
    case 'Idempotency-Key header is required':
      return i18n.t('errors.idempotencyRequired')
    case 'invalid json body':
      return i18n.t('errors.invalidJsonBody')
    default:
      return code || i18n.t('errors.requestFailed')
  }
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

type IconName = 'grid' | 'arrows' | 'inbox' | 'users' | 'dots' | 'chevron-right' | 'bell' | 'plus' | 'pulse' | 'check' | 'shield' | 'activity' | 'bolt' | 'arrow-right' | 'spark' | 'close' | 'refresh' | 'refresh-cw' | 'lock' | 'alert'

const iconComponents: Record<IconName, LucideIcon> = {
  grid: LayoutDashboard,
  arrows: ArrowDownUp,
  inbox: Inbox,
  users: UsersRound,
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
  'refresh-cw': RefreshCw,
  lock: LockKeyhole,
  alert: CircleAlert,
}

function Icon({ name }: { name: IconName }) {
  const Component = iconComponents[name]
  return <Component className="icon" aria-hidden="true" />
}

class ErrorBoundary extends React.Component<{ children: React.ReactNode }, { hasError: boolean; error: string | null }> {
  constructor(props: { children: React.ReactNode }) {
    super(props)
    this.state = { hasError: false, error: null }
  }

  static getDerivedStateFromError(error: Error) {
    return { hasError: true, error: error.message }
  }

  render() {
    if (this.state.hasError) {
      return (
        <div className="modal-backdrop" style={{ position: 'fixed', inset: 0, zIndex: 9999, display: 'flex', alignItems: 'center', justifyContent: 'center', background: 'rgba(0,0,0,0.5)' }}>
          <section className="account-modal" style={{ maxWidth: '420px', padding: 'var(--space-8)' }}>
            <div className="account-modal-header">
              <div>
                <span className="eyebrow">Error</span>
                <h2 id="error-title">Something went wrong</h2>
              </div>
              <button className="icon-button" onClick={() => window.location.reload()} aria-label="Dismiss"><Icon name="close" /></button>
            </div>
            <p className="form-error" role="alert">{this.state.error}</p>
            <div className="account-actions">
              <button className="button button-primary" type="button" onClick={() => window.location.reload()}>
                Retry
              </button>
            </div>
          </section>
        </div>
      )
    }
    return this.props.children
  }
}

export default App
