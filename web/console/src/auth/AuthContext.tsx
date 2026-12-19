import { useCallback, useEffect, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { AuthService } from '../application/auth'
import type { AuthUser, RegisterInput } from '../domain/auth'
import { HttpAuthAdapter } from '../infrastructure/http/HttpAuthAdapter'
import { AuthContext } from './context'

const auth = new AuthService(new HttpAuthAdapter())

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<AuthUser | null>(null)
  const [loading, setLoading] = useState(true)
  const authEpoch = useRef(0)

  useEffect(() => {
    let active = true
    const handleExpiredSession = () => {
      authEpoch.current += 1
      setUser(null)
      setLoading(false)
    }
    const refreshUser = () => {
      const requestEpoch = authEpoch.current
      void auth.currentUser().then(
        (currentUser) => {
          if (active && requestEpoch === authEpoch.current) setUser(currentUser)
        },
        () => {
          if (active) setLoading(false)
        },
      ).finally(() => {
        if (active) setLoading(false)
      })
    }
    window.addEventListener('flowstate:session-expired', handleExpiredSession)
    refreshUser()
    const interval = window.setInterval(refreshUser, 60_000)
    return () => {
      active = false
      window.removeEventListener('flowstate:session-expired', handleExpiredSession)
      window.clearInterval(interval)
    }
  }, [])

  const login = useCallback(async (email: string, password: string) => {
    authEpoch.current += 1
    const requestEpoch = authEpoch.current
    const authenticatedUser = await auth.login(email, password)
    if (requestEpoch === authEpoch.current) setUser(authenticatedUser)
    return authenticatedUser
  }, [])
  const register = useCallback((input: RegisterInput) => auth.register(input), [])
  const logout = useCallback(async () => {
    authEpoch.current += 1
    await auth.logout()
    setUser(null)
  }, [])
  const verifyEmail = useCallback((token: string) => auth.verifyEmail(token), [])
  const resendVerification = useCallback((email: string) => auth.resendVerification(email), [])
  const requestPasswordReset = useCallback((email: string) => auth.requestPasswordReset(email), [])
  const resetPassword = useCallback(async (token: string, password: string) => {
    await auth.resetPassword(token, password)
    authEpoch.current += 1
    setUser(null)
  }, [])

  return (
    <AuthContext.Provider value={{
      user,
      loading,
      login,
      register,
      logout,
      verifyEmail,
      resendVerification,
      requestPasswordReset,
      resetPassword,
    }}>
      {children}
    </AuthContext.Provider>
  )
}
