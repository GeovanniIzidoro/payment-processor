import { describe, expect, it, vi } from 'vitest'
import { AuthRequestError, HttpAuthAdapter } from './HttpAuthAdapter'

const user = {
  id: 'user-1',
  workspace_id: 'workspace-1',
  role: 'owner',
  first_name: 'Ada',
  last_name: 'Lovelace',
  email: 'ada@example.com',
  email_verified: true,
  created_at: '2025-01-02T03:04:05Z',
}

describe('HttpAuthAdapter', () => {
  it('loads the current account with same-origin cookie credentials', async () => {
    const fetcher = vi.fn<typeof fetch>().mockResolvedValue(
      new Response(JSON.stringify({ user }), { status: 200 }),
    )
    const adapter = new HttpAuthAdapter(fetcher)

    await expect(adapter.currentUser()).resolves.toEqual(user)
    expect(fetcher).toHaveBeenCalledWith('/v1/auth/me', {
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
    })
  })

  it('submits registration fields without confirmation-only data', async () => {
    const fetcher = vi.fn<typeof fetch>().mockResolvedValue(
      new Response(JSON.stringify({ user }), { status: 201 }),
    )
    const adapter = new HttpAuthAdapter(fetcher)

    await adapter.register({
      first_name: 'Ada',
      last_name: 'Lovelace',
      email: 'ada@example.com',
      password: 'a sufficiently long password',
    })

    expect(fetcher).toHaveBeenCalledWith('/v1/auth/register', {
      method: 'POST',
      body: JSON.stringify({
        first_name: 'Ada',
        last_name: 'Lovelace',
        email: 'ada@example.com',
        password: 'a sufficiently long password',
      }),
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
    })
  })

  it('treats a missing session as unauthenticated', async () => {
    const fetcher = vi.fn<typeof fetch>().mockResolvedValue(new Response(null, { status: 401 }))
    const adapter = new HttpAuthAdapter(fetcher)

    await expect(adapter.currentUser()).resolves.toBeNull()
  })

  it('preserves stable API error codes for localized UI messages', async () => {
    const fetcher = vi.fn<typeof fetch>().mockResolvedValue(
      new Response(JSON.stringify({ error: 'email_not_verified' }), { status: 403 }),
    )
    const adapter = new HttpAuthAdapter(fetcher)

    await expect(adapter.login('ada@example.com', 'password'))
      .rejects.toMatchObject({ message: 'email_not_verified', status: 403 })
  })

  it('rejects malformed user responses rather than accepting incomplete account data', async () => {
    const fetcher = vi.fn<typeof fetch>().mockResolvedValue(
      new Response(JSON.stringify({ user: { id: 'user-1' } }), { status: 200 }),
    )
    const adapter = new HttpAuthAdapter(fetcher)

    await expect(adapter.currentUser()).rejects.toBeInstanceOf(AuthRequestError)
  })
})
