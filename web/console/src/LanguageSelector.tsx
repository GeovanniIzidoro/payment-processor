import { useTranslation } from 'react-i18next'

export function LanguageSelector() {
  const { t, i18n } = useTranslation()
  const language = i18n.resolvedLanguage === 'en' ? 'en' : 'pt-BR'

  return (
    <select
      className="language-select"
      aria-label={t('language.label')}
      value={language}
      onChange={(event) => void i18n.changeLanguage(event.target.value)}
    >
      <option value="pt-BR">{t('language.portuguese')}</option>
      <option value="en">{t('language.english')}</option>
    </select>
  )
}
