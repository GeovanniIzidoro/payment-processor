import { LanguageSelector } from '../LanguageSelector'
import { ThemeToggle } from '../theme/ThemeProvider'

type AuthLayoutProps = { children: React.ReactNode }

export function AuthLayout({ children }: AuthLayoutProps) {
  return (
    <main className="auth-layout">
      <section className="auth-story" aria-label={/* storyLabel inlined by parent */ ''}>
        <div className="auth-brand" aria-hidden="true">
          <span className="brand-mark"><span /><span /><span /><span /></span>
          <span className="brand-copy"><strong>Flowstate</strong><small>PAYMENT OPERATIONS</small></span>
        </div>
      </section>
      <section className="auth-panel">
        <div className="auth-toolbar">
          <LanguageSelector />
          <ThemeToggle />
        </div>
        <div className="auth-form-wrap">{children}</div>
      </section>
    </main>
  )
}
