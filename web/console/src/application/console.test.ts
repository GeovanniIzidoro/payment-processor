import { describe, expect, it, vi } from 'vitest'
import { PaymentConsole, decodeGatewayEvent, isUserFacingReviewProgress } from './console'
import type { PaymentGatewayPort } from './console'
import type { PaymentRequest } from '../domain/models'

const request: PaymentRequest = {
  account_id: 'account-1',
  card_fingerprint: 'fingerprint-1',
  amount_cents: 5000,
  currency: 'BRL',
  merchant_category: 'electronics',
}

describe('PaymentConsole', () => {
  it('creates a fresh idempotency key for each payment submission', async () => {
    const createPayment = vi.fn().mockResolvedValue({ payment_id: 'payment-1' })
    const port: PaymentGatewayPort = {
      health: vi.fn(),
      listAccounts: vi.fn(),
      listAccountsPage: vi.fn(),
      accountHistory: vi.fn(),
      createAccount: vi.fn(),
      recentPayments: vi.fn(),
      recentPaymentsPage: vi.fn(),
      listReviews: vi.fn(),
      listReviewsPage: vi.fn(),
      createPayment,
      decideReview: vi.fn(),
      subscribeToFeed: vi.fn(),
      subscribeToReview: vi.fn(),
    }
    const consoleApp = new PaymentConsole(port)
    const uuid = vi.spyOn(crypto, 'randomUUID')
      .mockReturnValueOnce('11111111-1111-4111-8111-111111111111')
      .mockReturnValueOnce('22222222-2222-4222-8222-222222222222')

    try {
      await consoleApp.createPayment(request)
      await consoleApp.createPayment(request)

      expect(createPayment).toHaveBeenNthCalledWith(1, request, '11111111-1111-4111-8111-111111111111')
      expect(createPayment).toHaveBeenNthCalledWith(2, request, '22222222-2222-4222-8222-222222222222')
    } finally {
      uuid.mockRestore()
    }
  })
})

describe('decodeGatewayEvent', () => {
  it.each([
    ['payment', '{"payment_id":"p-1","account_id":"a-1","amount_cents":5000,"currency":"BRL","status":"approved","risk_score":0.2,"reasons":[],"merchant_category":"retail","occurred_at":"2026-01-01T00:00:00Z"}', 'payment'],
    ['review', '{"payment_id":"p-1","step":"created","detail":"queued","at":"2026-01-01T00:00:00Z"}', 'review'],
    ['review', '{"payment_id":"p-1","step":"created"}', 'error'],
    ['payment', '{broken json', 'error'],
    ['unknown', '{"payment_id":"p-1"}', 'error'],
  ] as const)('decodes %s SSE payload into a %s event', (kind, payload, expectedKind) => {
    expect(decodeGatewayEvent(kind, payload).kind).toBe(expectedKind)
  })

  it('converts the event timestamp into the feed model', () => {
    const result = decodeGatewayEvent('payment', '{"payment_id":"p-1","account_id":"a-1","amount_cents":5000,"currency":"BRL","status":"approved","risk_score":0.2,"reasons":[],"merchant_category":"retail","occurred_at":"2026-01-01T00:00:00.000Z"}')

    expect(result).toMatchObject({
      kind: 'payment',
      payment: { payment_id: 'p-1', created_at_unix_ms: Date.parse('2026-01-01T00:00:00.000Z') },
    })
  })

  it('normalizes null payment reasons from the gateway', () => {
    const result = decodeGatewayEvent('payment', '{"payment_id":"p-1","account_id":"a-1","amount_cents":5000,"currency":"BRL","status":"approved","risk_score":0.2,"reasons":null,"merchant_category":"retail","occurred_at":"2026-01-01T00:00:00.000Z"}')

    expect(result).toMatchObject({ kind: 'payment', payment: { reasons: [] } })
  })

  it('reports an invalid review event', () => {
    expect(decodeGatewayEvent('review', '{"step":"created"}')).toMatchObject({
      kind: 'error',
      message: expect.stringContaining('unsupported'),
    })
  })
})

describe('isUserFacingReviewProgress', () => {
  it.each(['investigation_started', 'investigation_completed'])('keeps the high-level %s update', (step) => {
    expect(isUserFacingReviewProgress({
      payment_id: 'p-1',
      step,
      detail: 'internal details are not rendered',
      at: '2026-01-01T00:00:00.000Z',
    })).toBe(true)
  })

  it.each(['created', 'tool_call', 'human_decision'])('hides the internal %s event', (step) => {
    expect(isUserFacingReviewProgress({
      payment_id: 'p-1',
      step,
      detail: 'internal details are not rendered',
      at: '2026-01-01T00:00:00.000Z',
    })).toBe(false)
  })
})
