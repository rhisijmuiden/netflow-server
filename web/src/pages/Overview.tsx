import { useMemo, useState } from 'react'
import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import type { EChartsOption } from 'echarts'
import { api, type Range } from '../api'
import { useAsync, useTick } from '../hooks'
import { bits, bytes, count, serviceLabel } from '../format'
import { RangePicker, RANGE_SECONDS } from '../components/RangePicker'
import { EChart, cssVar } from '../components/EChart'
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

export function OverviewPage() {
  const { t, i18n } = useTranslation()
  const [range, setRange] = useState<Range>('24h')
  const tick = useTick(30000)
  const ov = useAsync(() => api.overview(range), [range, tick])
  const info = useAsync(() => api.info(), [])
  const port = info.data?.collector.replace(/^.*:/, '') ?? '2055'

  const option = useMemo<EChartsOption>(() => {
    const d = ov.data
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
  }, [ov.data, t])

  const d = ov.data
  const empty = d && d.flows === 0

  return (
    <>
      <div className="flex flex-wrap items-center gap-3">
        <div className="flex flex-col grow">
          <h1 className="m-0 font-display text-[26px] font-semibold">{t('overview.title')}</h1>
          <span className="text-muted text-[13px]">{t('overview.subtitle', { range })}</span>
        </div>
        <Link to="/ip" className="flex items-center gap-2.5 min-h-[42px] min-w-[240px] px-3.5 box-border card !rounded-[10px] text-muted no-underline">
          <IconSearch /> {t('ip.placeholder')}
        </Link>
        <RangePicker value={range} onChange={setRange} />
      </div>

      {ov.error && <p className="text-danger">{t('common.error', { msg: ov.error })}</p>}
      {empty && <div className="card p-4 text-soft">{t('overview.empty', { port })}</div>}

      <div className="grid gap-4 grid-cols-[repeat(auto-fit,minmax(200px,1fr))]">
        <Tile label={t('overview.traffic')} value={d ? bytes(d.bytes) : '…'} />
        <Tile label={t('overview.avgRate')} value={d ? bits((d.bytes * 8) / RANGE_SECONDS[range]) : '…'} />
        <Tile label={t('overview.flows')} value={d ? count(d.flows, i18n.language) : '…'} />
        <Tile label={t('overview.hosts')} value={d ? count(d.hosts, i18n.language) : '…'} />
      </div>

      <section className="card p-4">
        <h2 className="m-0 mb-2 text-[15px] font-semibold">{t('overview.chart')}</h2>
        <EChart option={option} height={260} label={t('overview.chart')} />
      </section>

      <section className="card p-4">
        <h2 className="m-0 mb-2 text-[15px] font-semibold">{t('overview.top')}</h2>
        <div className="overflow-x-auto">
          <table className="data min-w-[620px]">
            <thead>
              <tr>
                <th>{t('table.source')}</th><th>{t('table.destination')}</th><th>{t('table.protocol')}</th>
                <th className="num">{t('table.flows')}</th><th className="num">{t('table.traffic')}</th>
              </tr>
            </thead>
            <tbody>
              {(d?.top ?? []).map((r, i) => (
                <tr key={i}>
                  <td><Link to={`/ip/${r.src}`}>{r.src}</Link></td>
                  <td><Link to={`/ip/${r.dst}`}>{r.dst}</Link></td>
                  <td>{serviceLabel(r.proto, r.port)}</td>
                  <td className="num">{count(r.flows, i18n.language)}</td>
                  <td className="num font-semibold">{bytes(r.bytes)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>
    </>
  )
}
