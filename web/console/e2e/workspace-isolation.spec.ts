import { expect, test } from '@playwright/test'

const tenants = [
  { id: 'workspace-customer-a', user: 'Customer A', email: 'a@example.test', payment: 'payment-customer-a', account: 'account-customer-a' },
  { id: 'workspace-customer-b', user: 'Customer B', email: 'b@example.test', payment: 'payment-customer-b', account: 'account-customer-b' },
]

test('isolates initial console data, API reads, details and event streams between users', async ({ browser }) => {
  const contexts = await Promise.all(tenants.map(() => browser.newContext()))
  try {
    for (const [index, context] of contexts.entries()) {
      const tenant = tenants[index]
      const page = await context.newPage()
      const seen = new Set<string>()
      await page.route('**/healthz', (route) => route.fulfill({ status: 200, body: 'ok' }))
      await page.route('**/v1/auth/me', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ user: {
        id: `user-${tenant.id}`, workspace_id: tenant.id, role: 'owner', first_name: tenant.user, last_name: 'Operator', email: tenant.email,
        email_verified: true, created_at: '2026-12-01T12:00:00Z',
      } }) }))
      await page.route(/\/v1\/(accounts|payments\/recent|reviews)(\?|$)/, async (route) => {
        const workspace = route.request().headers()['x-workspace-id']
        expect(workspace).toBe(tenant.id)
        seen.add(`${route.request().method()} ${new URL(route.request().url()).pathname}`)
        const url = new URL(route.request().url())
        const body = url.pathname.endsWith('/accounts')
          ? { accounts: [{ account_id: tenant.account, owner_name: tenant.user, currency: 'BRL', created_at_unix_ms: Date.now() }] }
          : url.pathname.endsWith('/recent')
            ? { payments: [{ payment_id: tenant.payment, account_id: tenant.account, amount_cents: 1250, currency: 'BRL', status: 'approved', risk_score: 0.1, reasons: [], merchant_category: 'electronics', created_at_unix_ms: Date.now() }] }
            : { reviews: [] }
        await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) })
      })
      await page.route('**/v1/events/stream?workspace_id=*', async (route) => {
        expect(new URL(route.request().url()).searchParams.get('workspace_id')).toBe(tenant.id)
        await route.fulfill({ status: 200, contentType: 'text/event-stream', body: ': connected\n\n' })
      })
      await page.route('**/v1/reviews/*/stream?workspace_id=*', (route) => route.fulfill({ status: 200, contentType: 'text/event-stream', body: ': connected\n\n' }))
      await page.goto('/')
      await expect(page.getByText(`${tenant.payment.slice(0, 8)}…${tenant.payment.slice(-4)}`, { exact: false })).toBeVisible()
      await expect(page.getByText(`${tenants[1 - index].payment.slice(0, 8)}…${tenants[1 - index].payment.slice(-4)}`, { exact: false })).toHaveCount(0)
      await expect.poll(() => seen.size).toBe(3)
      await page.close()
    }
  } finally {
    await Promise.all(contexts.map((context) => context.close()))
  }
})
