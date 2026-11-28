import { useTranslation } from 'react-i18next'
import { api } from '../api'
import { useAsync, useTick } from '../hooks'
import { count, dateTime } from '../format'

const VERSION_NAME: Record<number, string> = { 5: 'NetFlow v5', 9: 'NetFlow v9', 10: 'IPFIX' }

export function ExportersPage() {
  const { t, i18n } = useTranslation()
  const tick = useTick(10000)
  const ex = useAsync(() => api.exporters(), [tick])
  const info = useAsync(() => api.info(), [])
  const port = info.data?.collector.replace(/^.*:/, '') ?? '2055'
  const list = ex.data ?? []

  return (
    <>
      <div className="flex flex-col">
        <h1 className="m-0 font-display text-[26px] font-semibold">{t('exporters.title')}</h1>
        <span className="text-muted text-[13px]">{t('exporters.subtitle')}</span>
      </div>
      <div className="card p-4 text-soft">{t('exporters.howto', { port })}</div>
      {ex.error && <p className="text-danger">{t('common.error', { msg: ex.error })}</p>}
      <section className="card p-4">
        {list.length === 0 ? (
          <p className="m-0 text-muted">{t('exporters.empty')}</p>
        ) : (
          <div className="overflow-x-auto">
            <table className="data min-w-[720px]">
              <thead>
                <tr>
                  <th>{t('exporters.address')}</th><th>{t('exporters.versions')}</th>
                  <th className="num">{t('exporters.packets')}</th><th className="num">{t('exporters.flows')}</th>
                  <th className="num">{t('exporters.errors')}</th><th>{t('exporters.firstSeen')}</th><th>{t('exporters.lastSeen')}</th>
                </tr>
              </thead>
              <tbody>
                {list.map((e) => (
                  <tr key={e.address}>
                    <td className="font-medium">{e.address}</td>
                    <td>{e.versions.map((v) => VERSION_NAME[v] ?? `v${v}`).join(', ')}</td>
                    <td className="num">{count(e.packets, i18n.language)}</td>
                    <td className="num">{count(e.flows, i18n.language)}</td>
                    <td className={`num ${e.errors > 0 ? 'text-warning' : ''}`}>{count(e.errors, i18n.language)}</td>
                    <td>{dateTime(e.first_seen, i18n.language)}</td>
                    <td>{dateTime(e.last_seen, i18n.language)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        {list.some((e) => e.errors > 0) && <p className="text-muted text-xs mb-0 mt-3">{t('exporters.errorsHint')}</p>}
      </section>
    </>
  )
}
