import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { api, ApiError, type Session } from '../api'
import { AuthShell } from '../components/AuthShell'
import { PasswordInput } from '../components/PasswordInput'

export function LoginPage({ onLogin }: { onLogin: (s: Session) => void }) {
  const { t } = useTranslation()
  const [username, setUsername] = useState('admin')
  const [password, setPassword] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  async function submit(e: FormEvent) {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      onLogin(await api.login(username, password))
    } catch (err) {
      const status = err instanceof ApiError ? err.status : 0
      setError(status === 429 ? t('auth.locked') : status === 401 ? t('auth.invalid') : t('common.error', { msg: (err as Error).message }))
      setPassword('')
    } finally {
      setBusy(false)
    }
  }

  return (
    <AuthShell>
      <h1 className="m-0 font-display text-[24px] font-semibold">{t('auth.signIn')}</h1>
      <p className="mt-1 mb-6 text-muted">{t('auth.signInTo')}</p>
      <form onSubmit={submit} className="flex flex-col gap-4">
        <div className="field">
          <label htmlFor="login-user">{t('auth.username')}</label>
          <input id="login-user" className="input" autoComplete="username" autoCapitalize="none" spellCheck={false} value={username} onChange={(e) => setUsername(e.target.value)} required />
        </div>
        <div className="field">
          <label htmlFor="login-pass">{t('auth.password')}</label>
          <PasswordInput id="login-pass" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} required autoFocus aria-invalid={!!error} />
        </div>
        {error && <div className="alert" role="alert">{error}</div>}
        <button type="submit" className="btn btn-primary !min-h-11 mt-1" disabled={busy || !password}>{busy ? t('auth.busy') : t('auth.submit')}</button>
      </form>
      <details className="mt-5 text-[12px] text-muted">
        <summary className="cursor-pointer">{t('auth.forgotTitle')}</summary>
        <p className="mb-0 mt-2">{t('auth.forgot')}</p>
      </details>
    </AuthShell>
  )
}
