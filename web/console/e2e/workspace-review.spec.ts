import { expect, test } from '@playwright/test'

const workspaceId = '7f6f47bd-5c72-4a61-b153-99b723c028c1'
const paymentId = '12345678-9abc-4def-8123-12345678cdef'
const accountId = '00112233-4455-6677-8899-aabbccddeeff'

test('keeps review decisions scoped and shows the completed decision', async ({ page }) => {
  let reviewOpen = true
  let decisionRequest: { workspace: string | undefined; body: unknown } | undefined

  await page.route('**/healthz', (route) => route.fulfill({ status: 200, body: 'ok' }))
  await page.route('**/v1/auth/me', (route) => route.fulfill({
    status: 200,
    contentType: 'application/json',
    body: JSON.stringify({ user: {
      id: 'user-1',
      workspace_id: workspaceId,
      role: 'operator',
      first_name: 'Geovanni',
      last_name: 'Operator',
      email: 'geovanni@example.test',
      email_verified: true,
      created_at: '2026-12-01T12:00:00Z',
    } }),
  }))
  await page.route('**/v1/accounts?limit=100', (route) => route.fulfill({
    status: 200,
    contentType: 'application/json',
    body: JSON.stringify({ accounts: [{
      account_id: accountId,
      owner_name: 'Workspace account',
      currency: 'BRL',
      created_at_unix_ms: Date.now(),
    }] }),
  }))
  await page.route('**/v1/payments/recent?limit=100', (route) => route.fulfill({
    status: 200,
    contentType: 'application/json',
    body: JSON.stringify({ payments: [{
      payment_id: paymentId,
      account_id: accountId,
      amount_cents: 180000,
      currency: 'BRL',
      status: 'manual_review',
      risk_score: 0.78,
      reasons: ['risk_score_high'],
      merchant_category: 'electronics',
      created_at_unix_ms: Date.now(),
    }] }),
  }))
  await page.route('**/v1/reviews?limit=100', async (route) => {
    const reviews = reviewOpen ? [{
      payment_id: paymentId,
      account_name: 'Workspace account',
      account_id: accountId,
      status: 'resolved',
      report: 'A revisão foi concluída e aguarda decisão do operador.',
      recommendation: 'approve',
      decision: '',
      decided_by: '',
      decision_reason: '',
      decision_history: [],
      amount_cents: 180000,
      currency: 'BRL',
      merchant_category: 'electronics',
      risk_score: 0.78,
      created_at_unix_ms: Date.now(),
      updated_at_unix_ms: Date.now(),
    }] : []
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ reviews }) })
  })
  await page.route('**/v1/events/stream?workspace_id=*', (route) => route.fulfill({
    status: 200,
    contentType: 'text/event-stream',
    body: ': connected\n\n',
  }))
  await page.route('**/v1/reviews/*/stream?workspace_id=*', (route) => route.fulfill({
    status: 200,
    contentType: 'text/event-stream',
    body: ': connected\n\n',
  }))
  await page.route('**/v1/reviews/*/decision', async (route) => {
    decisionRequest = {
      workspace: route.request().headers()['x-workspace-id'],
      body: route.request().postDataJSON(),
    }
    reviewOpen = false
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ payment_id: paymentId, status: 'approved' }) })
  })

  await page.goto('/')
  await page.getByRole('button', { name: 'Buscar', exact: true }).click()
  await page.getByRole('textbox', { name: 'Buscar pagamentos, casos e contas…' }).fill(paymentId)
  await expect(page.getByRole('listbox', { name: 'Resultados da busca' }).getByRole('option')).toHaveCount(2)
  await page.getByRole('listbox', { name: 'Resultados da busca' }).getByRole('option').first().click()
  await expect(page.getByRole('dialog')).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.getByRole('button', { name: 'Fila de análise' })).toBeVisible()
  await page.getByRole('button', { name: 'Fila de análise' }).click()
  await page.getByRole('row', { name: /12345678/ }).click()

  await page.getByLabel('Justificativa da decisão').fill('A conta e o histórico foram verificados.')
  await page.getByRole('button', { name: 'Aprovar', exact: true }).click()
  await expect(page.getByRole('heading', { name: /Tem certeza de que deseja Aprovar este caso/ })).toBeVisible()
  await page.getByRole('button', { name: 'Confirmar', exact: true }).click()

  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(page.getByRole('status')).toContainText('aprovado com sucesso')
  await expect.poll(() => decisionRequest).toEqual({
    workspace: workspaceId,
    body: {
      decision: 'approved',
      operator: 'Geovanni Operator',
      reason: 'A conta e o histórico foram verificados.',
    },
  })
})
