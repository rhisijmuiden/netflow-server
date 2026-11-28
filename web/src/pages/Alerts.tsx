import { useMemo, useState, type ReactNode } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { api, type Alert, type AlertFilter, type AlertKind, type GeoInfo, type Severity } from '../api'
import { useAsync, useTick } from '../hooks'
import { bytes, countryName, dateTime, flag, protoName } from '../format'
import { GeoTag } from '../components/Geo'
import { IconCheck, IconShield } from '../components/Icons'

const KINDS: AlertKind[] = ['threat', 'port_scan', 'host_scan', 'beacon', 'new_device', 'new_country', 'new_asn', 'upload_spike']
const RANGES = ['24h', '7d', '30d', '90d']

export const SEV_COLOR: Record<Severity, string> = {
  critical: 'var(--danger)',
  warning: 'var(--warning)',
  info: 'var(--accent)',
}

export function SeverityPill({ sev }: { sev: Severity }) {
  const { t } = useTranslation()
  return (
    <span
      className="inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-[11px] font-semibold uppercase tracking-wide whitespace-nowrap"
      style={{ color: SEV_COLOR[sev], background: `color-mix(in srgb, ${SEV_COLOR[sev]} 14%, transparent)` }}
    >
      <span className="h-1.5 w-1.5 rounded-full" style={{ background: SEV_COLOR[sev] }} aria-hidden="true" />
      {t(`alerts.sev.${sev}`)}
    </span>
  )
}

function parseDetail(a: Alert): Record<string, unknown> {
  try {
    return a.detail ? JSON.parse(a.detail) : {}
  } catch {
    return {}
  }
}

function seconds(s: number): string {
  if (s < 90) return `${Math.round(s)} s`
  if (s < 5400) return `${Math.round(s / 60)} min`
  return `${(s / 3600).toFixed(1)} h`
}

/** The alert's sentence in the UI language, built from its facts. */
function useTitle() {
  const { t, i18n } = useTranslation()
  return (a: Alert, d: Record<string, unknown>) => {
    const feeds = Array.isArray(d.feeds) ? (d.feeds as string[]).join(', ') : ''
    const v = {
      src: a.src, dst: a.dst, port: a.port, feeds,
      ports: d.ports, hosts: d.hosts, mac: d.name ? `${d.name} (${d.mac})` : d.mac, asn: d.asn, org: d.org ?? '',
      country: typeof d.country === 'string' && d.country ? countryName(d.country, i18n.language) : '',
      interval: typeof d.interval_s === 'number' ? seconds(d.interval_s) : '',
      bytes: typeof d.bytes === 'number' ? bytes(d.bytes) : '',
      median: typeof d.median === 'number' ? bytes(d.median) : '',
    }
    const key = a.kind === 'threat' && d.direction === 'inbound' ? 'alerts.title.threat_in' : `alerts.title.${a.kind}`
    return t(key, { ...v, defaultValue: a.title })
  }
}

function Addr({ addr, geo }: { addr?: string; geo?: GeoInfo }) {
  if (!addr) return null
  return (
    <span className="inline-flex flex-col min-w-0">
      <Link to={`/ip/${addr}`} className="font-mono text-[13px]">{addr}</Link>
      <GeoTag info={geo} />
    </span>
  )
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col min-w-0">
      <span className="text-[11px] uppercase tracking-wider text-muted">{label}</span>
      <span className="text-[13px] break-words">{children}</span>
    </div>
  )
}

