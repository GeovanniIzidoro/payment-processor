import type { AuthPort, AuthUser, RegisterInput } from '../../domain/auth'

const sessionExpiredEvent = 'flowstate:session-expired'

export class HttpAuthAdapter implements AuthPort {
  private readonly fetcher: typeof fetch

  constructor(fetcher: typeof fetch = globalThis.fetch.bind(globalThis)) {
    this.fetcher = fetcher
  }

  async currentUser(): Promise<AuthUser | null> {
    try {
      const response = await this.request('/v1/auth/me')
      return readUser(response)
    } catch (error) {
      if (error instanceof AuthRequestError && error.status === 401) return null
      throw error
    }
  }

  async register(input: RegisterInput): Promise<AuthUser> {
    const response = await this.request('/v1/auth/register', {
      method: 'POST',
      body: JSON.stringify(input),
    })
    return readUser(response)
  }

  async login(email: string, password: string): Promise<AuthUser> {
    const response = await this.request('/v1/auth/login', {
      method: 'POST',
      body: JSON.stringify({ email, password }),
    })
    return readUser(response)
  }

  async logout(): Promise<void> {
    await this.request('/v1/auth/logout', { method: 'POST' })
  }

  async verifyEmail(token: string): Promise<void> {
    await this.request('/v1/auth/email-verification/verify', {
      method: 'POST',
      body: JSON.stringify({ token }),
    })
  }

  async resendVerification(email: string): Promise<void> {
    await this.request('/v1/auth/email-verification/resend', {
      method: 'POST',
      body: JSON.stringify({ email }),
    })
  }

  async requestPasswordReset(email: string): Promise<void> {
    await this.request('/v1/auth/password-reset/request', {
      method: 'POST',
      body: JSON.stringify({ email }),
    })
  }

  async resetPassword(token: string, password: string): Promise<void> {
    await this.request('/v1/auth/password-reset/confirm', {
      method: 'POST',
      body: JSON.stringify({ token, password }),
    })
  }

  private async request(path: string, init: RequestInit = {}): Promise<unknown> {
    const response = await this.fetcher(path, {
      ...init,
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json', ...init.headers },
    })
    if (response.status === 401 && path === '/v1/auth/me' && typeof window !== 'undefined') {
      window.dispatchEvent(new Event(sessionExpiredEvent))
    }
    if (!response.ok) {
      const body: unknown = await response.json().catch(() => null)
      const code = isRecord(body) && typeof body.error === 'string'
        ? body.error
        : 'request_failed'
      throw new AuthRequestError(code, response.status)
    }
    if (response.status === 204) return undefined
    return response.json()
  }
}

export class AuthRequestError extends Error {
  readonly status: number

  constructor(message: string, status: number) {
    super(message)
    this.status = status
    this.name = 'AuthRequestError'
  }
}

function readUser(value: unknown): AuthUser {
  if (!isRecord(value) || !isRecord(value.user)) {
    throw new AuthRequestError('invalid_response', 502)
  }
  const user = value.user
  if (
    typeof user.id !== 'string'
    || typeof user.workspace_id !== 'string'
    || (user.role !== 'owner' && user.role !== 'admin' && user.role !== 'operator' && user.role !== 'viewer')
    || typeof user.first_name !== 'string'
    || typeof user.last_name !== 'string'
    || typeof user.email !== 'string'
    || typeof user.email_verified !== 'boolean'
    || typeof user.created_at !== 'string'
  ) {
    throw new AuthRequestError('invalid_response', 502)
  }
  return {
    id: user.id,
    workspace_id: user.workspace_id,
    role: user.role,
    first_name: user.first_name,
    last_name: user.last_name,
    email: user.email,
    email_verified: user.email_verified,
    created_at: user.created_at,
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null
}
