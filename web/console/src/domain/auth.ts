export type AuthUser = {
  id: string
  workspace_id: string
  role: 'owner' | 'admin' | 'operator' | 'viewer'
  first_name: string
  last_name: string
  email: string
  email_verified: boolean
  created_at: string
}

export type RegisterInput = {
  first_name: string
  last_name: string
  email: string
  password: string
}

export interface AuthPort {
  currentUser(): Promise<AuthUser | null>
  register(input: RegisterInput): Promise<AuthUser>
  login(email: string, password: string): Promise<AuthUser>
  logout(): Promise<void>
  verifyEmail(token: string): Promise<void>
  resendVerification(email: string): Promise<void>
  requestPasswordReset(email: string): Promise<void>
  resetPassword(token: string, password: string): Promise<void>
}
