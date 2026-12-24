import {
  Activity,
  ArrowDownUp,
  BarChart3,
  ExternalLink,
  Gauge,
  Inbox,
  LayoutDashboard,
  Mail,
  MoreHorizontal,
  Network,
  UsersRound,
} from 'lucide-react'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import type { AuthUser } from '../domain/auth'

export type ConsoleSection = 'overview' | 'payments' | 'reviews' | 'accounts'
type ConnectionState = 'connecting' | 'connected' | 'disconnected'

type Props = {
  section: ConsoleSection
  onNavigate: (section: ConsoleSection) => void
  paymentCount: number
  reviewCount: number
  accountCount: number
  health: 'checking' | 'online' | 'offline'
  feedState: ConnectionState
  isLocalHost: boolean
  user: AuthUser | null
  onOpenAccount: () => void
}

export function ConsoleSidebar({
  section,
  onNavigate,
  paymentCount,
  reviewCount,
  accountCount,
  health,
  feedState,
  isLocalHost,
  user,
  onOpenAccount,
}: Props) {
  const { t } = useTranslation()
  const name = user?.first_name?.trim() || t('app.paymentsWorkspace')
  const fullName = `${user?.first_name ?? ''} ${user?.last_name ?? ''}`.trim()
  const initials = `${Array.from(user?.first_name ?? '')[0] ?? ''}${Array.from(user?.last_name ?? '')[0] ?? ''}`.toLocaleUpperCase()
  const status = health === 'online' ? t('app.operational') : health === 'offline' ? t('app.offline') : t('app.checking')
  const live = feedState === 'connected' ? t('app.connected') : feedState === 'connecting' ? t('app.connecting') : t('app.reconnecting')

  return (
    <aside className="sidebar" aria-label={t('navigation.label')}>
      <a className="brand" href="#overview" onClick={(event) => { event.preventDefault(); onNavigate('overview') }}>
        <span className="brand-mark" aria-hidden="true"><span /><span /><span /><span /></span>
        <span className="brand-copy"><strong>Flowstate</strong><small>{t('app.brandSubtitle')}</small></span>
      </a>

      <div className="sidebar-section-label">{t('app.workspace')}</div>
      <div className="workspace-switch" aria-label={t('app.workspace')}>
        <span className="workspace-avatar" aria-hidden="true">{Array.from(name)[0]?.toLocaleUpperCase() ?? 'P'}</span>
        <span className="workspace-copy"><strong>{t('app.userWorkspace', { name })}</strong><small>{t('app.simulator')}</small></span>
      </div>

      <div className="sidebar-section-label sidebar-section-label-spaced">{t('app.operations')}</div>
      <nav className="nav-list">
        <SidebarLink active={section === 'overview'} label={t('navigation.overview')} count={null} icon={<LayoutDashboard />} onClick={() => onNavigate('overview')} />
        <SidebarLink active={section === 'payments'} label={t('navigation.payments')} count={paymentCount} icon={<ArrowDownUp />} onClick={() => onNavigate('payments')} />
        <SidebarLink active={section === 'reviews'} label={t('navigation.reviews')} count={reviewCount} alert={reviewCount > 0} icon={<Inbox />} onClick={() => onNavigate('reviews')} />
        <SidebarLink active={section === 'accounts'} label={t('navigation.accounts')} count={accountCount} icon={<UsersRound />} onClick={() => onNavigate('accounts')} />
      </nav>

      <section className="observability-section" aria-labelledby="observability-heading">
        <div className="sidebar-section-label" id="observability-heading">{t('app.observability')}</div>
        <div className="observability-links">
          <ObservabilityLink href="http://localhost:3000/d/payment-processor" label={t('app.grafana')} icon={<BarChart3 />} />
          <ObservabilityLink href="http://localhost:3000/d/service-tracing" label={t('app.tracing')} icon={<Activity />} />
          <ObservabilityLink href="http://localhost:9090" label={t('app.prometheus')} icon={<Gauge />} />
          <ObservabilityLink href="http://localhost:16686" label={t('app.jaeger')} icon={<Network />} />
          {isLocalHost && <ObservabilityLink href="http://localhost:8025" label={t('app.mailpit')} icon={<Mail />} />}
        </div>
      </section>

      <div className="sidebar-bottom">
        <section className="system-card" aria-label={t('app.gateway')}>
          <div className="system-card-top">
            <span className={`status-dot ${health}`} />
            <strong>{t('app.gateway')}</strong>
            <span className={`system-status ${health === 'offline' ? 'offline' : ''}`}>{status}</span>
          </div>
          <div className="system-card-line"><span>{t('app.api')}</span><span>{t('app.proxyRoute')}</span></div>
          <div className="system-card-line"><span>{t('app.liveEvents')}</span><span className={`live-label ${feedState}`}>{live}</span></div>
        </section>
        <button className="profile account-profile" type="button" aria-label={t('account.open', { name: fullName })} onClick={onOpenAccount}>
          <span className="profile-avatar">{initials || 'AU'}</span>
          <span className="profile-copy"><strong>{fullName || t('account.title')}</strong><small>{user?.email ?? ''}</small></span>
          <MoreHorizontal className="profile-menu-icon" aria-hidden="true" />
        </button>
      </div>
    </aside>
  )
}

function SidebarLink({
  active,
  label,
  count,
  alert = false,
  icon,
  onClick,
}: {
  active: boolean
  label: string
  count: number | null
  alert?: boolean
  icon: ReactNode
  onClick: () => void
}) {
  const { i18n } = useTranslation()
  return (
    <button className={`nav-item${active ? ' active' : ''}`} type="button" aria-label={label} title={label} aria-current={active ? 'page' : undefined} onClick={onClick}>
      <span className="nav-icon" aria-hidden="true">{icon}</span>
      <span className="nav-item-label">{label}</span>
      {count !== null && <span className={`nav-count${alert ? ' alert-count' : ''}`}>{new Intl.NumberFormat(i18n.resolvedLanguage === 'en' ? 'en-US' : 'pt-BR').format(count)}</span>}
      {active && <span className="nav-indicator" aria-hidden="true" />}
    </button>
  )
}

function ObservabilityLink({ href, label, icon }: { href: string; label: string; icon: ReactNode }) {
  return (
    <a className="obs-link" href={href} target="_blank" rel="noopener noreferrer">
      <span className="obs-link-left"><span className="obs-icon" aria-hidden="true">{icon}</span>{label}</span>
      <ExternalLink size={12} aria-hidden="true" />
    </a>
  )
}
