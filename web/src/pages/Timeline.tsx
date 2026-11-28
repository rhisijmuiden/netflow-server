import { useMemo, useState } from 'react'
import { Link, useParams, useSearchParams } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { api, type Alert, type Contact, type GeoInfo } from '../api'
import { useAsync } from '../hooks'
import { bytes, count, countryName, dateTime, isIP, serviceName } from '../format'
import { GeoTag } from '../components/Geo'
import { SeverityPill } from './Alerts'

type Kind = 'alert' | 'out' | 'in'
interface Event { at: string; kind: Kind; alert?: Alert; contact?: Contact }

const QUICK: [string, number][] = [['1h', 3600e3], ['24h', 86400e3], ['7d', 7 * 86400e3], ['30d', 30 * 86400e3]]

/** datetime-local value in the browser's time zone. */
function toLocal(d: Date): string {
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`
}

function csvCell(v: unknown): string {
  const s = v === undefined || v === null ? '' : String(v)
  return /[",\n;]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
}

/** Everything one address did in a period, in time order, for an incident report. */
export function TimelinePage() {
  const { t, i18n } = useTranslation()
  const lng = i18n.language
  const { ip = '' } = useParams()
  const [params, setParams] = useSearchParams()
  const now = useMemo(() => Date.now(), [])
  const from = params.get('from') ?? new Date(now - 86400e3).toISOString()
  const to = params.get('to') ?? new Date(now).toISOString()
  const [show, setShow] = useState<Record<Kind, boolean>>({ alert: true, out: true, in: true })
  const [q, setQ] = useState('')

  const valid = isIP(ip)
  const tl = useAsync(() => (valid ? api.timeline(ip, from, to) : Promise.resolve(null)), [ip, from, to])
  const geo: Record<string, GeoInfo> = tl.data?.geo ?? {}
  const self = geo[ip]

  const setPeriod = (f: Date, t2: Date) => setParams((cur) => {
    const p = new URLSearchParams(cur)
    p.set('from', f.toISOString())
    p.set('to', t2.toISOString())
    return p
  }, { replace: true })

  const events = useMemo<Event[]>(() => {
    if (!tl.data) return []
    const list: Event[] = [
      ...tl.data.alerts.map((a) => ({ at: a.ts, kind: 'alert' as Kind, alert: a })),
      ...tl.data.contacts.map((c) => ({ at: c.first_seen, kind: (c.initiated ? 'out' : 'in') as Kind, contact: c })),
    ]
    return list.sort((a, b) => a.at.localeCompare(b.at))
  }, [tl.data])

  const visible = events.filter((e) => {
    if (!show[e.kind]) return false
    if (!q) return true
    const needle = q.toLowerCase()
    const peer = e.contact?.peer ?? `${e.alert?.src} ${e.alert?.dst}`
    const g = e.contact ? geo[e.contact.peer] : undefined
    const hay = [peer, g?.domain, g?.host, g?.org, g?.country, g?.country && countryName(g.country, lng), e.alert?.title,
      e.contact && serviceName(e.contact.proto, e.contact.port)].join(' ').toLowerCase()
    return hay.includes(needle)
  })

  const totals = useMemo(() => {
    const c = tl.data?.contacts ?? []
    return {
      peers: new Set(c.map((x) => x.peer)).size,
      out: c.reduce((s, x) => s + x.bytes_out, 0),
      in: c.reduce((s, x) => s + x.bytes_in, 0),
    }
  }, [tl.data])

  const exportCsv = () => {
    const head = ['time', 'type', 'peer', 'host', 'country', 'network', 'service', 'protocol', 'port', 'bytes_sent', 'bytes_received', 'flows', 'last_seen', 'severity', 'alert']
    const rows = visible.map((e) => {
      if (e.alert) {
        const a = e.alert
        return [a.ts, 'alert', a.dst === ip ? a.src : a.dst, '', '', '', '', a.proto ?? '', a.port ?? '', '', '', '', '', a.severity, a.title]
      }
      const c = e.contact!
      const g = geo[c.peer] ?? {}
      return [c.first_seen, c.initiated ? 'outgoing' : 'incoming', c.peer, g.host ?? '', g.country ?? '', g.org ?? '',
        serviceName(c.proto, c.port), c.proto, c.port, c.bytes_out, c.bytes_in, c.flows, c.last_seen, '', '']
    })
    const csv = [head, ...rows].map((r) => r.map(csvCell).join(',')).join('\r\n')
    const url = URL.createObjectURL(new Blob(['﻿' + csv], { type: 'text/csv;charset=utf-8' }))
    const a = document.createElement('a')
    a.href = url
    a.download = `netflow-timeline-${ip.replace(/:/g, '-')}-${from.slice(0, 10)}.csv`
    a.click()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  }

  const chip = (k: Kind, label: string, color: string) => (
    <button type="button" aria-pressed={show[k]} onClick={() => setShow({ ...show, [k]: !show[k] })}
      className="inline-flex items-center gap-1.5">
      <span className="h-2.5 w-2.5 rounded-full" style={{ background: color }} aria-hidden="true" />{label}
    </button>
  )

  return (
    <>
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div className="flex flex-col min-w-0">
          <h1 className="m-0 font-display text-[26px] font-semibold">{t('tl.title')}</h1>
          <span className="text-soft text-[14px] flex flex-wrap items-center gap-x-2">
            <Link to={`/ip/${ip}`} className="font-mono">{ip}</Link>
            {self?.host && <span>· {self.host}</span>}
            {self && !self.private && <GeoTag info={self} />}
          </span>
          <span className="text-muted text-[12px] print-only">
            {t('tl.period', { from: dateTime(from, lng), to: dateTime(to, lng) })} · {t('tl.generated', { date: dateTime(new Date().toISOString(), lng) })}
          </span>
        </div>
        <div className="flex gap-2 no-print">
          <button type="button" className="btn" disabled={!visible.length} onClick={exportCsv}>{t('tl.csv')}</button>
          <button type="button" className="btn" disabled={!tl.data} onClick={() => window.print()}>{t('tl.pdf')}</button>
        </div>
      </div>

      <div className="card p-4 flex flex-wrap items-end gap-3 no-print">
        <div className="field">
          <label htmlFor="tl-from">{t('tl.from')}</label>
          <input id="tl-from" type="datetime-local" className="input" value={toLocal(new Date(from))}
            onChange={(e) => e.target.value && setPeriod(new Date(e.target.value), new Date(to))} />
        </div>
        <div className="field">
          <label htmlFor="tl-to">{t('tl.to')}</label>
          <input id="tl-to" type="datetime-local" className="input" value={toLocal(new Date(to))}
            onChange={(e) => e.target.value && setPeriod(new Date(from), new Date(e.target.value))} />
        </div>
        <div className="seg" role="group" aria-label={t('tl.last')}>
          {QUICK.map(([label, ms]) => (
            <button key={label} type="button" onClick={() => { const n = Date.now(); setPeriod(new Date(n - ms), new Date(n)) }}>{label}</button>
          ))}
        </div>
        <span className="grow" />
        <div className="seg" role="group" aria-label={t('tl.show')}>
          {chip('alert', t('nav.alerts'), 'var(--danger)')}
          {chip('out', t('overview.dirOut'), 'var(--outbound)')}
          {chip('in', t('overview.dirIn'), 'var(--inbound)')}
        </div>
        <input className="input !w-[220px]" placeholder={t('tl.search')} value={q} onChange={(e) => setQ(e.target.value)} aria-label={t('tl.search')} />
      </div>

      {!valid && <p className="text-danger m-0">{t('ip.invalid')}</p>}
      {tl.error && <p className="text-danger m-0">{t('common.error', { msg: tl.error })}</p>}
      {tl.loading && !tl.data && <p className="text-soft m-0">{t('common.loading')}</p>}

      {tl.data && (
        <>
          <div className="grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(150px,1fr))]">
            {[
              [t('nav.alerts'), count(tl.data.alerts.length, lng)],
              [t('tl.contacts'), count(tl.data.contacts.length, lng) + (tl.data.more ? '+' : '')],
              [t('ip.peers'), count(totals.peers, lng)],
              [t('ip.sent'), bytes(totals.out)],
              [t('ip.received'), bytes(totals.in)],
            ].map(([k, v]) => (
              <div key={k} className="card px-4 py-3 flex flex-col">
                <span className="text-[12px] text-muted">{k}</span>
                <span className="text-[20px] font-semibold">{v}</span>
              </div>
            ))}
          </div>

          {tl.data.devices.length > 0 && (
            <p className="m-0 text-[13px] text-soft">
              {t('tl.devices')}{' '}
              {tl.data.devices.map((d, i) => (
                <span key={d.mac}>{i > 0 && ', '}<Link to={`/mac/${d.mac}`} className="font-mono">{d.mac}</Link>{d.addr ? ` (${d.addr})` : ''}</span>
              ))}
            </p>
          )}
          {tl.data.more && <div className="alert">{t('tl.more', { n: count(tl.data.contacts.length, lng) })}</div>}

          <section className="card px-4 py-1 timeline">
            {visible.length === 0 ? (
              <p className="text-soft py-4 m-0">{t('tl.empty')}</p>
            ) : (
              <ol className="list-none m-0 p-0">
                {visible.map((e, i) => <Row key={i} e={e} ip={ip} geo={geo} />)}
              </ol>
            )}
          </section>
          <p className="m-0 text-[12px] text-muted">{t('tl.note')}</p>
        </>
      )}
    </>
  )
}

function Row({ e, ip, geo }: { e: Event; ip: string; geo: Record<string, GeoInfo> }) {
  const { t, i18n } = useTranslation()
  const lng = i18n.language
  const color = e.kind === 'alert' ? 'var(--danger)' : e.kind === 'out' ? 'var(--outbound)' : 'var(--inbound)'
  return (
    <li className="grid grid-cols-[150px_16px_1fr] gap-x-3 py-2.5 border-b border-line last:border-b-0 break-inside-avoid">
      <span className="text-[12px] text-muted tabular-nums pt-0.5">{dateTime(e.at, lng)}</span>
      <span className="pt-1.5"><span className="block h-2.5 w-2.5 rounded-full" style={{ background: color }} aria-hidden="true" /></span>
      {e.alert ? (
        <span className="flex flex-wrap items-center gap-2 min-w-0">
          <SeverityPill sev={e.alert.severity} />
          <span className="font-medium">{e.alert.title}</span>
        </span>
      ) : (
        <Contact c={e.contact!} ip={ip} geo={geo[e.contact!.peer]} lng={lng} t={t} />
      )}
    </li>
  )
}

function Contact({ c, geo, lng, t }: { c: Contact; ip: string; geo?: GeoInfo; lng: string; t: (k: string, o?: Record<string, unknown>) => string }) {
  return (
    <span className="flex flex-col min-w-0">
      <span className="flex flex-wrap items-center gap-x-2 min-w-0">
        <span className="text-soft">{c.hourly ? t('tl.with_') : c.initiated ? t('tl.to_') : t('tl.from_')}</span>
        <Link to={`/ip/${c.peer}`} className="font-mono text-[13px]">{c.peer}</Link>
        <GeoTag info={geo} />
        <span className="text-[12px] rounded-md px-1.5 py-0.5 bg-surface-2 text-soft">{serviceName(c.proto, c.port)}</span>
      </span>
      <span className="text-[12px] text-muted">
        ↑ {bytes(c.bytes_out)} · ↓ {bytes(c.bytes_in)} · {t('tl.flows', { n: count(c.flows, lng) })} · {t('tl.until', { date: dateTime(c.last_seen, lng) })}
      </span>
    </span>
  )
}
