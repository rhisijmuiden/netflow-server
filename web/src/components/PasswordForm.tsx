import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { api, ApiError } from '../api'
import { PasswordInput } from './PasswordInput'

const MIN = 10

/** Current + new + repeat. Calls onDone after the server accepted the change. */
export function PasswordForm({ onDone, onCancel, cancelLabel }: { onDone: () => void; onCancel?: () => void; cancelLabel?: string }) {
  const { t } = useTranslation()
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [repeat, setRepeat] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  async function submit(e: FormEvent) {
    e.preventDefault()
    setError(null)
    if ([...next].length < MIN) return setError(t('auth.tooShort', { n: MIN }))
    if (next !== repeat) return setError(t('auth.mismatch'))
    setBusy(true)
    try {
      await api.changePassword(current, next)
      onDone()
    } catch (err) {
      const code = err instanceof ApiError ? err.code : ''
      setError(
        code === 'wrong_current' ? t('auth.wrongCurrent')
          : code === 'too_short' ? t('auth.tooShort', { n: MIN })
            : t('common.error', { msg: (err as Error).message }),
      )
    } finally {
      setBusy(false)
    }
  }

  return (
    <form onSubmit={submit} className="flex flex-col gap-4" noValidate>
      <div className="field">
        <label htmlFor="pw-current">{t('auth.current')}</label>
        <PasswordInput id="pw-current" autoComplete="current-password" value={current} onChange={(e) => setCurrent(e.target.value)} required autoFocus />
      </div>
      <div className="field">
        <label htmlFor="pw-new">{t('auth.new')}</label>
        <PasswordInput id="pw-new" autoComplete="new-password" value={next} onChange={(e) => setNext(e.target.value)} required aria-describedby="pw-hint" />
        <span id="pw-hint" className="text-[12px] text-muted">{t('auth.hint', { n: MIN })}</span>
      </div>
      <div className="field">
        <label htmlFor="pw-repeat">{t('auth.confirm')}</label>
        <PasswordInput id="pw-repeat" autoComplete="new-password" value={repeat} onChange={(e) => setRepeat(e.target.value)} required />
      </div>
      {error && <div className="alert" role="alert">{error}</div>}
      <div className="flex gap-2.5 flex-wrap">
        {onCancel && <button type="button" className="btn flex-1" onClick={onCancel}>{cancelLabel ?? t('auth.cancel')}</button>}
        <button type="submit" className="btn btn-primary flex-1" disabled={busy}>{busy ? t('auth.saving') : t('auth.save')}</button>
      </div>
    </form>
  )
}
