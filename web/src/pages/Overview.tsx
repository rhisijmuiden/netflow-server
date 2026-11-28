import { useMemo, useState } from 'react'
import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import type { EChartsOption } from 'echarts'
import { api } from '../api'
import { useAsync, useFilter, useTick } from '../hooks'
import {
  GROUP_COLOR, bits, bytes, count, countryName, flag, protoName, protoParam, serviceGroup, serviceLabel, serviceName,
} from '../format'
import { RANGE_SECONDS } from '../components/RangePicker'
import { FilterBar } from '../components/FilterBar'
import { BarList } from '../components/BarList'
import { GeoCredit, GeoTag } from '../components/Geo'
import { EChart, cssVar } from '../components/EChart'
import { WorldMap } from '../components/WorldMap'
import { IconSearch } from '../components/Icons'

function Tile({ label, value, sub }: { label: string; value: string; sub?: string }) {
  return (
    <div className="card p-4 flex flex-col gap-1">
      <span className="text-muted text-xs">{label}</span>
      <span className="font-display text-[28px] font-semibold">{value}</span>
      {sub && <span className="text-muted text-xs">{sub}</span>}
    </div>
  )
}

const TRANSPORT_COLOR: Record<number, string> = { 6: '#2DD4BF', 17: '#60A5FA', 1: '#F59E0B', 58: '#FBBF24', 47: '#A78BFA', 50: '#F472B6' }