function Row({ a, geo, onAck, busy }: { a: Alert; geo: Record<string, GeoInfo>; onAck: (a: Alert) => void; busy: boolean }) {
  const { t, i18n } = useTranslation()
  const [open, setOpen] = useState(false)
  const title = useTitle()
  const d = parseDetail(a)
  const lng = i18n.language
  return (
    <li className="border-b border-line last:border-b-0">
      <div className="flex flex-wrap items-start gap-x-4 gap-y-2 py-3">
        <div className="w-[92px] shrink-0 pt-0.5"><SeverityPill sev={a.severity} /></div>
        <button type="button" onClick={() => setOpen(!open)} aria-expanded={open}
          className="flex-[1_1_320px] min-w-0 text-left bg-transparent border-0 p-0 cursor-pointer text-fg">
          <span className={`block font-medium ${a.acked ? 'text-soft' : ''}`}>{title(a, d)}</span>
          <span className="block text-[12px] text-muted">
            {t(`alerts.kind.${a.kind}`)} · {dateTime(a.ts, lng)}
            {a.acked && a.acked_by ? ` · ${t('alerts.ackedBy', { user: a.acked_by })}` : ''}
          </span>
        </button>
        <button type="button" className="btn !min-h-9 shrink-0 inline-flex items-center gap-1.5" disabled={busy} onClick={() => onAck(a)}
          title={a.acked ? t('alerts.reopen') : t('alerts.ack')}>
          {a.acked ? t('alerts.reopen') : (<><IconCheck /> {t('alerts.ack')}</>)}
        </button>
      </div>
      {open && (
        <div className="grid gap-4 pb-4 pl-0 sm:pl-[108px] [grid-template-columns:repeat(auto-fill,minmax(180px,1fr))]">
          {a.src && <Fact label={t('table.source')}><Addr addr={a.src} geo={geo[a.src]} /></Fact>}
          {a.dst && <Fact label={t('table.destination')}><Addr addr={a.dst} geo={geo[a.dst]} /></Fact>}
          {!!a.port && <Fact label={t('table.ports')}>{a.proto ? `${protoName(a.proto)}/` : ''}{a.port}</Fact>}
          {typeof d.mac === 'string' && d.mac && <Fact label="MAC"><Link to={`/mac/${d.mac}`} className="font-mono">{d.mac}</Link></Fact>}
          {Array.isArray(d.feeds) && d.feeds.length > 0 && <Fact label={t('alerts.feeds')}>{(d.feeds as string[]).join(', ')}</Fact>}
          {typeof d.bytes === 'number' && <Fact label={t('table.traffic')}>{bytes(d.bytes)}</Fact>}
          {typeof d.flows === 'number' && <Fact label={t('table.flows')}>{d.flows}</Fact>}
          {typeof d.interval_s === 'number' && <Fact label={t('alerts.interval')}>{seconds(d.interval_s)} ± {String(d.jitter_s)} s</Fact>}
          {typeof d.connections === 'number' && <Fact label={t('alerts.connections')}>{d.connections}</Fact>}
          {typeof d.country === 'string' && d.country && <Fact label={t('alerts.country')}>{flag(d.country)} {countryName(d.country, lng)}</Fact>}
          {typeof d.org === 'string' && d.org && <Fact label={t('alerts.network')}>{d.asn ? `AS${d.asn} ` : ''}{d.org}</Fact>}
          {typeof d.median === 'number' && <Fact label={t('alerts.usual')}>{bytes(d.median)}</Fact>}
          <Fact label={t('alerts.what')}>{t(`alerts.about.${a.kind}`)}</Fact>
          {a.src && (
            <Fact label={t('tl.title')}>
              <Link to={`/timeline/${a.src}?${new URLSearchParams({ from: new Date(new Date(a.ts).getTime() - 6 * 3600e3).toISOString(), to: new Date(new Date(a.ts).getTime() + 3600e3).toISOString() })}`}>
                {t('tl.openFor', { ip: a.src })}
              </Link>
            </Fact>
          )}
        </div>
      )}
    </li>
  )
}

