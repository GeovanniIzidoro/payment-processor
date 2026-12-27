import type { ConnectionState, GatewayEvent, PaymentGatewayPort } from '../../application/console'
import { decodeGatewayEvent } from '../../application/console'
import type { AccountHistoryEntry, CreateAccountRequest, CursorPage, LedgerAccount, Payment, PaymentRequest, PaymentResult, Review, ReviewDecision } from '../../domain/models'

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
    return (await this.listAccountsPage()).items
  }

  async listAccountsPage(cursor?: string): Promise<CursorPage<LedgerAccount>> {
    const result = await this.request<{ accounts?: LedgerAccount[] | null; next_cursor?: string }>(pageURL('/v1/accounts?limit=100', cursor))
    return { items: Array.isArray(result.accounts) ? result.accounts : [], next_cursor: result.next_cursor || '' }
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
    return (await this.recentPaymentsPage()).items
  }

  async recentPaymentsPage(cursor?: string): Promise<CursorPage<Payment>> {
    const result = await this.request<{ payments?: Payment[] | null; next_cursor?: string }>(pageURL('/v1/payments/recent?limit=100', cursor))
    const payments = Array.isArray(result.payments) ? result.payments : []
    return {
      items: payments.map((payment) => ({ ...payment, reasons: Array.isArray(payment.reasons) ? payment.reasons : [] })),
      next_cursor: result.next_cursor || '',
    }
  }

  async listReviews() {
    return (await this.listReviewsPage()).items
  }

  async listReviewsPage(cursor?: string): Promise<CursorPage<Review>> {
    const result = await this.request<{ reviews?: Review[] | null; next_cursor?: string }>(pageURL('/v1/reviews?limit=100', cursor))
    return { items: Array.isArray(result.reviews) ? result.reviews : [], next_cursor: result.next_cursor || '' }
  }

  createPayment(request: PaymentRequest, idempotencyKey: string) {
    return this.requestWithTrace<PaymentResult>('/v1/payments', {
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
    const response = await this.send(path, init)
    return response.json() as Promise<T>
  }

  private async requestWithTrace<T extends object>(path: string, init?: RequestInit): Promise<T & { trace_id?: string }> {
    const response = await this.send(path, init)
    const body = await response.json() as T
    const traceId = response.headers.get('X-Trace-ID')
    return traceId ? { ...body, trace_id: traceId } : body
  }

  private async send(path: string, init?: RequestInit): Promise<Response> {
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
    return response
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

function pageURL(base: string, cursor?: string) {
  return cursor ? `${base}&cursor=${encodeURIComponent(cursor)}` : base
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null
}
