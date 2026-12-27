import { useCallback, useEffect, useState } from 'react'
import type { PaymentConsole } from '../application/console'
import type { LedgerAccount, Payment, Review } from '../domain/models'
import { useLiveActivity } from './useLiveActivity'

export type { FeedRow } from './useLiveActivity'

export function usePayments(gateway: PaymentConsole) {
  const [payments, setPayments] = useState<Payment[]>([])
  const [nextCursor, setNextCursor] = useState('')
  const refreshPayments = useCallback(async () => {
    const page = await gateway.recentPaymentsPage()
    setPayments(page.items)
    setNextCursor(page.next_cursor)
  }, [gateway])
  const loadMorePayments = useCallback(async () => {
    if (!nextCursor) return
    const page = await gateway.recentPaymentsPage(nextCursor)
    setPayments((current) => appendUnique(current, page.items, (payment) => payment.payment_id))
    setNextCursor(page.next_cursor)
  }, [gateway, nextCursor])
  return { payments, setPayments, refreshPayments, loadMorePayments, hasMorePayments: Boolean(nextCursor) }
}

export function useReviewQueue(gateway: PaymentConsole) {
  const [reviews, setReviews] = useState<Review[]>([])
  const [nextCursor, setNextCursor] = useState('')
  const refreshReviews = useCallback(async () => {
    const page = await gateway.listReviewsPage()
    setReviews(page.items)
    setNextCursor(page.next_cursor)
  }, [gateway])
  const loadMoreReviews = useCallback(async () => {
    if (!nextCursor) return
    const page = await gateway.listReviewsPage(nextCursor)
    setReviews((current) => appendUnique(current, page.items, (review) => review.payment_id))
    setNextCursor(page.next_cursor)
  }, [gateway, nextCursor])
  return { reviews, setReviews, refreshReviews, loadMoreReviews, hasMoreReviews: Boolean(nextCursor) }
}

export function useConsoleData(gateway: PaymentConsole, onError: (message: string) => void) {
  const [accounts, setAccounts] = useState<LedgerAccount[]>([])
  const [accountsCursor, setAccountsCursor] = useState('')
  const [paymentsLoading, setPaymentsLoading] = useState(false)
  const [reviewsLoading, setReviewsLoading] = useState(false)
  const [accountsLoading, setAccountsLoading] = useState(false)
  const { payments, setPayments, loadMorePayments, hasMorePayments } = usePayments(gateway)
  const { reviews, setReviews, refreshReviews, loadMoreReviews, hasMoreReviews } = useReviewQueue(gateway)
  const { health, feedState, activity, setActivity, offline, setOffline } = useLiveActivity(gateway, setPayments, refreshReviews, onError)

  const refreshAccounts = useCallback(async () => {
    setAccountsLoading(true)
    try {
      const page = await gateway.listAccountsPage()
      setAccounts(page.items)
      setAccountsCursor(page.next_cursor)
    }
    finally { setAccountsLoading(false) }
  }, [gateway])

  const loadMoreAccounts = useCallback(async () => {
    if (!accountsCursor) return
    setAccountsLoading(true)
    try {
      const page = await gateway.listAccountsPage(accountsCursor)
      setAccounts((current) => appendUnique(current, page.items, (account) => account.account_id))
      setAccountsCursor(page.next_cursor)
    } finally { setAccountsLoading(false) }
  }, [accountsCursor, gateway])

  useEffect(() => {
    let active = true
    const initialLoad = window.setTimeout(async () => {
      try {
        setPaymentsLoading(true)
        setReviewsLoading(true)
        setAccountsLoading(true)
        const [paymentPage, reviewPage, accountPage] = await Promise.all([
          gateway.recentPaymentsPage(), gateway.listReviewsPage(), gateway.listAccountsPage(),
        ])
        if (active) {
          setPayments(paymentPage.items)
          setReviews(reviewPage.items)
          setAccounts(accountPage.items)
          setAccountsCursor(accountPage.next_cursor)
          setActivity(paymentPage.items.map((payment) => ({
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
    const page = await gateway.recentPaymentsPage()
    const result = page.items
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
    loadMorePayments, loadMoreReviews, loadMoreAccounts,
    hasMorePayments, hasMoreReviews, hasMoreAccounts: Boolean(accountsCursor),
  }
}

function appendUnique<T>(current: T[], incoming: T[], key: (item: T) => string): T[] {
  const seen = new Set(current.map(key))
  return [...current, ...incoming.filter((item) => !seen.has(key(item)))]
}
