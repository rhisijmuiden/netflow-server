import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from 'react'
import { api, LOGGED_OUT, type Session } from './api'
import { LoginPage } from './pages/Login'
import { FirstPasswordPage } from './pages/FirstPassword'

interface AuthCtx {
  session: Session
  logout: () => Promise<void>
}

const Ctx = createContext<AuthCtx | null>(null)

export function useAuth() {
  const c = useContext(Ctx)
  if (!c) throw new Error('useAuth outside AuthGate')
  return c
}

/** Shows the login page until there is a session, then the app. */
export function AuthGate({ children }: { children: ReactNode }) {
  // undefined = still checking, null = not signed in
  const [session, setSession] = useState<Session | null | undefined>(undefined)

  useEffect(() => {
    api.me().then(setSession, () => setSession(null))
    const onOut = () => setSession(null)
    window.addEventListener(LOGGED_OUT, onOut)
    return () => window.removeEventListener(LOGGED_OUT, onOut)
  }, [])

  const logout = useCallback(async () => {
    try {
      await api.logout()
    } finally {
      setSession(null)
    }
  }, [])

  if (session === undefined) return <div className="min-h-screen bg-bg" aria-busy="true" />
  if (session === null) return <LoginPage onLogin={setSession} />
  if (session.must_change) {
    return <FirstPasswordPage user={session.user} onDone={() => setSession({ ...session, must_change: false })} onLogout={logout} />
  }
  return <Ctx.Provider value={{ session, logout }}>{children}</Ctx.Provider>
}
