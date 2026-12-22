import { describe, expect, it, vi } from 'vitest'
import { HttpGatewayAdapter } from './HttpGatewayAdapter'
import type { PaymentRequest } from '../../domain/models'

const payment: PaymentRequest = {
  account_id: 'account-1',
  card_fingerprint: 'fingerprint-1',
  amount_cents: 5000,
  currency: 'BRL',
  merchant_category: 'electronics',
}

describe('HttpGatewayAdapter', () => {
  it('sends payment requests with the required idempotency header', async () => {
    const fetcher = vi.fn<typeof fetch>().mockResolvedValue(new Response(JSON.stringify({
      payment_id: 'payment-1',
      status: 'approved',
      risk_score: 0.1,
      reasons: [],
      replayed: false,
    }), { status: 201 }))
    const adapter = new HttpGatewayAdapter(fetcher)

    await adapter.createPayment(payment, 'request-key')

    expect(fetcher).toHaveBeenCalledWith('/v1/payments', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'Idempotency-Key': 'request-key' },
      body: JSON.stringify(payment),
      credentials: 'same-origin',
    })
  })

  it('surfaces Gateway error messages', async () => {
    const fetcher = vi.fn<typeof fetch>().mockResolvedValue(new Response(JSON.stringify({
      error: 'review already decided',
    }), { status: 409 }))
    const adapter = new HttpGatewayAdapter(fetcher)

    await expect(adapter.decideReview('payment-1', 'approved', 'operator'))
      .rejects.toThrow('review already decided')
  })

  it('normalizes null reasons in recent payments', async () => {
    const fetcher = vi.fn<typeof fetch>().mockResolvedValue(new Response(JSON.stringify({ payments: [{
      payment_id: 'payment-1',
      account_id: 'account-1',
      amount_cents: 5000,
      currency: 'BRL',
      status: 'approved',
      risk_score: 0.1,
      reasons: null,
      merchant_category: 'electronics',
      created_at_unix_ms: 1,
    }] }), { status: 200 }))
    const adapter = new HttpGatewayAdapter(fetcher)

    await expect(adapter.recentPayments()).resolves.toMatchObject([{ payment_id: 'payment-1', reasons: [] }])
  })

  it('treats a null recent payments collection as empty', async () => {
    const fetcher = vi.fn<typeof fetch>().mockResolvedValue(new Response('{"payments":null}', { status: 200 }))
    const adapter = new HttpGatewayAdapter(fetcher)

    await expect(adapter.recentPayments()).resolves.toEqual([])
  })
})
