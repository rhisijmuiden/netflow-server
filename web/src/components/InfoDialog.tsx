import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api'
import { useAsync } from '../hooks'
import { count, duration } from '../format'

export function InfoDialog({ onClose }: { onClose: () => void }) {
  const { t, i18n } = useTranslation()
  const info = useAsync(() => api.info(), [])
  const [checked, setChecked] = useState(false)
  const ref = useRef<HTMLDialogElement>(null)

  useEffect(() => {
    const d = ref.current
    if (d && !d.open) d.showModal()
  }, [])

  const i = info.data
  return (
    <dialog
      ref={ref}
      onClose={onClose}
      aria-labelledby="info-title"
      className="m-auto w-[calc(100%-32px)] max-w-[460px] bg-surface text-fg border border-line rounded-2xl p-6 backdrop:bg-black/70"
    >
      <div className="flex items-center gap-3 mb-4">
        <h2 id="info-title" className="m-0 font-display text-xl grow">{t('info.title')}</h2>
        <button type="button" className="btn !min-h-11 !min-w-11 !px-0" aria-label={t('info.close')} onClick={() => ref.current?.close()}>×</button>
      </div>
      {info.error && <p className="text-danger">{t('common.error', { msg: info.error })}</p>}
      {i && (
        <dl className="grid grid-cols-2 gap-x-4 gap-y-2 text-[13px] m-0">
          <dt className="text-muted">{t('info.version')}</dt><dd className="m-0">{i.version}</dd>
          <dt className="text-muted">{t('info.channel')}</dt><dd className="m-0">{i.channel === 'test' ? 'Test' : 'Production'} · {i.branch}</dd>
          <dt className="text-muted">{t('info.commit')}</dt><dd className="m-0">{i.commit.slice(0, 7)} · {i.build_date}</dd>
          <dt className="text-muted">{t('info.uptime')}</dt><dd className="m-0">{duration(i.uptime_secs * 1000)}</dd>
          <dt className="text-muted">{t('info.collector')}</dt><dd className="m-0">UDP {i.collector}</dd>
          <dt className="text-muted">{t('info.written')}</dt><dd className="m-0">{count(i.flows_written, i18n.language)}</dd>
          <dt className="text-muted">{t('info.retention')}</dt><dd className="m-0">{t('info.days', { n: i.retention_days })}</dd>
        </dl>
      )}
      <div className="seg w-full mt-5" role="group" aria-label={t('info.channel')}>
        <button type="button" className="flex-1" aria-pressed={i?.channel !== 'test'} disabled>Production</button>
        <button type="button" className="flex-1" aria-pressed={i?.channel === 'test'} disabled>Test</button>
      </div>
      <div className="flex gap-2.5 flex-wrap mt-4">
        <button type="button" className="btn flex-1" onClick={() => setChecked(true)}>{t('info.check')}</button>
        <button type="button" className="btn btn-primary flex-1" disabled>{t('info.updateNow')}</button>
      </div>
      {checked && <p className="text-muted text-[13px] mt-3 mb-0">{t('info.updatesSoon')}</p>}
    </dialog>
  )
}