export function OverviewPage() {
  const { t, i18n } = useTranslation()
  const [filter, setFilter] = useFilter()
  const tick = useTick(30000)
  const ov = useAsync(() => api.overview(filter), [filter, tick])
  const info = useAsync(() => api.info(), [])
  const port = info.data?.collector.replace(/^.*:/, '') ?? '2055'
  const d = ov.data
  const lng = i18n.language
  const [country, setCountry] = useState<string | null>(null)
  const selShare = country ? (d?.all_countries ?? []).find((c) => c.key === country) : undefined

  const option = useMemo<EChartsOption>(() => {
    const step = d?.bucket_secs ?? 60
    const pts = (d?.series ?? []).map((p) => [p.t, (p.in * 8) / step])
    const muted = cssVar('--text-muted')
    return {
      grid: { left: 64, right: 16, top: 16, bottom: 32 },
      tooltip: { trigger: 'axis', valueFormatter: (v) => bits(Number(v)) },
      xAxis: { type: 'time', axisLabel: { color: muted }, axisLine: { lineStyle: { color: cssVar('--border') } } },
      yAxis: { type: 'value', axisLabel: { color: muted, formatter: (v: number) => bits(v) }, splitLine: { lineStyle: { color: cssVar('--border') } } },
      series: [{ type: 'line', name: t('overview.traffic'), data: pts, showSymbol: false, smooth: true, lineStyle: { width: 2, color: cssVar('--accent') }, areaStyle: { color: cssVar('--accent'), opacity: 0.12 } }],
    }
  }, [d, t])

  const donut = useMemo<EChartsOption>(() => ({
    tooltip: { trigger: 'item', formatter: (p) => { const x = p as { name: string; value: number; percent: number }; return `${x.name}<br/>${bytes(x.value)} · ${x.percent}%` } },
    series: [{
      type: 'pie', radius: ['58%', '86%'], avoidLabelOverlap: true, label: { show: false },
      itemStyle: { borderColor: cssVar('--surface'), borderWidth: 2 },
      data: (d?.transports ?? []).map((s) => ({ name: protoName(s.proto), value: s.bytes, itemStyle: { color: TRANSPORT_COLOR[s.proto] ?? '#94A3B8' } })),
    }],
  }), [d])

  const empty = d && d.flows === 0 && !filter.proto && !filter.port
  const narrowed = !!(filter.proto || filter.port)

  return (
    <>
      <div className="flex flex-wrap items-center gap-3">
        <div className="flex flex-col grow">
          <h1 className="m-0 font-display text-[26px] font-semibold">{t('overview.title')}</h1>
          <span className="text-muted text-[13px]">
            {narrowed ? t('overview.subtitleFiltered', { range: filter.range }) : t('overview.subtitle', { range: filter.range })}
          </span>
        </div>
        <Link to="/ip" className="flex items-center gap-2.5 min-h-[42px] min-w-[240px] px-3.5 box-border card !rounded-[10px] text-muted no-underline">
          <IconSearch /> {t('ip.placeholder')}
        </Link>
      </div>

      <FilterBar filter={filter} onChange={setFilter} />

      {ov.error && <p className="text-danger">{t('common.error', { msg: ov.error })}</p>}
      {empty && <div className="card p-4 text-soft">{t('overview.empty', { port })}</div>}
      {d && d.flows === 0 && narrowed && <div className="card p-4 text-soft">{t('filter.noMatch')}</div>}

      <div className="grid gap-4 grid-cols-[repeat(auto-fit,minmax(200px,1fr))]">
        <Tile label={t('overview.traffic')} value={d ? bytes(d.bytes) : '…'} />
        <Tile label={t('overview.avgRate')} value={d ? bits((d.bytes * 8) / RANGE_SECONDS[filter.range]) : '…'} />
        <Tile label={t('overview.flows')} value={d ? count(d.flows, lng) : '…'} />
        <Tile label={t('overview.hosts')} value={d ? count(d.hosts, lng) : '…'} />
      </div>

      <section className="card p-4">
        <h2 className="m-0 mb-2 text-[15px] font-semibold">{t('overview.chart')}</h2>
        <EChart option={option} height={260} label={t('overview.chart')} />
      </section>

      <div className="flex flex-wrap gap-4">
        <section className="card p-4 flex-[2_1_460px] min-w-0 flex flex-col gap-2">
          <div className="flex items-baseline gap-2 flex-wrap">
            <h2 className="m-0 text-[15px] font-semibold grow">{t('overview.services')}</h2>
            <span className="text-[11px] text-muted">{t('overview.servicesHint')}</span>
          </div>
          <BarList
            empty={t('overview.noData')}
            total={d?.bytes}
            items={(d?.services ?? []).map((s) => {
              const pp = protoParam(s.proto)
              const portStr = s.port ? String(s.port) : undefined
              const active = filter.proto === pp && (filter.port ?? undefined) === portStr
              return {
                key: `${s.proto}/${s.port}`,
                label: serviceName(s.proto, s.port),
                sub: `${s.port ? `${protoName(s.proto)}/${s.port} · ` : ''}${t('overview.flowsHosts', { flows: count(s.flows, lng), hosts: count(s.hosts, lng) })}`,
                bytes: s.bytes,
                color: GROUP_COLOR[serviceGroup(s.proto, s.port)],
                active,
                onClick: () => setFilter(active ? { proto: undefined, port: undefined } : { proto: pp, port: portStr }),
              }
            })}
          />
        </section>

        <section className="card p-4 flex-[1_1_280px] min-w-0 flex flex-col gap-2">
          <h2 className="m-0 text-[15px] font-semibold">{t('overview.transports')}</h2>
          {(d?.transports ?? []).length > 0 && <EChart option={donut} height={180} label={t('overview.transports')} />}
          <BarList
            empty={t('overview.noData')}
            total={d?.bytes}
            items={(d?.transports ?? []).map((s) => {
              const pp = protoParam(s.proto)
              const active = filter.proto === pp && !filter.port
              return {
                key: String(s.proto), label: protoName(s.proto), bytes: s.bytes, color: TRANSPORT_COLOR[s.proto] ?? '#94A3B8', active,
                sub: t('overview.flowsHosts', { flows: count(s.flows, lng), hosts: count(s.hosts, lng) }),
                onClick: () => setFilter(active ? { proto: undefined, port: undefined } : { proto: pp, port: undefined }),
              }
            })}
          />
        </section>
      </div>

      <section className="card p-4">
        <h2 className="m-0 mb-2 text-[15px] font-semibold">
          {t('overview.top')}{narrowed && <span className="text-muted font-normal text-[13px]"> · {t('filter.filtered')}</span>}
        </h2>
        <div className="overflow-x-auto">
          <table className="data min-w-[720px]">
            <thead>
              <tr>
                <th>{t('table.source')}</th><th>{t('table.destination')}</th><th>{t('table.protocol')}</th>
                <th className="num">{t('table.flows')}</th><th className="num">{t('table.traffic')}</th>
              </tr>
            </thead>
            <tbody>
              {(d?.top ?? []).map((r, i) => (
                <tr key={i}>
                  <td><span className="flex flex-col"><Link to={`/ip/${r.src}`}>{r.src}</Link><GeoTag info={d?.geo?.[r.src]} /></span></td>
                  <td><span className="flex flex-col"><Link to={`/ip/${r.dst}`}>{r.dst}</Link><GeoTag info={d?.geo?.[r.dst]} /></span></td>
                  <td>{serviceLabel(r.proto, r.port)}</td>
                  <td className="num">{count(r.flows, lng)}</td>
                  <td className="num font-semibold">{bytes(r.bytes)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>

      {info.data?.geoip_ready && (
        <div className="flex flex-wrap gap-4">
          <section className="card p-4 flex-[3_1_560px] min-w-0 flex flex-col gap-2">
            <div className="flex items-baseline gap-2 flex-wrap">
              <h2 className="m-0 text-[15px] font-semibold grow">{t('overview.map')}</h2>
              <span className="text-[11px] text-muted">{t('overview.mapHint')}</span>
            </div>
            <WorldMap data={d?.all_countries ?? []} home={d?.home_country} selected={country} onSelect={setCountry} />
          </section>
          <section className="card p-4 flex-[1_1_300px] min-w-0 flex flex-col gap-2">
            {country ? (
              <>
                <div className="flex items-center gap-2">
                  <h2 className="m-0 text-[15px] font-semibold grow">{flag(country)} {countryName(country, lng)}</h2>
                  <button type="button" className="btn !min-h-9 !px-2.5" aria-label={t('info.close')} onClick={() => setCountry(null)}>×</button>
                </div>
                {selShare && (
                  <p className="m-0 text-[13px] text-soft">
                    {bytes(selShare.bytes)} · {t('overview.hostsCount', { n: count(selShare.hosts, lng) })} · {count(selShare.flows, lng)} flows
                  </p>
                )}
                <h3 className="m-0 mt-2 text-[13px] font-semibold text-soft">{t('overview.busiestThere')}</h3>
                <ul className="m-0 p-0 list-none flex flex-col gap-1">
                  {(d?.country_hosts?.[country] ?? []).map((h) => (
                    <li key={h.addr} className="flex items-center gap-2 min-h-11 px-2 rounded-lg hover:bg-surface-2">
                      <span className="flex flex-col grow min-w-0">
                        <Link to={`/ip/${h.addr}`} className="truncate">{h.addr}</Link>
                        {(h.host || h.org) && <span className="text-[11px] text-muted truncate" title={h.org}>{h.host ?? h.org}</span>}
                      </span>
                      <span className="text-[13px] font-semibold">{bytes(h.bytes)}</span>
                    </li>
                  ))}
                </ul>
              </>
            ) : (
              <>
                <h2 className="m-0 text-[15px] font-semibold">{t('overview.countries')}</h2>
                <BarList
                  empty={t('overview.noData')}
                  items={(d?.countries ?? []).map((c) => ({
                    key: c.key,
                    label: <>{flag(c.key)} {c.key === '??' ? t('geo.unknown') : countryName(c.key, lng)}</>,
                    sub: t('overview.hostsCount', { n: count(c.hosts, lng) }),
                    bytes: c.bytes,
                    onClick: c.key === '??' ? undefined : () => setCountry(c.key),
                  }))}
                />
              </>
            )}
          </section>
        </div>
      )}

      {info.data?.geoip_ready && (
        <div className="flex flex-wrap gap-4">
          <section className="card p-4 flex-[1_1_100%] min-w-0 flex flex-col gap-2">
            <h2 className="m-0 text-[15px] font-semibold">{t('overview.networks')}</h2>
            <BarList
              empty={t('overview.noData')}
              items={(d?.asns ?? []).map((a) => ({
                key: a.key, label: a.name || `AS${a.key}`, sub: `AS${a.key} · ${t('overview.hostsCount', { n: count(a.hosts, lng) })}`, bytes: a.bytes, color: '#A78BFA',
              }))}
            />
          </section>
        </div>
      )}
      {info.data?.geoip_ready && <div className="text-right -mt-2"><GeoCredit /></div>}
    </>
  )
}
