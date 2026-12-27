import { expect, test } from '@playwright/test'

const password = 'E2E-only-password-2026'

test('isolates real API, browser session, review stream and details between two users', async ({ browser, baseURL }) => {
  test.skip(process.env.E2E_LIVE_API !== '1', 'requires the disposable full Docker Compose stack')
  const suffix = `${Date.now()}-${Math.random().toString(16).slice(2)}`
  const users = [
    { first_name: 'Customer', last_name: 'A', email: `e2e-a-${suffix}@example.test` },
    { first_name: 'Customer', last_name: 'B', email: `e2e-b-${suffix}@example.test` },
  ]
  const contexts = await Promise.all(users.map(() => browser.newContext({ baseURL })))
  try {
    const sessions = [] as Array<{ workspaceId: string; context: (typeof contexts)[number] }>
    for (const [index, context] of contexts.entries()) {
      const response = await context.request.post('/v1/auth/register', { data: { ...users[index], password } })
      expect(response.status()).toBe(201)
      const login = await context.request.post('/v1/auth/login', { data: { email: users[index].email, password } })
      expect(login.ok()).toBeTruthy()
      const body = await login.json() as { user: { workspace_id: string } }
      sessions.push({ workspaceId: body.user.workspace_id, context })
    }

    const [customerA, customerB] = sessions
    const createAccount = await customerA.context.request.post('/v1/accounts', {
      headers: { 'X-Workspace-ID': customerA.workspaceId },
      data: { owner_name: 'E2E workspace account', currency: 'BRL' },
    })
    expect(createAccount.status()).toBe(201)
    const account = await createAccount.json() as { account_id: string }
    const createPayment = await customerA.context.request.post('/v1/payments', {
      headers: { 'X-Workspace-ID': customerA.workspaceId, 'Idempotency-Key': `e2e-${suffix}` },
      data: { account_id: account.account_id, card_fingerprint: 'fp_demo_ok', amount_cents: 1250, currency: 'BRL', merchant_category: 'electronics' },
    })
    expect(createPayment.ok()).toBeTruthy()
    const payment = await createPayment.json() as { payment_id: string }
    const secondAccountResponse = await customerA.context.request.post('/v1/accounts', {
      headers: { 'X-Workspace-ID': customerA.workspaceId },
      data: { owner_name: 'E2E workspace account two', currency: 'BRL' },
    })
    expect(secondAccountResponse.status()).toBe(201)
    const secondAccount = await secondAccountResponse.json() as { account_id: string }
    const secondPaymentResponse = await customerA.context.request.post('/v1/payments', {
      headers: { 'X-Workspace-ID': customerA.workspaceId, 'Idempotency-Key': `e2e-second-${suffix}` },
      data: { account_id: secondAccount.account_id, card_fingerprint: 'fp_demo_ok', amount_cents: 2500, currency: 'BRL', merchant_category: 'groceries' },
    })
    expect(secondPaymentResponse.ok()).toBeTruthy()
    const secondPayment = await secondPaymentResponse.json() as { payment_id: string }

    const accountsPageOne = await customerA.context.request.get('/v1/accounts?limit=1')
    const firstAccountPage = await accountsPageOne.json() as { accounts: Array<{ account_id: string }>; next_cursor: string }
    expect(firstAccountPage.accounts).toHaveLength(1)
    expect(firstAccountPage.next_cursor).toBeTruthy()
    const accountsPageTwo = await customerA.context.request.get(`/v1/accounts?limit=1&cursor=${encodeURIComponent(firstAccountPage.next_cursor)}`)
    const secondAccountPage = await accountsPageTwo.json() as { accounts: Array<{ account_id: string }>; next_cursor: string }
    expect(secondAccountPage.accounts).toHaveLength(1)
    expect(secondAccountPage.accounts[0].account_id).not.toBe(firstAccountPage.accounts[0].account_id)

    const paymentsPageOne = await customerA.context.request.get('/v1/payments/recent?limit=1')
    const firstPaymentPage = await paymentsPageOne.json() as { payments: Array<{ payment_id: string }>; next_cursor: string }
    expect(firstPaymentPage.payments).toHaveLength(1)
    expect(firstPaymentPage.next_cursor).toBeTruthy()
    const paymentsPageTwo = await customerA.context.request.get(`/v1/payments/recent?limit=1&cursor=${encodeURIComponent(firstPaymentPage.next_cursor)}`)
    const secondPaymentPage = await paymentsPageTwo.json() as { payments: Array<{ payment_id: string }> }
    expect(secondPaymentPage.payments).toHaveLength(1)
    expect(secondPaymentPage.payments[0].payment_id).not.toBe(firstPaymentPage.payments[0].payment_id)
    expect([payment.payment_id, secondPayment.payment_id]).toContain(firstPaymentPage.payments[0].payment_id)

    for (const path of ['/v1/accounts?limit=100', '/v1/payments/recent?limit=100', '/v1/reviews?limit=100']) {
      const response = await customerB.context.request.get(path)
      expect(response.ok()).toBeTruthy()
      const body = JSON.stringify(await response.json())
      expect(body).not.toContain(payment.payment_id)
      expect(body).not.toContain(account.account_id)
    }
    const crossWorkspaceRead = await customerB.context.request.get('/v1/payments/recent?limit=100', { headers: { 'X-Workspace-ID': customerA.workspaceId } })
    expect(crossWorkspaceRead.status()).toBe(403)
    const crossWorkspaceDetail = await customerB.context.request.get(`/v1/reviews/${payment.payment_id}/stream?workspace_id=${customerA.workspaceId}`)
    expect(crossWorkspaceDetail.status()).toBe(403)

    const page = await customerB.context.newPage()
    await page.goto('/')
    await expect(page.getByText(payment.payment_id.slice(0, 8), { exact: false })).toHaveCount(0)
    await customerB.context.request.post('/v1/auth/logout')
    await customerB.context.request.post('/v1/auth/login', { data: { email: users[0].email, password } })
    await page.reload()
    await expect(page.getByText(payment.payment_id.slice(0, 8), { exact: false })).toBeVisible()
    await page.close()
  } finally {
    await Promise.all(contexts.map((context) => context.close()))
  }
})
