import type { AuthPort, AuthUser, RegisterInput } from '../domain/auth'

export class AuthService {
  private readonly auth: AuthPort

  constructor(auth: AuthPort) {
    this.auth = auth
  }

  currentUser(): Promise<AuthUser | null> {
    return this.auth.currentUser()
  }

  register(input: RegisterInput): Promise<AuthUser> {
    return this.auth.register(input)
  }

  login(email: string, password: string): Promise<AuthUser> {
    return this.auth.login(email, password)
  }

  logout(): Promise<void> {
    return this.auth.logout()
  }

  verifyEmail(token: string): Promise<void> {
    return this.auth.verifyEmail(token)
  }

  resendVerification(email: string): Promise<void> {
    return this.auth.resendVerification(email)
  }

  requestPasswordReset(email: string): Promise<void> {
    return this.auth.requestPasswordReset(email)
  }

  resetPassword(token: string, password: string): Promise<void> {
    return this.auth.resetPassword(token, password)
  }
}
