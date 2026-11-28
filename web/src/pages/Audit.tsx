import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api'
import { useAsync } from '../hooks'
import { dateTime } from '../format'

const ACTIONS = ['login', 'login_failed', 'logout', 'password_changed', 'alerts_handled', 'alerts_reopened',
  'notify_saved', 'notify_test', 'unifi_saved', 'unifi_test', 'flows_exported', 'retention_saved', 'dnslog_saved']
const RANGES = ['24h', '7d', '30d', '90d']

/** Who did what in the web UI, and when. */
export function AuditPage() {
  const { t, i18n } = useTranslation()
  const [range, setRange] = useState('7d')
  const [action, setAction] = useState('')
  const log = useAsync(() => api.audit(range, action), [range, action])
  const list = log.data ?? []
  return (
    <>
      <div className="flex flex-col">
        <h1 className="m-0 font-display text-[26px] font-semibold">{t('audit.title')}</h1>
        <span className="text-muted text-[13px]">{t('audit.subtitle')}</span>
      </div>
      <div className="flex flex-wrap gap-2 items-center">
        <div className="seg" role="group" aria-label={t('range.label')}>
          {RANGES.map((r) => <button key={r} type="button" aria-pressed={range === r} onClick={() => setRange(r)}>{r}</button>)}
        </div>
        <select className="input !w-auto" value={action} onChange={(e) => setAction(e.target.value)} aria-label={t('audit.action')}>
          <option value="">{t('audit.allActions')}</option>
          {ACTIONS.map((a) => <option key={a} value={a}>{t(`audit.a.${a}`)}</option>)}
        </select>
      </div>
      {log.error && <p className="text-danger m-0">{t('common.error', { msg: log.error })}</p>}
      <section className="card p-4">
        {log.loading && !log.data ? <p className="m-0 text-soft">{t('common.loading')}</p> : list.length === 0 ? (
          <p className="m-0 text-soft">{t('audit.empty')}</p>
        ) : (
          <div className="overflow-x-auto">
            <table className="data min-w-[760px]">
              <thead>
                <tr><th>{t('audit.time')}</th><th>{t('audit.user')}</th><th>{t('audit.client')}</th><th>{t('audit.action')}</th><th>{t('audit.target')}</th><th>{t('audit.result')}</th></tr>
              </thead>
              <tbody>
                {list.map((e, i) => (
                  <tr key={i}>
                    <td className="whitespace-nowrap">{dateTime(e.ts, i18n.language)}</td>
                    <td>{e.user || '–'}</td>
                    <td className="font-mono text-[12px]">{e.client}</td>
                    <td>{t(`audit.a.${e.action}`, { defaultValue: e.action })}</td>
                    <td className="max-w-[320px] break-words">{[e.target, e.detail].filter(Boolean).join(' · ') || '–'}</td>
                    <td>{e.ok ? <span className="text-accent">{t('audit.ok')}</span> : <span className="text-danger">{t('audit.failed')}</span>}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </>
  )
}
