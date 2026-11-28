import { Link, useParams } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { api } from '../api'
import { useAsync, useFilter } from '../hooks'
import { bytes, count, dateTime, isMAC, normMAC } from '../format'
import { FilterBar } from '../components/FilterBar'
import { GeoTag } from '../components/Geo'

/** Which addresses one device (MAC) used over time. */
export function MacHistoryPage() {
  const { t, i18n } = useTranslation()
  const { mac: param } = useParams()
  const [filter, setFilter] = useFilter()
  const mac = param && isMAC(param) ? normMAC(param) : null
  const rep = useAsync(() => (mac ? api.mac(mac, filter) : Promise.resolve(null)), [mac, filter])
  const list = rep.data?.addresses ?? []
  const lng = i18n.language

  return (
    <>
      <div className="flex flex-col">
        <h1 className="m-0 font-display text-[26px] font-semibold">{t('mac.title')}</h1>
        <span className="text-muted text-[13px]">{rep.data?.name ? `${rep.data.name} · ` : ''}{mac ?? param}</span>
      </div>
      <FilterBar filter={filter} onChange={setFilter} />
      {!mac && <p className="text-danger m-0">{t('mac.invalid')}</p>}
      {rep.error && <p className="text-danger">{t('common.error', { msg: rep.error })}</p>}
      {mac && rep.data && list.length === 0 && <div className="card p-4 text-soft">{t('mac.none')}</div>}
      {list.length > 0 && (
        <section className="card p-4 flex flex-col gap-2">
          <h2 className="m-0 text-[15px] font-semibold">{t('mac.addresses')}</h2>
          <p className="m-0 text-[13px] text-muted">{t('mac.hint')}</p>
          <div className="overflow-x-auto">
            <table className="data min-w-[680px]">
              <thead>
                <tr>
                  <th>{t('mac.address')}</th><th>{t('mac.firstSeen')}</th><th>{t('mac.lastSeen')}</th>
                  <th className="num">{t('table.flows')}</th><th className="num">{t('table.traffic')}</th>
                </tr>
              </thead>
              <tbody>
                {list.map((b) => (
                  <tr key={b.addr}>
                    <td>
                      <span className="flex flex-col">
                        <Link to={`/ip/${b.addr}`}>{b.addr}</Link>
                        <GeoTag info={rep.data?.geo?.[b.addr!]} />
                      </span>
                    </td>
                    <td>{dateTime(b.first_seen, lng)}</td>
                    <td>{dateTime(b.last_seen, lng)}</td>
                    <td className="num">{count(b.flows, lng)}</td>
                    <td className="num">{bytes(b.bytes)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </section>
      )}
    </>
  )
}
