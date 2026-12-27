import { describe, expect, it, vi } from 'vitest'
import { HttpGatewayAdapter } from './HttpGatewayAdapter'
import type { CreateAccountRequest, PaymentRequest } from '../../domain/models'

const payment: PaymentRequest = {
  account_id: 'account-1',
  card_fingerprint: 'fingerprint-1',
  amount_cents: 5000,
  currency: 'BRL',
  merchant_category: 'electronics',
}

describe('HttpGatewayAdapter', () => {
  it('lists registered ledger accounts', async () => {
    const fetcher = vi.fn<typeof fetch>().mockResolvedValue(new Response(JSON.stringify({ accounts: [{
      account_id: 'c0f4b69f-ffb7-4bce-b4d2-cf4522b67ac6',
      owner_name: 'Primary account',
      currency: 'BRL',
      created_at_unix_ms: 1700000000000,
    }] }), { status: 200 }))
    const adapter = new HttpGatewayAdapter(fetcher)

    await expect(adapter.listAccounts()).resolves.toMatchObject([{ owner_name: 'Primary account', currency: 'BRL' }])
    expect(fetcher).toHaveBeenCalledWith('/v1/accounts?limit=100', { credentials: 'same-origin' })
  })

  it('loads the next accounts page using an encoded cursor', async () => {
    const fetcher = vi.fn<typeof fetch>().mockResolvedValue(new Response(JSON.stringify({ accounts: [], next_cursor: 'next-token' }), { status: 200 }))
    const adapter = new HttpGatewayAdapter(fetcher)

    await expect(adapter.listAccountsPage('cursor+/=')).resolves.toEqual({ items: [], next_cursor: 'next-token' })
    expect(fetcher).toHaveBeenCalledWith('/v1/accounts?limit=100&cursor=cursor%2B%2F%3D', { credentials: 'same-origin' })
  })

  it('scopes gateway requests to the active workspace', async () => {
    const fetcher = vi.fn<typeof fetch>().mockResolvedValue(new Response(JSON.stringify({ reviews: [] }), { status: 200 }))
    const adapter = new HttpGatewayAdapter(fetcher)
    adapter.setWorkspaceId('workspace-123')

    await adapter.listReviews()

    const [, init] = fetcher.mock.calls[0]
    expect(new Headers(init?.headers).get('X-Workspace-ID')).toBe('workspace-123')
  })

  it('loads an account history through the workspace-scoped API', async () => {
    const fetcher = vi.fn<typeof fetch>().mockResolvedValue(new Response(JSON.stringify({ entries: [{ payment_id: 'payment-1', status: 'approved' }] }), { status: 200 }))
    const adapter = new HttpGatewayAdapter(fetcher)
    adapter.setWorkspaceId('workspace-123')

    await expect(adapter.accountHistory('account-1')).resolves.toMatchObject([{ payment_id: 'payment-1', status: 'approved' }])
    expect(fetcher).toHaveBeenCalledWith('/v1/accounts/account-1/history?limit=10', { credentials: 'same-origin', headers: expect.any(Headers) })
    const [, init] = fetcher.mock.calls[0]
    expect(new Headers(init?.headers).get('X-Workspace-ID')).toBe('workspace-123')
  })

  it('sends the operator justification with a review decision', async () => {
    const fetcher = vi.fn<typeof fetch>().mockResolvedValue(new Response(JSON.stringify({ payment_id: 'payment-1', status: 'approved' }), { status: 200 }))
    const adapter = new HttpGatewayAdapter(fetcher)
    adapter.setWorkspaceId('workspace-123')

    await adapter.decideReview('payment-1', 'approved', 'operator', 'account verified')

    const [url, init] = fetcher.mock.calls[0]
    expect(url).toBe('/v1/reviews/payment-1/decision')
    expect(new Headers(init?.headers).get('X-Workspace-ID')).toBe('workspace-123')
    expect(JSON.parse(String(init?.body))).toEqual({ decision: 'approved', operator: 'operator', reason: 'account verified' })
  })

  it('creates an account through the Gateway', async () => {
    const input: CreateAccountRequest = { owner_name: 'Primary account', currency: 'BRL' }
    const fetcher = vi.fn<typeof fetch>().mockResolvedValue(new Response(JSON.stringify({
      account_id: 'c0f4b69f-ffb7-4bce-b4d2-cf4522b67ac6',
      ...input,
      created_at_unix_ms: 1700000000000,
    }), { status: 201 }))
    const adapter = new HttpGatewayAdapter(fetcher)

    await expect(adapter.createAccount(input)).resolves.toMatchObject({ account_id: 'c0f4b69f-ffb7-4bce-b4d2-cf4522b67ac6' })
    expect(fetcher).toHaveBeenCalledWith('/v1/accounts', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(input),
      credentials: 'same-origin',
    })
  })

  it('sends payment requests with the required idempotency header', async () => {
    const fetcher = vi.fn<typeof fetch>().mockResolvedValue(new Response(JSON.stringify({
      payment_id: 'payment-1',
      status: 'approved',
      risk_score: 0.1,
      reasons: [],
      replayed: false,
    }), { status: 201, headers: { 'X-Trace-ID': '4bf92f3577b34da6a3ce929d0e0e4736' } }))
    const adapter = new HttpGatewayAdapter(fetcher)

    await expect(adapter.createPayment(payment, 'request-key')).resolves.toMatchObject({ trace_id: '4bf92f3577b34da6a3ce929d0e0e4736' })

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

    await expect(adapter.decideReview('payment-1', 'approved', 'operator', 'approved for testing'))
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
