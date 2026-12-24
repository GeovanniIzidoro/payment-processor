import { useEffect, useState } from 'react'
import type { Dispatch, SetStateAction } from 'react'
import { isUserFacingReviewProgress } from '../application/console'
import type { PaymentConsole, ConnectionState } from '../application/console'
import type { Payment, ReviewProgress } from '../domain/models'

export type FeedRow = {
  id: string
  kind: 'payment' | 'review'
  payment?: Payment
  progress?: ReviewProgress
  occurredAt: number
}

export function useLiveActivity(
  gateway: PaymentConsole,
  setPayments: Dispatch<SetStateAction<Payment[]>>,
  refreshReviews: () => Promise<void>,
  onError: (message: string) => void,
) {
  const [health, setHealth] = useState<'checking' | 'online' | 'offline'>('checking')
  const [feedState, setFeedState] = useState<ConnectionState>('connecting')
  const [activity, setActivity] = useState<FeedRow[]>([])
  const [offline, setOffline] = useState(false)

  useEffect(() => {
    let active = true
    const checkHealth = () => {
      void gateway.health().then(
        () => active && setHealth('online'),
        () => active && setHealth('offline'),
      )
    }
    checkHealth()
    const healthInterval = window.setInterval(checkHealth, 30_000)
    const unsubscribe = gateway.subscribeToFeed(
      (event) => {
        if (event.kind === 'payment') {
          setPayments((current) => [event.payment, ...current.filter((item) => item.payment_id !== event.payment.payment_id)].slice(0, 100))
          setActivity((current) => upsertPaymentActivity(current, event.payment))
        } else if (event.kind === 'review') {
          if (isUserFacingReviewProgress(event.progress)) setActivity((current) => upsertReviewProgress(current, event.progress))
        } else {
          onError(event.message)
          setOffline(true)
        }
        void refreshReviews().catch((cause: unknown) => onError(cause instanceof Error ? cause.message : 'request_failed'))
      },
      (state) => { setFeedState(state); setOffline(state === 'disconnected') },
    )
    return () => { active = false; window.clearInterval(healthInterval); unsubscribe() }
  }, [gateway, onError, refreshReviews, setPayments])

  return { health, feedState, activity, setActivity, offline, setOffline }
}

function upsertPaymentActivity(items: FeedRow[], payment: Payment): FeedRow[] {
  const existingProgress = items.find((row) => row.progress?.payment_id === payment.payment_id)?.progress
  return [{ id: `payment-${payment.payment_id}`, kind: 'payment' as const, payment, progress: existingProgress, occurredAt: payment.created_at_unix_ms },
    ...items.filter((row) => row.payment?.payment_id !== payment.payment_id && row.progress?.payment_id !== payment.payment_id)].slice(0, 30)
}

function upsertReviewProgress(items: FeedRow[], progress: ReviewProgress): FeedRow[] {
  const existing = items.find((row) => row.payment?.payment_id === progress.payment_id)
  if (existing?.payment) {
    return [{ ...existing, progress, occurredAt: Date.parse(progress.at) || Date.now() }, ...items.filter((row) => row.id !== existing.id)].slice(0, 30)
  }
  return [{ id: `review-${progress.payment_id}`, kind: 'review' as const, progress, occurredAt: Date.parse(progress.at) || Date.now() },
    ...items.filter((row) => row.progress?.payment_id !== progress.payment_id)].slice(0, 30)
}
