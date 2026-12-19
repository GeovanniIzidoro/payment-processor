import i18n from 'i18next'
import { initReactI18next } from 'react-i18next'
import en from './locales/en.json'
import ptBR from './locales/pt-BR.json'

const storedLanguage = localStorage.getItem('flowstate-language')
const initialLanguage = storedLanguage === 'en' ? 'en' : 'pt-BR'

void i18n.use(initReactI18next).init({
  resources: {
    en: { translation: en },
    'pt-BR': { translation: ptBR },
  },
  lng: initialLanguage,
  fallbackLng: 'pt-BR',
  interpolation: { escapeValue: false },
  react: { useSuspense: false },
}).then(() => {
  document.documentElement.lang = initialLanguage
  document.title = i18n.t('document.title')
})

i18n.on('languageChanged', (language) => {
  const selectedLanguage = language === 'en' ? 'en' : 'pt-BR'
  localStorage.setItem('flowstate-language', selectedLanguage)
  document.documentElement.lang = selectedLanguage
  document.title = i18n.t('document.title')
})

document.documentElement.lang = initialLanguage

export default i18n
