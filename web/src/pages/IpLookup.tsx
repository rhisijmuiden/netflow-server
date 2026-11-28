import { useEffect, useMemo, useState, type FormEvent } from 'react'
import { Link, useLocation, useNavigate, useParams } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import type { EChartsOption } from 'echarts'
import { api, type IPReport, type Peer } from '../api'
import { useAsync, useFilter } from '../hooks'
import {
  GROUP_COLOR, GROUP_LABEL, bytes, count, countryName, dateTime, duration, flag, isIP, isMAC, normMAC, protoName, protoParam, serviceGroup,
  serviceLabel, serviceName, type ServiceGroup,
} from '../format'
import { FilterBar } from '../components/FilterBar'
import { BarList } from '../components/BarList'
import { GeoCredit, GeoTag } from '../components/Geo'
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
  const { search } = useLocation()
  const [q, setQ] = useState(param ?? '')
  const [invalid, setInvalid] = useState(false)
  const [filter, setFilter] = useFilter()
  const [peer, setPeer] = useState<string | null>(null)
  const ip = param && isIP(param) ? param : null

  useEffect(() => {
    setQ(param ?? '')
    setPeer(null)
  }, [param])

  const rep = useAsync(() => (ip ? api.ip(ip, filter) : Promise.resolve(null)), [ip, filter])
  const flows = useAsync(() => (ip ? api.flows(ip, filter, peer ?? undefined) : Promise.resolve([])), [ip, filter, peer])

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const v = q.trim()
    if (isMAC(v)) {
      setInvalid(false)
      navigate(`/mac/${normMAC(v)}${search}`)
      return
    }
    if (!isIP(v)) {
      setInvalid(true)
      return
    }
    setInvalid(false)
    navigate(`/ip/${v}${search}`)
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
        <div className="flex flex-col grow min-w-0">
          <h1 className="m-0 font-display text-[26px] font-semibold">{t('ip.title')}</h1>
          {ip && r?.self?.host && <span className="text-[13px] text-muted truncate">{ip} · {r.self.host}</span>}
        </div>
        <form onSubmit={submit} className="flex gap-2 flex-wrap" role="search">
          <label htmlFor="ipq" className="sr-only">{t('ip.placeholder')}</label>
          <input
            id="ipq" value={q} onChange={(e) => setQ(e.target.value)} placeholder={t('ip.placeholder')}
            aria-invalid={invalid} className="min-h-[42px] w-[280px] max-w-full box-border px-3.5 bg-surface border border-line rounded-[10px] text-fg focus:border-accent"
          />
          <button type="submit" className="btn btn-primary">{t('ip.search')}</button>
        </form>
        {ip && <Link className="btn inline-flex items-center no-underline text-fg" to={`/timeline/${ip}`}>{t('tl.open')}</Link>}
        {ip && <a className="btn inline-flex items-center no-underline text-fg" href={api.flowsCsvUrl(ip, filter)}>{t('ip.exportCsv')}</a>}
      </div>
      {ip && <FilterBar filter={filter} onChange={setFilter} />}
      {invalid && <p className="text-danger m-0">{t('ip.invalid')}</p>}
      {!ip && !invalid && <div className="card p-4 text-soft">{t('ip.prompt')}</div>}
      {rep.error && <p className="text-danger">{t('common.error', { msg: rep.error })}</p>}
      {ip && r && r.flows === 0 && <div className="card p-4 text-soft">{filter.proto || filter.port ? t('filter.noMatch') : t('ip.noData', { ip })}</div>}

      {ip && r && r.flows > 0 && (
        <>
          <div className="grid gap-4 grid-cols-[repeat(auto-fit,minmax(180px,1fr))]">
            <Tile label={t('ip.sent')} value={bytes(r.bytes_out)} />
            <Tile label={t('ip.received')} value={bytes(r.bytes_in)} />
            <Tile label={t('ip.peers')} value={count(r.peers, i18n.language)} sub={`${count(r.flows, i18n.language)} flows`} />
            <Tile label={t('ip.seen')} value={dateTime(r.first_seen, i18n.language)} sub={dateTime(r.last_seen, i18n.language)} />
            {(r.mac || r.vlan) && (
              <div className="card p-4 flex flex-col gap-1">
                <span className="text-muted text-xs">{t('ip.device')}</span>
                {r.mac ? <Link to={`/mac/${r.mac}${search}`} className="font-semibold text-base">{r.mac}</Link> : <span className="font-semibold">–</span>}
                <span className="text-muted text-xs">
                  {[r.vlan ? `VLAN ${r.vlan}` : '', (r.devices?.length ?? 0) > 1 ? t('ip.devicesCount', { n: r.devices!.length }) : ''].filter(Boolean).join(' · ')}
                </span>
              </div>
            )}
            {r.self && !r.self.private && (r.self.country || r.self.org) && (
              <Tile
                label={t('ip.location')}
                value={r.self.country ? `${flag(r.self.country)} ${countryName(r.self.country, i18n.language)}` : '–'}
                sub={r.self.asn ? `AS${r.self.asn} ${r.self.org ?? ''}` : undefined}
              />
            )}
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
                      <GeoTag info={r.geo?.[p.addr]} />
                    </span>
                    <span className="text-[13px] font-semibold">{bytes(p.bytes_in + p.bytes_out)}</span>
                  </button>
                )
              })}
            </section>
          </div>

          <div className="flex flex-wrap gap-4">
            <section className="card p-4 flex-[1_1_360px] min-w-0 flex flex-col gap-2">
              <h2 className="m-0 text-[15px] font-semibold">{t('ip.services')}</h2>
              <BarList
                empty={t('overview.noData')}
                total={r.bytes_in + r.bytes_out}
                items={(r.services ?? []).map((s) => {
                  const pp = protoParam(s.proto)
                  const portStr = s.port ? String(s.port) : undefined
                  const active = filter.proto === pp && (filter.port ?? undefined) === portStr
                  return {
                    key: `${s.proto}/${s.port}`, label: serviceName(s.proto, s.port), bytes: s.bytes, active,
                    sub: `${s.port ? `${protoName(s.proto)}/${s.port} · ` : ''}${count(s.flows, i18n.language)} flows`,
                    color: GROUP_COLOR[serviceGroup(s.proto, s.port)],
                    onClick: () => setFilter(active ? { proto: undefined, port: undefined } : { proto: pp, port: portStr }),
                  }
                })}
              />
            </section>
            {(r.countries ?? []).length > 0 && (
              <section className="card p-4 flex-[1_1_300px] min-w-0 flex flex-col gap-2">
                <h2 className="m-0 text-[15px] font-semibold">{t('ip.countries')}</h2>
                <BarList
                  empty={t('overview.noData')}
                  items={(r.countries ?? []).map((c) => ({
                    key: c.key, bytes: c.bytes,
                    label: <>{flag(c.key)} {c.key === '??' ? t('geo.unknown') : countryName(c.key, i18n.language)}</>,
                    sub: t('overview.hostsCount', { n: count(c.hosts, i18n.language) }),
                  }))}
                />
                <div className="mt-auto pt-1"><GeoCredit /></div>
              </section>
            )}
            {(r.domains?.length ?? 0) > 0 && <DomainList domains={r.domains!} local={!!r.self?.private} />}
          </div>

          {(r.devices?.length ?? 0) > 1 && (
            <section className="card p-4">
              <h2 className="m-0 mb-1 text-[15px] font-semibold">{t('ip.devicesTitle')}</h2>
              <p className="m-0 mb-2 text-[13px] text-muted">{t('ip.devicesHint')}</p>
              <div className="overflow-x-auto">
                <table className="data min-w-[560px]">
                  <thead><tr><th>MAC</th><th>{t('mac.firstSeen')}</th><th>{t('mac.lastSeen')}</th><th className="num">{t('table.flows')}</th><th className="num">{t('table.traffic')}</th></tr></thead>
                  <tbody>
                    {r.devices!.map((d) => (
                      <tr key={d.mac}>
                        <td><Link to={`/mac/${d.mac}${search}`}>{d.mac}</Link></td>
                        <td>{dateTime(d.first_seen, i18n.language)}</td>
                        <td>{dateTime(d.last_seen, i18n.language)}</td>
                        <td className="num">{count(d.flows, i18n.language)}</td>
                        <td className="num">{bytes(d.bytes)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </section>
          )}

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

/** Domains from the DNS log: what this device looked up, or what resolved to this address. */
function DomainList({ domains, local }: { domains: NonNullable<IPReport['domains']>; local: boolean }) {
  const { t, i18n } = useTranslation()
  const lng = i18n.language
  const [q, setQ] = useState('')
  const shown = q ? domains.filter((d) => d.name.includes(q.toLowerCase())) : domains
  return (
    <section className="card p-4 flex-[1_1_320px] min-w-0 flex flex-col gap-2 max-h-[640px]">
      <h2 className="m-0 text-[15px] font-semibold">{local ? t('dns.looked') : t('dns.resolved')}</h2>
      <p className="m-0 text-[12px] text-muted">{local ? t('dns.lookedHint') : t('dns.resolvedHint')}</p>
      {domains.length > 8 && (
        <input className="input !min-h-9" placeholder={t('dns.filter')} aria-label={t('dns.filter')} value={q} onChange={(e) => setQ(e.target.value)} />
      )}
      <ul className="list-none m-0 p-0 overflow-y-auto flex flex-col">
        {shown.map((d) => (
          <li key={d.name} className="flex items-baseline justify-between gap-3 py-1.5 border-b border-line last:border-b-0 min-w-0">
            <span className="font-mono text-[13px] truncate" title={d.name}>{d.name}</span>
            <span className="text-[11px] text-muted whitespace-nowrap tabular-nums">
              {local ? t('dns.queries', { n: count(d.queries, lng) }) : t('dns.devices', { n: count(d.clients ?? 0, lng) })} · {dateTime(d.last, lng)}
            </span>
          </li>
        ))}
      </ul>
    </section>
  )
}
