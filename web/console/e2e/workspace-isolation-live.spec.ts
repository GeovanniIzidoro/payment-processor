import { expect, request as playwrightRequest, test } from '@playwright/test'

const password = 'E2E-only-password-2026'

test('isolates real API, browser session, review stream and details between two users', async ({ browser, baseURL }) => {
  test.skip(process.env.E2E_LIVE_API !== '1', 'requires the disposable full Docker Compose stack')
  const suffix = `${Date.now()}-${Math.random().toString(16).slice(2)}`
  const clientSubnet = Math.floor(Math.random() * 200) + 20
  const users = [
    { first_name: 'Customer', last_name: 'A', email: `e2e-a-${suffix}@example.test` },
    { first_name: 'Customer', last_name: 'B', email: `e2e-b-${suffix}@example.test` },
  ]
  const contexts = await Promise.all(users.map((_, index) => browser.newContext({
    baseURL,
    // Give each E2E identity its own trusted local client IP, matching real users
    // while keeping the production authentication limit enabled.
    extraHTTPHeaders: { 'X-Real-IP': `10.241.${clientSubnet}.${index + 10}` },
  })))
  try {
    const sessions = [] as Array<{ workspaceId: string; context: (typeof contexts)[number] }>
    for (const [index, context] of contexts.entries()) {
      const response = await context.request.post('/v1/auth/register', { data: { ...users[index], password } })
      expect(response.status()).toBe(201)
      const login = await context.request.post('/v1/auth/login', { data: { email: users[index].email, password } })
      expect(login.ok(), `login for customer ${index} returned ${login.status()}: ${await login.text()}`).toBeTruthy()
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
    const logout = await customerB.context.request.post('/v1/auth/logout')
    expect(logout.status()).toBe(204)
    await page.reload()
    await page.getByRole('textbox', { name: /e-mail/i }).fill(users[0].email)
    await page.getByRole('textbox', { name: 'Senha', exact: true }).fill(password)
    await page.getByRole('button', { name: /entrar/i }).click()
    await expect(page.getByRole('textbox', { name: 'Senha', exact: true })).toHaveCount(0)
    await page.getByRole('button', { name: /pagamentos/i }).click()
    await expect(page.getByText(payment.payment_id.slice(0, 8), { exact: false }).first()).toBeVisible()
    await page.close()
  } finally {
    await Promise.all(contexts.map((context) => context.close()))
  }
})

test('invites a new user by email and attaches the verified account to the workspace', async ({ baseURL }) => {
  test.skip(process.env.E2E_LIVE_API !== '1', 'requires the disposable full Docker Compose stack')
  const suffix = `${Date.now()}-${Math.random().toString(16).slice(2)}`
  const clientSubnet = Math.floor(Math.random() * 200) + 20
  const ownerEmail = `invite-owner-${suffix}@example.test`
  const inviteeEmail = `invite-new-${suffix}@example.test`
  const owner = await playwrightRequest.newContext({ baseURL, extraHTTPHeaders: { 'X-Real-IP': `10.242.${clientSubnet}.10` } })
  const invitee = await playwrightRequest.newContext({ baseURL, extraHTTPHeaders: { 'X-Real-IP': `10.242.${clientSubnet}.11` } })
  const api = await playwrightRequest.newContext({ baseURL })
  const mailpit = process.env.E2E_MAILPIT_URL || 'http://127.0.0.1:8025'
  try {
    const ownerRegistration = await owner.post(`${baseURL}/v1/auth/register`, {
      data: { first_name: 'Invite', last_name: 'Owner', email: ownerEmail, password },
    })
    expect(ownerRegistration.status()).toBe(201)
    const ownerLogin = await owner.post(`${baseURL}/v1/auth/login`, { data: { email: ownerEmail, password } })
    expect(ownerLogin.ok()).toBeTruthy()
    const ownerBody = await ownerLogin.json() as { user: { workspace_id: string } }

    const invitation = await owner.post(`${baseURL}/v1/auth/workspace/members`, {
      data: { email: inviteeEmail, role: 'viewer' },
    })
    expect(invitation.status()).toBe(202)
    const pendingResponse = await owner.get(`${baseURL}/v1/auth/workspace/invitations`)
    expect(pendingResponse.ok()).toBeTruthy()
    const pendingBody = await pendingResponse.json() as { invitations: Array<{ id: string; email: string; status: string }> }
    const pendingInvite = pendingBody.invitations.find((item) => item.email === inviteeEmail)
    expect(pendingInvite?.status).toBe('pending')
    const resendEmail = `invite-resend-${suffix}@example.test`
    const resendCreate = await owner.post(`${baseURL}/v1/auth/workspace/members`, { data: { email: resendEmail, role: 'viewer' } })
    expect(resendCreate.status()).toBe(202)
    const resendList = await owner.get(`${baseURL}/v1/auth/workspace/invitations`)
    const resendItems = (await resendList.json() as { invitations: Array<{ id: string; email: string }> }).invitations
    const resendItem = resendItems.find((item) => item.email === resendEmail)
    expect(resendItem).toBeTruthy()
    const resent = await owner.post(`${baseURL}/v1/auth/workspace/invitations/${resendItem!.id}/resend`)
    expect(resent.status()).toBe(202)

    const cancelledEmail = `invite-cancel-${suffix}@example.test`
    const cancelCreate = await owner.post(`${baseURL}/v1/auth/workspace/members`, { data: { email: cancelledEmail, role: 'viewer' } })
    expect(cancelCreate.status()).toBe(202)
    const cancelList = await owner.get(`${baseURL}/v1/auth/workspace/invitations`)
    const cancelItems = (await cancelList.json() as { invitations: Array<{ id: string; email: string }> }).invitations
    const cancelItem = cancelItems.find((item) => item.email === cancelledEmail)
    expect(cancelItem).toBeTruthy()
    const cancelled = await owner.delete(`${baseURL}/v1/auth/workspace/invitations/${cancelItem!.id}`)
    expect(cancelled.status()).toBe(204)

    const registration = await invitee.post(`${baseURL}/v1/auth/register`, {
      data: { first_name: 'Invited', last_name: 'User', email: inviteeEmail, password },
    })
    expect(registration.status()).toBe(201)

    let invitationURL: URL | undefined
    let verificationURL: URL | undefined
    for (let attempt = 0; attempt < 30 && !invitationURL; attempt++) {
      const messagesResponse = await api.get(`${mailpit}/api/v1/messages?limit=50`)
      expect(messagesResponse.ok()).toBeTruthy()
      const messages = await messagesResponse.json() as { messages?: Array<{ ID?: string; id?: string; To?: Array<{ Address?: string; address?: string }> }> }
      const matchingMessages = (messages.messages || []).filter((item) => (item.To || []).some((to) => (to.Address || to.address || '').toLowerCase() === inviteeEmail))
      for (const message of matchingMessages) {
        const messageId = message.ID || message.id
        if (!messageId) continue
        const detailResponse = await api.get(`${mailpit}/api/v1/message/${encodeURIComponent(messageId)}`)
        expect(detailResponse.ok()).toBeTruthy()
        const detail = await detailResponse.json() as { Text?: string; text?: string; HTML?: string; html?: string }
        const messageBody = detail.Text || detail.text || detail.HTML || detail.html || ''
        const link = messageBody.replaceAll('&amp;', '&').match(/https?:[^\s"<>\\]*accept-invitation[^\s"<>\\]*/i)?.[0]
        const verificationLink = messageBody.replaceAll('&amp;', '&').match(/https?:[^\s"<>\\]*verify-email[^\s"<>\\]*/i)?.[0]
        if (link) invitationURL = new URL(link)
        if (verificationLink) verificationURL = new URL(verificationLink)
      }
      if (!invitationURL) await new Promise((resolve) => setTimeout(resolve, 250))
    }
    expect(invitationURL, 'Mailpit should contain the workspace invitation link').toBeTruthy()
    const token = invitationURL!.searchParams.get('token') || ''
    const email = invitationURL!.searchParams.get('email') || ''
    expect(token.length).toBeGreaterThan(30)
    expect(email).toBe(inviteeEmail)
    if (verificationURL) {
      const verified = await invitee.post(`${baseURL}/v1/auth/email-verification/verify`, {
        data: { token: verificationURL.searchParams.get('token') || '' },
      })
      expect(verified.status()).toBe(204)
    }

    const accepted = await invitee.post(`${baseURL}/v1/auth/workspace/invitations/accept`, { data: { email, token } })
    expect(accepted.status()).toBe(204)
    const reused = await invitee.post(`${baseURL}/v1/auth/workspace/invitations/accept`, { data: { email, token } })
    expect(reused.status()).toBe(400)
    const inviteeLogin = await invitee.post(`${baseURL}/v1/auth/login`, { data: { email: inviteeEmail, password } })
    expect(inviteeLogin.ok(), `invited user login returned ${inviteeLogin.status()}: ${await inviteeLogin.text()}`).toBeTruthy()
    const invitedSession = await inviteeLogin.json() as { user: { workspace_id: string; role: string } }
    expect(invitedSession.user.workspace_id).toBe(ownerBody.user.workspace_id)
    expect(invitedSession.user.role).toBe('viewer')
    const workspaceRead = await invitee.get(`${baseURL}/v1/accounts?limit=1`, {
      headers: { 'X-Workspace-ID': ownerBody.user.workspace_id },
    })
    expect(workspaceRead.status()).toBe(200)
    const deniedWrite = await invitee.post(`${baseURL}/v1/accounts`, {
      headers: { 'X-Workspace-ID': ownerBody.user.workspace_id },
      data: { owner_name: 'Should not be created', currency: 'BRL' },
    })
    expect(deniedWrite.status()).toBe(403)
  } finally {
    await owner.dispose()
    await invitee.dispose()
    await api.dispose()
  }
})
