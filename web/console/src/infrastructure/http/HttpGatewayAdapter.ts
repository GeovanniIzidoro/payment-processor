import type { ConnectionState, GatewayEvent, PaymentGatewayPort } from '../../application/console'
import { decodeGatewayEvent } from '../../application/console'
import type { AccountHistoryEntry, CreateAccountRequest, LedgerAccount, Payment, PaymentRequest, PaymentResult, Review, ReviewDecision } from '../../domain/models'

type Fetcher = typeof fetch

export class HttpGatewayAdapter implements PaymentGatewayPort {
  private readonly fetcher: Fetcher
  private workspaceId = ''

  constructor(fetcher?: Fetcher) {
    this.fetcher = fetcher || ((input, init) => globalThis.fetch(input, init))
  }

  setWorkspaceId(workspaceId: string) {
    this.workspaceId = workspaceId
  }

  async health() {
    const response = await this.fetcher('/healthz')
    if (!response.ok) throw new Error(`Gateway health check failed (${response.status}).`)
  }

  async listAccounts() {
    const result = await this.request<{ accounts?: LedgerAccount[] | null }>('/v1/accounts?limit=100')
    return Array.isArray(result.accounts) ? result.accounts : []
  }

  async accountHistory(accountId: string) {
    const result = await this.request<{ entries?: AccountHistoryEntry[] | null }>(`/v1/accounts/${encodeURIComponent(accountId)}/history?limit=10`)
    return Array.isArray(result.entries) ? result.entries : []
  }

  createAccount(request: CreateAccountRequest) {
    return this.request<LedgerAccount>('/v1/accounts', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(request),
    })
  }

  async recentPayments() {
    const result = await this.request<{ payments?: Payment[] | null }>('/v1/payments/recent?limit=100')
    if (!Array.isArray(result.payments)) return []
    return result.payments.map((payment) => ({
      ...payment,
      reasons: Array.isArray(payment.reasons) ? payment.reasons : [],
    }))
  }

  async listReviews() {
    const result = await this.request<{ reviews: Review[] }>('/v1/reviews?limit=100')
    return result.reviews
  }

  createPayment(request: PaymentRequest, idempotencyKey: string) {
    return this.request<PaymentResult>('/v1/payments', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'Idempotency-Key': idempotencyKey },
      body: JSON.stringify(request),
    })
  }

  decideReview(paymentId: string, decision: ReviewDecision, operator: string, reason: string) {
    return this.request<{ payment_id: string; status: string }>(`/v1/reviews/${encodeURIComponent(paymentId)}/decision`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ decision, operator, reason }),
    })
  }

  subscribeToFeed(onEvent: (event: GatewayEvent) => void, onState: (state: ConnectionState) => void) {
    return this.subscribe('/v1/events/stream', ['payment', 'review'], onEvent, onState)
  }

  subscribeToReview(paymentId: string, onEvent: (event: GatewayEvent) => void, onState: (state: ConnectionState) => void) {
    return this.subscribe(`/v1/reviews/${encodeURIComponent(paymentId)}/stream`, ['progress'], onEvent, onState)
  }

  private async request<T>(path: string, init?: RequestInit): Promise<T> {
    let requestInit: RequestInit = { ...init, credentials: 'same-origin' }
    if (this.workspaceId) {
      const headers = new Headers(init?.headers)
      headers.set('X-Workspace-ID', this.workspaceId)
      requestInit = { ...requestInit, headers }
    }
    const response = await this.fetcher(path, requestInit)
    if (response.status === 401 && typeof window !== 'undefined') {
      window.dispatchEvent(new Event('flowstate:session-expired'))
    }
    if (!response.ok) {
      const body: unknown = await response.json().catch(() => null)
      const message = isRecord(body) && typeof body.error === 'string'
        ? body.error
        : `Gateway request failed (${response.status}).`
      throw new Error(message)
    }
    return response.json() as Promise<T>
  }

  private subscribe(
    url: string,
    eventTypes: string[],
    onEvent: (event: GatewayEvent) => void,
    onState: (state: ConnectionState) => void,
  ) {
    const scopedUrl = this.workspaceId
      ? `${url}${url.includes('?') ? '&' : '?'}workspace_id=${encodeURIComponent(this.workspaceId)}`
      : url
    const source = new EventSource(scopedUrl)
    onState('connecting')
    source.onopen = () => onState('connected')
    source.onerror = () => onState('disconnected')
    for (const eventType of eventTypes) {
      source.addEventListener(eventType, (event) => {
        onEvent(decodeGatewayEvent(eventType, (event as MessageEvent<string>).data))
      })
    }
    return () => source.close()
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null
}
