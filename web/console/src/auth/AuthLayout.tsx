import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { ShieldCheck, Zap, Activity, Cpu } from 'lucide-react'
import { LanguageSelector } from '../LanguageSelector'
import { ThemeToggle } from '../theme/ThemeProvider'

type AuthLayoutProps = { children: ReactNode }

export function AuthLayout({ children }: AuthLayoutProps) {
  const { t } = useTranslation()

  return (
    <main className="auth-layout">
      <section className="auth-story" aria-label={t('auth.storyLabel')}>
        <div>
          <div className="auth-brand">
            <span className="brand-mark"><span /><span /><span /><span /></span>
            <span className="brand-copy"><strong>Flowstate</strong><small>{t('app.brandSubtitle')}</small></span>
          </div>
          <div className="auth-beta-badge">
            <span className="beta-dot" />
            <span>{t('auth.betaBadge')}</span>
          </div>
        </div>

        <div className="auth-story-copy">
          <span className="auth-kicker"><ShieldCheck aria-hidden="true" />{t('auth.storyKicker')}</span>
          <h1>{t('auth.storyTitle')}</h1>
          <p>{t('auth.storyDescription')}</p>
          <div className="auth-features-list">
            <div className="auth-feature-item">
              <Zap className="auth-feature-icon" aria-hidden="true" />
              <div>
                <strong>{t('auth.featurePaymentsTitle')}</strong>
                <span>{t('auth.featurePaymentsDesc')}</span>
              </div>
            </div>
            <div className="auth-feature-item">
              <Activity className="auth-feature-icon" aria-hidden="true" />
              <div>
                <strong>{t('auth.featureRiskTitle')}</strong>
                <span>{t('auth.featureRiskDesc')}</span>
              </div>
            </div>
            <div className="auth-feature-item">
              <Cpu className="auth-feature-icon" aria-hidden="true" />
              <div>
                <strong>{t('auth.featureOpsTitle')}</strong>
                <span>{t('auth.featureOpsDesc')}</span>
              </div>
            </div>
          </div>
        </div>

        <div className="auth-story-footer-note">
          <span>{t('auth.storyFooterNote')}</span>
        </div>
      </section>

      <section className="auth-panel">
        <div className="auth-toolbar">
          <div className="auth-mobile-brand" aria-hidden="true">
            <span className="brand-mark"><span /><span /><span /><span /></span>
            <strong>Flowstate</strong>
          </div>
          <div className="auth-toolbar-controls">
            <LanguageSelector />
            <ThemeToggle />
          </div>
        </div>
        <div className="auth-form-wrap">{children}</div>
      </section>
    </main>
  )
}
