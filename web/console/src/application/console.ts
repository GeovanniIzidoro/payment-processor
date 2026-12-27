import type { AccountHistoryEntry, CreateAccountRequest, CursorPage, LedgerAccount, Payment, PaymentRequest, PaymentResult, Review, ReviewDecision, ReviewProgress } from '../domain/models'

export type ConnectionState = 'connecting' | 'connected' | 'disconnected'

export type GatewayEvent =
  | { kind: 'payment'; payment: Payment }
  | { kind: 'review'; progress: ReviewProgress }
  | { kind: 'error'; message: string }

export interface PaymentGatewayPort {
  health(): Promise<void>
  listAccounts(): Promise<LedgerAccount[]>
  listAccountsPage(cursor?: string): Promise<CursorPage<LedgerAccount>>
  accountHistory(accountId: string): Promise<AccountHistoryEntry[]>
  createAccount(request: CreateAccountRequest): Promise<LedgerAccount>
  recentPayments(): Promise<Payment[]>
  recentPaymentsPage(cursor?: string): Promise<CursorPage<Payment>>
  listReviews(): Promise<Review[]>
  listReviewsPage(cursor?: string): Promise<CursorPage<Review>>
  createPayment(request: PaymentRequest, idempotencyKey: string): Promise<PaymentResult>
  decideReview(paymentId: string, decision: ReviewDecision, operator: string, reason: string): Promise<{ payment_id: string; status: string }>
  subscribeToFeed(onEvent: (event: GatewayEvent) => void, onState: (state: ConnectionState) => void): () => void
  subscribeToReview(paymentId: string, onEvent: (event: GatewayEvent) => void, onState: (state: ConnectionState) => void): () => void
}

export class PaymentConsole {
  private readonly gateway: PaymentGatewayPort

  constructor(gateway: PaymentGatewayPort) {
    this.gateway = gateway
  }

  health() {
    return this.gateway.health()
  }

  listAccounts() {
    return this.gateway.listAccounts()
  }

  listAccountsPage(cursor?: string) {
    return this.gateway.listAccountsPage(cursor)
  }

  accountHistory(accountId: string) {
    return this.gateway.accountHistory(accountId)
  }

  createAccount(request: CreateAccountRequest) {
    return this.gateway.createAccount(request)
  }

  recentPayments() {
    return this.gateway.recentPayments()
  }

  recentPaymentsPage(cursor?: string) {
    return this.gateway.recentPaymentsPage(cursor)
  }

  listReviews() {
    return this.gateway.listReviews()
  }

  listReviewsPage(cursor?: string) {
    return this.gateway.listReviewsPage(cursor)
  }

  createPayment(request: PaymentRequest) {
    return this.gateway.createPayment(request, crypto.randomUUID())
  }

  decideReview(paymentId: string, decision: ReviewDecision, operator: string, reason: string) {
    return this.gateway.decideReview(paymentId, decision, operator, reason)
  }

  subscribeToFeed(onEvent: (event: GatewayEvent) => void, onState: (state: ConnectionState) => void) {
    return this.gateway.subscribeToFeed(onEvent, onState)
  }

  subscribeToReview(paymentId: string, onEvent: (event: GatewayEvent) => void, onState: (state: ConnectionState) => void) {
    return this.gateway.subscribeToReview(paymentId, onEvent, onState)
  }
}

export function isUserFacingReviewProgress(progress: ReviewProgress) {
  return progress.step === 'investigation_started' || progress.step === 'investigation_completed'
}

export function decodeGatewayEvent(kind: string, payload: string): GatewayEvent {
  try {
    const value: unknown = JSON.parse(payload)
    if (!isRecord(value)) return { kind: 'error', message: 'Gateway sent an invalid event payload.' }
    if (kind === 'payment' && isPaymentEvent(value)) {
      const occurredAt = typeof value.created_at_unix_ms === 'number'
        ? value.created_at_unix_ms
        : Date.parse(value.occurred_at || '')
      if (!Number.isFinite(occurredAt)) {
        return { kind: 'error', message: 'Gateway sent a payment event without a valid timestamp.' }
      }
      return {
        kind: 'payment',
        payment: {
          payment_id: value.payment_id,
          account_id: value.account_id,
          amount_cents: value.amount_cents,
          currency: value.currency,
          status: value.status,
          risk_score: value.risk_score,
          reasons: Array.isArray(value.reasons) ? value.reasons : [],
          merchant_category: value.merchant_category,
          created_at_unix_ms: occurredAt,
        },
      }
    }
    if (kind === 'review' && isReviewEvent(value)) {
      return {
        kind: 'review',
        progress: {
          payment_id: value.payment_id,
          step: value.step,
          detail: value.detail,
          at: value.at,
        },
      }
    }
    return { kind: 'error', message: `Gateway sent an unsupported "${kind}" event.` }
  } catch {
    return { kind: 'error', message: 'Gateway sent malformed event data.' }
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null
}

function isPaymentEvent(value: Record<string, unknown>): value is Record<string, string | number | string[]> & {
  payment_id: string
  account_id: string
  amount_cents: number
  currency: string
  status: string
  risk_score: number
  reasons?: string[] | null
  merchant_category: string
  created_at_unix_ms?: number
  occurred_at?: string
} {
  return typeof value.payment_id === 'string'
    && typeof value.account_id === 'string'
    && typeof value.amount_cents === 'number'
    && typeof value.currency === 'string'
    && typeof value.status === 'string'
    && typeof value.risk_score === 'number'
    && (value.reasons == null || (Array.isArray(value.reasons) && value.reasons.every((reason) => typeof reason === 'string')))
    && typeof value.merchant_category === 'string'
    && (value.created_at_unix_ms === undefined || typeof value.created_at_unix_ms === 'number')
    && (value.occurred_at === undefined || typeof value.occurred_at === 'string')
}

function isReviewEvent(value: Record<string, unknown>): value is Record<string, string> & {
  payment_id: string
  step: string
  detail: string
  at: string
} {
  return typeof value.payment_id === 'string'
    && typeof value.step === 'string'
    && typeof value.detail === 'string'
    && typeof value.at === 'string'
    && Number.isFinite(Date.parse(value.at))
}
