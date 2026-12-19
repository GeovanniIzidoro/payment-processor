import { createContext, useContext, useLayoutEffect, useState } from 'react'
import type { ReactNode } from 'react'
import { Moon, Sun } from 'lucide-react'
import { useTranslation } from 'react-i18next'

type Theme = 'light' | 'dark'
type ThemeContextValue = { theme: Theme; toggleTheme: () => void }

const storageKey = 'flowstate-theme'
const ThemeContext = createContext<ThemeContextValue | null>(null)

export function ThemeProvider({ children }: { children: ReactNode }) {
  const [theme, setTheme] = useState<Theme>(() =>
    document.documentElement.dataset.theme === 'dark' ? 'dark' : 'light',
  )

  useLayoutEffect(() => {
    document.documentElement.dataset.theme = theme
    document.documentElement.style.colorScheme = theme
    localStorage.setItem(storageKey, theme)
    document.querySelector('meta[name="theme-color"]')?.setAttribute(
      'content',
      theme === 'dark' ? '#202522' : '#f4f4ed',
    )
  }, [theme])

  function toggleTheme() {
    setTheme((current) => current === 'light' ? 'dark' : 'light')
  }

  return <ThemeContext.Provider value={{ theme, toggleTheme }}>{children}</ThemeContext.Provider>
}

export function ThemeToggle() {
  const context = useContext(ThemeContext)
  if (!context) throw new Error('ThemeToggle must be used within ThemeProvider')
  const { t } = useTranslation()
  const { theme, toggleTheme } = context
  const Icon = theme === 'light' ? Moon : Sun
  return (
    <button
      className="icon-button theme-toggle"
      onClick={toggleTheme}
      aria-label={t(theme === 'light' ? 'theme.useDark' : 'theme.useLight')}
      title={t(theme === 'light' ? 'theme.useDark' : 'theme.useLight')}
    >
      <Icon className="icon" aria-hidden="true" />
    </button>
  )
}