function Feeds() {
  const { t, i18n } = useTranslation()
  const feeds = useAsync(() => api.intel(), [])
  const list = feeds.data?.feeds ?? []
  return (
    <section className="card p-4 flex flex-col gap-2">
      <h2 className="m-0 text-[15px] font-semibold flex items-center gap-2"><IconShield className="text-accent" /> {t('alerts.feedsTitle')}</h2>
      <p className="m-0 text-[13px] text-muted">{t('alerts.feedsHint')}</p>
      {list.length === 0 ? (
        <p className="m-0 text-soft text-[13px]">{t('alerts.feedsOff')}</p>
      ) : (
        <div className="overflow-x-auto">
          <table className="data min-w-[640px]">
            <thead>
              <tr><th>{t('alerts.feed')}</th><th>{t('alerts.severity')}</th><th className="num">{t('alerts.entries')}</th><th>{t('alerts.updated')}</th></tr>
            </thead>
            <tbody>
              {list.map((f) => (
                <tr key={f.id}>
                  <td>
                    <span className="flex flex-col">
                      <a href={f.url} target="_blank" rel="noreferrer noopener">{f.name}</a>
                      <span className="text-[11px] text-muted">{f.about}</span>
                    </span>
                  </td>
                  <td><SeverityPill sev={f.severity} /></td>
                  <td className="num">{f.entries.toLocaleString(i18n.language)}</td>
                  <td>
                    {f.updated && !f.updated.startsWith('0001') ? dateTime(f.updated, i18n.language) : t('alerts.notYet')}
                    {f.error && <span className="block text-[11px] text-danger">{f.error}</span>}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  )
}

export function AlertsPage() {
  const { t, i18n } = useTranslation()
  const [params, setParams] = useSearchParams()
  const tick = useTick(60_000)
  const [version, setVersion] = useState(0)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<string | null>(null)

  const f: AlertFilter = useMemo(() => ({
    range: RANGES.includes(params.get('range') ?? '') ? params.get('range')! : '7d',
    severity: params.get('severity') ?? undefined,
    kind: params.get('kind') ?? undefined,
    state: params.get('state') === 'all' ? 'all' : 'open',
    ip: params.get('ip') ?? undefined,
  }), [params])
  const set = (k: string, v?: string) => setParams((cur) => {
    const p = new URLSearchParams(cur)
    if (v) p.set(k, v)
    else p.delete(k)
    return p
  }, { replace: true })

  const list = useAsync(() => api.alerts(f), [f, tick, version])
  const counts = useAsync(() => api.alertCounts(), [tick, version])
  const alerts = list.data?.alerts ?? []
  const geo = list.data?.geo ?? {}

  const ack = async (ids: string[], acked: boolean) => {
    setBusy(true)
    setErr(null)
    try {
      await api.ackAlerts(ids, acked)
      setVersion((v) => v + 1)
      window.dispatchEvent(new Event('nfs:alerts-changed'))
    } catch (e) {
      setErr((e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  const open = alerts.filter((a) => !a.acked)
  const c = counts.data?.open ?? {}

  return (
    <>
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div className="flex flex-col">
          <h1 className="m-0 font-display text-[26px] font-semibold">{t('alerts.title')}</h1>
          <span className="text-muted text-[13px]">{t('alerts.subtitle')}</span>
        </div>
        <div className="flex gap-2 flex-wrap">
          {(['critical', 'warning', 'info'] as Severity[]).map((s) => (
            <button key={s} type="button" onClick={() => set('severity', f.severity === s ? undefined : s)}
              aria-pressed={f.severity === s}
              className="card !rounded-[10px] px-3 py-2 flex flex-col items-start min-w-[96px] cursor-pointer text-fg aria-pressed:outline-2 aria-pressed:outline-accent">
              <span className="text-[22px] font-semibold leading-tight" style={{ color: (c[s] ?? 0) > 0 ? SEV_COLOR[s] : undefined }}>{c[s] ?? 0}</span>
              <span className="text-[11px] text-muted">{t('alerts.openSev', { sev: t(`alerts.sev.${s}`) })}</span>
            </button>
          ))}
        </div>
      </div>

      {counts.data?.learning && counts.data.learning_until && (
        <div className="card p-3 text-[13px] text-soft border-l-4" style={{ borderLeftColor: 'var(--accent)' }}>
          {t('alerts.learning', { date: dateTime(counts.data.learning_until, i18n.language) })}
        </div>
      )}

      <div className="flex flex-wrap items-center gap-2">
        <div className="seg" role="group" aria-label={t('range.label')}>
          {RANGES.map((r) => (
            <button key={r} type="button" aria-pressed={f.range === r} onClick={() => set('range', r === '7d' ? undefined : r)}>{r}</button>
          ))}
        </div>
        <div className="seg" role="group" aria-label={t('alerts.state')}>
          <button type="button" aria-pressed={f.state === 'open'} onClick={() => set('state')}>{t('alerts.open')}</button>
          <button type="button" aria-pressed={f.state === 'all'} onClick={() => set('state', 'all')}>{t('alerts.all')}</button>
        </div>
        <select className="input !w-auto" value={f.kind ?? ''} onChange={(e) => set('kind', e.target.value || undefined)} aria-label={t('alerts.kindLabel')}>
          <option value="">{t('alerts.allKinds')}</option>
          {KINDS.map((k) => <option key={k} value={k}>{t(`alerts.kind.${k}`)}</option>)}
        </select>
        <select className="input !w-auto" value={f.severity ?? ''} onChange={(e) => set('severity', e.target.value || undefined)} aria-label={t('alerts.severity')}>
          <option value="">{t('alerts.anySeverity')}</option>
          <option value="warning">{t('alerts.atLeastWarning')}</option>
          <option value="critical">{t('alerts.sev.critical')}</option>
        </select>
        {f.ip && (
          <button type="button" className="btn !min-h-9" onClick={() => set('ip')}>{f.ip} ✕</button>
        )}
        <span className="grow" />
        {open.length > 0 && (
          <button type="button" className="btn inline-flex items-center gap-1.5" disabled={busy} onClick={() => ack(open.map((a) => a.id), true)}>
            <IconCheck /> {t('alerts.ackAll', { count: open.length })}
          </button>
        )}
      </div>

      {err && <p className="alert m-0">{t('common.error', { msg: err })}</p>}
      {list.error && <p className="text-danger m-0">{t('common.error', { msg: list.error })}</p>}

      <section className="card px-4 py-1">
        {list.loading && !list.data ? (
          <p className="text-soft py-3 m-0">{t('common.loading')}</p>
        ) : alerts.length === 0 ? (
          <div className="py-8 flex flex-col items-center gap-2 text-center">
            <IconShield className="text-accent h-8 w-8" />
            <span className="font-medium">{f.state === 'open' ? t('alerts.noneOpen') : t('alerts.none')}</span>
            <span className="text-[13px] text-muted max-w-[460px]">{t('alerts.noneHint')}</span>
          </div>
        ) : (
          <ul className="list-none m-0 p-0">
            {alerts.map((a) => <Row key={a.id} a={a} geo={geo} busy={busy} onAck={(x) => ack([x.id], !x.acked)} />)}
          </ul>
        )}
      </section>

      <Feeds />
    </>
  )
}
