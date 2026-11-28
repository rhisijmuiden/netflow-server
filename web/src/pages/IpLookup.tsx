import { useEffect, useMemo, useState, type FormEvent } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import type { EChartsOption } from 'echarts'
import { api, type IPReport, type Peer, type Range } from '../api'
import { useAsync } from '../hooks'
import {
  GROUP_COLOR, GROUP_LABEL, bytes, count, dateTime, duration, isIP, serviceGroup, serviceLabel, type ServiceGroup,
} from '../format'
import { RangePicker } from '../components/RangePicker'
import { EChart, cssVar } from '../components/EChart'

function Tile({ label, value, sub }: { label: string; value: string; sub?: string }) {
  return (
    <div className="card p-4 flex flex-col gap-1">
      <span className="text-muted text-xs">{label}</span>
      <span className="font-semibold text-base">{value}</span>
      {sub && <span className="text-muted text-xs">{sub}</span>}
    </div>
  )
}

/** Radial graph: the IP in the centre, one node per destination. */
function mapOption(rep: IPReport, selected: string | null, t: (k: string) => string): EChartsOption {
  const peers = (rep.top_peers ?? []).slice(0, 24)
  // One node per peer address; the biggest service decides its colour.
  const byAddr = new Map<string, { total: number; group: ServiceGroup; label: string }>()
  for (const p of peers) {
    const total = p.bytes_in + p.bytes_out
    const cur = byAddr.get(p.addr)
    if (!cur || total > cur.total) {
      byAddr.set(p.addr, { total: (cur?.total ?? 0) + total, group: serviceGroup(p.proto, p.port), label: serviceLabel(p.proto, p.port) })
    } else {
      cur.total += total
    }
  }
  const entries = [...byAddr.entries()]
  const max = Math.max(1, ...entries.map(([, v]) => v.total))
  const n = entries.length
  const R = 200
  const text = cssVar('--text')
  const muted = cssVar('--text-muted')

  const nodes = [
    {
      id: rep.ip, name: rep.ip, x: 0, y: 0, symbolSize: 64, fixed: true,
      itemStyle: { color: cssVar('--surface-2'), borderColor: cssVar('--accent'), borderWidth: 3 },
      label: { show: true, color: text, fontWeight: 600 as const, formatter: rep.ip },
    },
    ...entries.map(([addr, v], i) => {
      const a = (2 * Math.PI * i) / n - Math.PI / 2
      const isSel = addr === selected
      return {
        id: addr, name: addr, x: Math.cos(a) * R, y: Math.sin(a) * R, symbolSize: isSel ? 34 : 26, fixed: true,
        itemStyle: { color: cssVar('--surface'), borderColor: GROUP_COLOR[v.group], borderWidth: isSel ? 4 : 2 },
        label: { show: true, position: (Math.cos(a) >= 0 ? 'right' : 'left') as 'right' | 'left', color: text, formatter: `{a|${addr}}\n{b|${v.label} · ${bytes(v.total)}}`, rich: { a: { color: text, fontSize: 11 }, b: { color: muted, fontSize: 10 } } },
      }
    }),
  ]
  const links = entries.map(([addr, v]) => ({
    source: rep.ip, target: addr,
    lineStyle: { color: GROUP_COLOR[v.group], width: 1.5 + 10 * Math.sqrt(v.total / max), opacity: selected && addr !== selected ? 0.35 : 0.9 },
  }))
  return {
    tooltip: { formatter: (p) => {
      const d = (p as { data: { id?: string; target?: string } }).data
      const id = d.id ?? d.target ?? ''
      const v = byAddr.get(id)
      return v ? `${id}<br/>${v.label}<br/>${bytes(v.total)}` : id
    } },
    series: [{
      type: 'graph', layout: 'none', roam: true, data: nodes, links, edgeSymbol: ['none', 'none'],
      emphasis: { focus: 'adjacency' }, labelLayout: { hideOverlap: true }, aria: { enabled: true },
    }],
    aria: { enabled: true, label: { description: t('ip.mapHint') } },
  } as EChartsOption
}

