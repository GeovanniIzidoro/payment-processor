import { useCallback, useEffect, useState } from 'react'
import type { PaymentConsole } from '../application/console'
import type { LedgerAccount, Payment, Review } from '../domain/models'
import { useLiveActivity } from './useLiveActivity'

export type { FeedRow } from './useLiveActivity'

export function usePayments(gateway: PaymentConsole) {
  const [payments, setPayments] = useState<Payment[]>([])
  const refreshPayments = useCallback(async () => setPayments(await gateway.recentPayments()), [gateway])
  return { payments, setPayments, refreshPayments }
}

export function useReviewQueue(gateway: PaymentConsole) {
  const [reviews, setReviews] = useState<Review[]>([])
  const refreshReviews = useCallback(async () => setReviews(await gateway.listReviews()), [gateway])
  return { reviews, setReviews, refreshReviews }
}

export function useConsoleData(gateway: PaymentConsole, onError: (message: string) => void) {
  const [accounts, setAccounts] = useState<LedgerAccount[]>([])
  const [paymentsLoading, setPaymentsLoading] = useState(false)
  const [reviewsLoading, setReviewsLoading] = useState(false)
  const [accountsLoading, setAccountsLoading] = useState(false)
  const { payments, setPayments } = usePayments(gateway)
  const { reviews, setReviews, refreshReviews } = useReviewQueue(gateway)
  const { health, feedState, activity, setActivity, offline, setOffline } = useLiveActivity(gateway, setPayments, refreshReviews, onError)

  const refreshAccounts = useCallback(async () => {
    setAccountsLoading(true)
    try { setAccounts(await gateway.listAccounts()) }
    finally { setAccountsLoading(false) }
  }, [gateway])

  useEffect(() => {
    let active = true
    const initialLoad = window.setTimeout(async () => {
      try {
        setPaymentsLoading(true)
        setReviewsLoading(true)
        setAccountsLoading(true)
        const [loadedPayments, loadedReviews, loadedAccounts] = await Promise.all([
          gateway.recentPayments(), gateway.listReviews(), gateway.listAccounts(),
        ])
        if (active) {
          setPayments(loadedPayments)
          setReviews(loadedReviews)
          setAccounts(loadedAccounts)
          setActivity(loadedPayments.map((payment) => ({
            id: `payment-${payment.payment_id}`, kind: 'payment' as const, payment,
            occurredAt: payment.created_at_unix_ms,
          })).slice(0, 30))
        }
      } catch (cause: unknown) {
        if (active) onError(cause instanceof Error ? cause.message : 'request_failed')
      } finally {
        if (active) { setPaymentsLoading(false); setReviewsLoading(false); setAccountsLoading(false) }
      }
    }, 0)
    return () => { active = false; window.clearTimeout(initialLoad) }
  }, [gateway, onError, setActivity, setPayments, setReviews])

  const refreshPaymentsAndActivity = useCallback(async () => {
    const result = await gateway.recentPayments()
    setPayments(result)
    setActivity((current) => {
      const historicalRows = result.map((payment) => ({
        id: `payment-${payment.payment_id}`, kind: 'payment' as const, payment,
        progress: current.find((row) => row.progress?.payment_id === payment.payment_id)?.progress,
        occurredAt: payment.created_at_unix_ms,
      }))
      const livePayments = current.filter((row) => row.kind === 'payment' && row.payment && !result.some((item) => item.payment_id === row.payment?.payment_id))
      const pendingReviewRows = current.filter((row) => row.kind === 'review' && row.progress && !result.some((payment) => payment.payment_id === row.progress?.payment_id))
      return [...livePayments, ...historicalRows, ...pendingReviewRows].sort((a, b) => b.occurredAt - a.occurredAt).slice(0, 30)
    })
  }, [gateway, setActivity, setPayments])

  return {
    health, feedState, payments, setPayments, reviews, setReviews, accounts, setAccounts,
    activity, setActivity, paymentsLoading, reviewsLoading, accountsLoading, offline, setOffline,
    refreshPayments: refreshPaymentsAndActivity, refreshReviews, refreshAccounts,
  }
}
