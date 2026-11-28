import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PasswordForm } from './PasswordForm'

export function PasswordDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation()
  const ref = useRef<HTMLDialogElement>(null)
  const [done, setDone] = useState(false)

  useEffect(() => {
    const d = ref.current
    if (d && !d.open) d.showModal()
  }, [])

  return (
    <dialog
      ref={ref}
      onClose={onClose}
      aria-labelledby="pw-title"
      className="m-auto w-[calc(100%-32px)] max-w-[420px] bg-surface text-fg border border-line rounded-2xl p-6 backdrop:bg-black/70"
    >
      <div className="flex items-center gap-3 mb-4">
        <h2 id="pw-title" className="m-0 font-display text-xl grow">{t('auth.changePassword')}</h2>
        <button type="button" className="btn !min-h-11 !min-w-11 !px-0" aria-label={t('info.close')} onClick={() => ref.current?.close()}>×</button>
      </div>
      {done ? (
        <>
          <div className="alert alert-ok" role="status">{t('auth.saved')}</div>
          <button type="button" className="btn btn-primary w-full mt-4" onClick={() => ref.current?.close()}>{t('info.close')}</button>
        </>
      ) : (
        <PasswordForm onDone={() => setDone(true)} onCancel={() => ref.current?.close()} />
      )}
    </dialog>
  )
}