export function IpLookupPage() {
  const { t, i18n } = useTranslation()
  const { ip: param } = useParams()
  const navigate = useNavigate()
  const [q, setQ] = useState(param ?? '')
  const [invalid, setInvalid] = useState(false)
  const [range, setRange] = useState<Range>('24h')
  const [peer, setPeer] = useState<string | null>(null)
  const ip = param && isIP(param) ? param : null

  useEffect(() => {
    setQ(param ?? '')
    setPeer(null)
  }, [param])

  const rep = useAsync(() => (ip ? api.ip(ip, range) : Promise.resolve(null)), [ip, range])
  const flows = useAsync(() => (ip ? api.flows(ip, range, peer ?? undefined) : Promise.resolve([])), [ip, range, peer])

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const v = q.trim()
    if (!isIP(v)) {
      setInvalid(true)
      return
    }
    setInvalid(false)
    navigate(`/ip/${v}`)
  }

  const r = rep.data
  const mapOpt = useMemo(() => (r ? mapOption(r, peer, t) : null), [r, peer, t])
  const timelineOpt = useMemo<EChartsOption | null>(() => {
    if (!r) return null
    const muted = cssVar('--text-muted')
    return {
      grid: { left: 64, right: 16, top: 28, bottom: 32 },
      legend: { top: 0, textStyle: { color: muted } },
      tooltip: { trigger: 'axis', valueFormatter: (v) => bytes(Number(v)) },
      xAxis: { type: 'time', axisLabel: { color: muted } },
      yAxis: { type: 'value', axisLabel: { color: muted, formatter: (v: number) => bytes(v) }, splitLine: { lineStyle: { color: cssVar('--border') } } },
      series: [
        { name: t('ip.out'), type: 'bar', stack: 'x', data: (r.timeline ?? []).map((p) => [p.t, p.out]), itemStyle: { color: cssVar('--accent') } },
        { name: t('ip.in'), type: 'bar', stack: 'x', data: (r.timeline ?? []).map((p) => [p.t, p.in]), itemStyle: { color: '#60A5FA' } },
      ],
    }
  }, [r, t])

  const groupsUsed = useMemo(() => {
    const s = new Set<ServiceGroup>()
    for (const p of r?.top_peers ?? []) s.add(serviceGroup(p.proto, p.port))
    return [...s]
  }, [r])

  const peers: Peer[] = r?.top_peers ?? []

  return (
    <>
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="m-0 font-display text-[26px] font-semibold grow">{t('ip.title')}</h1>
        <form onSubmit={submit} className="flex gap-2 flex-wrap" role="search">
          <label htmlFor="ipq" className="sr-only">{t('ip.placeholder')}</label>
          <input
            id="ipq" value={q} onChange={(e) => setQ(e.target.value)} placeholder={t('ip.placeholder')}
            aria-invalid={invalid} className="min-h-[42px] w-[280px] max-w-full box-border px-3.5 bg-surface border border-line rounded-[10px] text-fg focus:border-accent"
          />
          <button type="submit" className="btn btn-primary">{t('ip.search')}</button>
        </form>
        <RangePicker value={range} onChange={setRange} />
        {ip && <a className="btn inline-flex items-center no-underline text-fg" href={api.flowsCsvUrl(ip, range)}>{t('ip.exportCsv')}</a>}
      </div>
      {invalid && <p className="text-danger m-0">{t('ip.invalid')}</p>}
      {!ip && !invalid && <div className="card p-4 text-soft">{t('ip.prompt')}</div>}
      {rep.error && <p className="text-danger">{t('common.error', { msg: rep.error })}</p>}
      {ip && r && r.flows === 0 && <div className="card p-4 text-soft">{t('ip.noData', { ip })}</div>}

      {ip && r && r.flows > 0 && (
        <>
          <div className="grid gap-4 grid-cols-[repeat(auto-fit,minmax(180px,1fr))]">
            <Tile label={t('ip.sent')} value={bytes(r.bytes_out)} />
            <Tile label={t('ip.received')} value={bytes(r.bytes_in)} />
            <Tile label={t('ip.peers')} value={count(r.peers, i18n.language)} sub={`${count(r.flows, i18n.language)} flows`} />
            <Tile label={t('ip.seen')} value={dateTime(r.first_seen, i18n.language)} sub={dateTime(r.last_seen, i18n.language)} />
            {(r.mac || r.vlan) && <Tile label={t('ip.device')} value={r.mac ?? '–'} sub={r.vlan ? `VLAN ${r.vlan}` : undefined} />}
          </div>

          <div className="flex flex-wrap gap-4">
            <section className="card p-4 flex-[3_1_560px] min-w-0 flex flex-col gap-2">
              <div className="flex items-center gap-3.5 flex-wrap">
                <h2 className="m-0 text-[15px] font-semibold grow">{t('ip.map')}</h2>
                {groupsUsed.map((g) => (
                  <span key={g} className="flex items-center gap-1.5 text-xs text-soft">
                    <span className="w-3 h-1 rounded" style={{ background: GROUP_COLOR[g] }} />
                    {GROUP_LABEL[g] || t('proto.other')}
                  </span>
                ))}
              </div>
              {mapOpt && (
                <EChart
                  option={mapOpt} height={520} label={t('ip.map')}
                  onClick={(p) => {
                    const id = (p.data as { id?: string })?.id
                    if (p.dataType === 'node' && id && id !== r.ip) setPeer(id === peer ? null : id)
                  }}
                />
              )}
              <span className="text-muted text-xs">{t('ip.mapHint')}</span>
            </section>

            <section className="card p-4 flex-[1_1_320px] min-w-0 flex flex-col gap-1 max-h-[640px] overflow-y-auto">
              <h2 className="m-0 mb-1 text-[15px] font-semibold">{t('ip.peers')}</h2>
              {peers.map((p, i) => {
                const sel = p.addr === peer
                return (
                  <button
                    key={`${p.addr}-${p.proto}-${p.port}-${i}`} type="button" onClick={() => setPeer(sel ? null : p.addr)}
                    aria-pressed={sel}
                    className={`flex items-center gap-3 min-h-12 px-3 py-1.5 rounded-[10px] border cursor-pointer text-fg w-full text-left ${sel ? 'border-accent bg-surface-2' : 'border-transparent bg-transparent hover:bg-surface-2'}`}
                  >
                    <span className="w-2.5 h-2.5 rounded-full shrink-0" style={{ background: GROUP_COLOR[serviceGroup(p.proto, p.port)] }} />
                    <span className="flex flex-col grow min-w-0">
                      <span className="font-medium truncate">{p.addr}</span>
                      <span className="text-xs text-muted">{serviceLabel(p.proto, p.port)}</span>
                    </span>
                    <span className="text-[13px] font-semibold">{bytes(p.bytes_in + p.bytes_out)}</span>
                  </button>
                )
              })}
            </section>
          </div>

          {timelineOpt && (
            <section className="card p-4">
              <h2 className="m-0 mb-2 text-[15px] font-semibold">{t('ip.timeline')}</h2>
              <EChart option={timelineOpt} height={220} label={t('ip.timeline')} />
            </section>
          )}

          <section className="card p-4 flex flex-col gap-3">
            <h2 className="m-0 text-[15px] font-semibold">{peer ? t('ip.flowsWith', { peer }) : t('ip.allFlows')}</h2>
            <div className="overflow-x-auto">
              <table className="data min-w-[720px]">
                <thead>
                  <tr>
                    <th>{t('table.start')}</th><th>{t('table.duration')}</th><th>{t('table.source')}</th>
                    <th>{t('table.destination')}</th><th>{t('table.protocol')}</th>
                    <th className="num">{t('table.packets')}</th><th className="num">{t('table.traffic')}</th>
                  </tr>
                </thead>
                <tbody>
                  {(flows.data ?? []).map((f, i) => (
                    <tr key={i}>
                      <td>{dateTime(f.start, i18n.language)}</td>
                      <td>{duration(new Date(f.end).getTime() - new Date(f.start).getTime())}</td>
                      <td>{f.src}:{f.src_port}</td>
                      <td>{f.dst}:{f.dst_port}</td>
                      <td>{serviceLabel(f.proto, Math.min(f.src_port, f.dst_port) < 49152 ? Math.min(f.src_port, f.dst_port) : f.dst_port)}</td>
                      <td className="num">{count(f.packets, i18n.language)}</td>
                      <td className="num">{bytes(f.bytes)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </section>
        </>
      )}
      {(rep.loading || flows.loading) && ip && <p className="text-muted m-0">{t('common.loading')}</p>}
    </>
  )
}
