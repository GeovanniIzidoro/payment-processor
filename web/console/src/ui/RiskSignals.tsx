import { useTranslation } from 'react-i18next'

function getRiskSignalCopy(reason: string, t: ReturnType<typeof useTranslation>['t']) {
  const key = reason.split(':', 1)[0]
  const label = t(`reviews.riskSignals.${key}`, { defaultValue: '' })
  const description = t(`reviews.riskSignalDescriptions.${key}`, { defaultValue: '' })
  return {
    label: label || t('reviews.unknownRiskSignal'),
    description: description || t('reviews.unknownRiskSignalDescription'),
  }
}

export function RiskSignalList({ signals }: { signals: string[] }) {
  const { t } = useTranslation()
  return (
    <ul className="risk-signal-list">
      {signals.map((signal) => {
        const copy = getRiskSignalCopy(signal, t)
        return (
          <li className="risk-signal-card" key={signal}>
            <strong>{copy.label}</strong>
            <p>{copy.description}</p>
            <details>
              <summary>{t('reviews.technicalReason')}</summary>
              <code>{signal}</code>
            </details>
          </li>
        )
      })}
    </ul>
  )
}

export function RiskSignalLabel({ reason }: { reason: string }) {
  const { t } = useTranslation()
  const { label, description } = getRiskSignalCopy(reason, t)
  return <span className="reason-pill" title={`${description} (${reason})`}>{label}</span>
}
