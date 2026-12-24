import { useCallback, useEffect, useState } from 'react'
import { isUserFacingReviewProgress } from '../application/console'
import type { PaymentConsole } from '../application/console'
import type { ConnectionState } from '../application/console'
import type { LedgerAccount, Payment, Review, ReviewProgress } from '../domain/models'

export type FeedRow = {
  id: string
  kind: 'payment' | 'review'
  payment?: Payment
  progress?: ReviewProgress
  occurredAt: number
}

export function useConsoleData(gateway: PaymentConsole, onError: (message: string) => void) {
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
      const livePayments = current.filter((row) => row.kind === 'payment' && row.payment && !result.some((item) => item.payment_id === row.payment?.payment_id))
      const pendingReviewRows = current.filter((row) => row.kind === 'review' && row.progress && !result.some((payment) => payment.payment_id === row.progress?.payment_id))
      return [...livePayments, ...historicalRows, ...pendingReviewRows].sort((a, b) => b.occurredAt - a.occurredAt).slice(0, 30)
    })
  }, [gateway])

  const refreshReviews = useCallback(async () => {
    setReviews(await gateway.listReviews())
  }, [gateway])

  const refreshAccounts = useCallback(async () => {
    setAccountsLoading(true)
    try { setAccounts(await gateway.listAccounts()) }
    finally { setAccountsLoading(false) }
  }, [gateway])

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
        if (active) onError(cause instanceof Error ? cause.message : 'request_failed')
      } finally {
        if (active) { setPaymentsLoading(false); setReviewsLoading(false) }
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
          if (isUserFacingReviewProgress(event.progress)) setActivity((current) => upsertReviewProgress(current, event.progress))
        } else {
          onError(event.message)
          setOffline(true)
        }
        void refreshReviews().catch((cause: unknown) => onError(cause instanceof Error ? cause.message : 'request_failed'))
      },
      (state) => { setFeedState(state); setOffline(state === 'disconnected') },
    )
    return () => { active = false; window.clearTimeout(initialLoad); window.clearInterval(healthInterval); unsubscribe() }
  }, [gateway, onError, refreshAccounts, refreshPayments, refreshReviews])

  return {
    health, feedState, payments, setPayments, reviews, setReviews, accounts, setAccounts, activity, setActivity,
    paymentsLoading, reviewsLoading, accountsLoading, offline, setOffline, refreshPayments, refreshReviews, refreshAccounts,
  }
}

function upsertPayment(items: Payment[], payment: Payment) {
  return [payment, ...items.filter((item) => item.payment_id !== payment.payment_id)].slice(0, 100)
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
