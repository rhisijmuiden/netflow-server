export type Range = '1h' | '24h' | '7d' | '30d'

export interface Point { t: string; in: number; out: number }
export interface Talker { src: string; dst: string; proto: number; port: number; bytes: number; packets: number; flows: number }
export interface Binding { addr?: string; mac?: string; first_seen: string; last_seen: string; flows: number; bytes: number }
export interface MacReport { mac: string; name?: string; addresses: Binding[] | null; geo: Record<string, GeoInfo> }
export interface Service { proto: number; port: number; bytes: number; packets: number; flows: number; hosts: number }
export interface GeoInfo { country?: string; asn?: number; org?: string; private?: boolean; host?: string; mac?: string; domain?: string }
export interface Share {
  key: string; name?: string; bytes: number; flows: number; hosts: number
  out_bytes?: number; in_bytes?: number; out_hosts?: number; in_hosts?: number
}
export interface Overview {
  from: string; to: string; bytes: number; packets: number; flows: number; hosts: number
  bucket_secs: number; series: Point[] | null; top: Talker[] | null
  services: Service[] | null; transports: Service[] | null
  geo: Record<string, GeoInfo>; countries: Share[] | null; asns: Share[] | null
  all_countries: Share[] | null; country_hosts: Record<string, { addr: string; host?: string; org?: string; bytes: number; out?: number; in?: number }[]> | null
  home_country?: string
}
export interface Peer {
  addr: string; proto: number; port: number; bytes_out: number; bytes_in: number
  packets: number; flows: number; first_seen: string; last_seen: string
}
export interface IPReport {
  ip: string; from: string; to: string; bytes_out: number; bytes_in: number; flows: number; peers: number
  first_seen: string; last_seen: string; mac?: string; vlan?: number
  bucket_secs: number; timeline: Point[] | null; top_peers: Peer[] | null
  services: Service[] | null; self: GeoInfo; geo: Record<string, GeoInfo>; countries: Share[] | null
  devices: Binding[] | null
  domains?: Domain[]
}
export interface Domain { name: string; queries: number; last: string; clients?: number }
export interface DnsStatus { running: boolean; error?: string; since?: string; queries: number; failed: number; clients: number }
export interface DnsSettings { enabled: boolean; listen: string; upstreams: string[] | null; status?: DnsStatus; server_addr?: string }
export interface FlowRow {
  start: string; end: string; src: string; dst: string; src_port: number; dst_port: number
  proto: number; bytes: number; packets: number; exporter: string
}
export interface Exporter {
  address: string; first_seen: string; last_seen: string; packets: number; flows: number; errors: number; versions: number[]
}
export interface Info {
  name: string; version: string; commit: string; build_date: string; channel: string; branch: string
  uptime_secs: number; collector: string; flows_written: number; flows_failed: number; flows_dropped: number
  retention_days: number; geoip_ready: boolean; intel_feeds?: number
}

export type Severity = 'info' | 'warning' | 'critical'
export type AlertKind = 'threat' | 'port_scan' | 'host_scan' | 'beacon' | 'new_device' | 'new_country' | 'new_asn' | 'upload_spike'
export interface Alert {
  id: string; ts: string; kind: AlertKind; severity: Severity; title: string
  src?: string; dst?: string; port?: number; proto?: number; detail?: string
  acked: boolean; acked_by?: string; acked_at?: string
}
export interface AlertList { alerts: Alert[]; geo: Record<string, GeoInfo> }
export interface AlertCounts { open: Partial<Record<Severity, number>>; learning?: boolean; learning_until?: string }
export interface AlertFilter { range: string; severity?: string; kind?: string; state?: string; ip?: string }
export interface NotifyStatus { at: string; ok: boolean; error?: string; count: number }
export interface NotifySettings {
  smtp: { host: string; port: number; security: string; auth: string; username: string; password?: string; from: string; from_name: string; skip_verify: boolean }
  email: { enabled: boolean; to: string[] | null; min_severity: string }
  webhook: { enabled: boolean; url: string; format: string; min_severity: string; secret?: string }
  language: string; base_url: string
  has_password?: boolean; has_secret?: boolean; status?: Record<string, NotifyStatus>
}
export interface UnifiStatus { at: string; ok: boolean; error?: string; clients: number; devices: number; sites: number }
export interface UnifiSettings { enabled: boolean; url: string; api_key?: string; skip_verify: boolean; has_key?: boolean; status?: UnifiStatus }
export interface Contact {
  hourly?: boolean; peer: string; proto: number; port: number; initiated: boolean; first_seen: string; last_seen: string
  bytes_out: number; bytes_in: number; flows: number
}
export interface Timeline {
  ip: string; from: string; to: string; contacts: Contact[]; more: boolean; alerts: Alert[]; devices: Binding[]; geo: Record<string, GeoInfo>
}
export interface AuditEntry { ts: string; user: string; client: string; action: string; target?: string; detail?: string; ok: boolean }
export interface Retention { flows_days: number; hourly_days: number; minute_days: number; alerts_days: number; audit_days: number }
export interface RetentionInfo {
  retention: Retention
  tables: { table: string; rows: number; bytes: number; oldest: string }[]
  disk: { free: number; total: number }
}
export interface FeedStatus { id: string; name: string; url: string; severity: Severity; about: string; entries: number; updated?: string; error?: string }

/** What the statistics look at: time range plus optional protocol and port. */
export interface Filter { range: Range; proto?: string; port?: string }

function qs(f: Filter, extra: Record<string, string | undefined> = {}): string {
  const p = new URLSearchParams({ range: f.range })
  if (f.proto) p.set('proto', f.proto)
  if (f.port) p.set('port', f.port)
  for (const [k, v] of Object.entries(extra)) if (v) p.set(k, v)
  return p.toString()
}

export interface Session { user: string; must_change: boolean }

/** Fired when the API says the session is gone, so the app shows the login page. */
export const LOGGED_OUT = 'nfs:logged-out'

export class ApiError extends Error {
  constructor(public status: number, public code: string) {
    super(code)
  }
}

async function send<T>(path: string, body?: unknown): Promise<T> {
  const res = await fetch(path, {
    method: 'POST',
    headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
    body: JSON.stringify(body ?? {}),
  })
  if (!res.ok) {
    let code = `${res.status}`
    try {
      code = (await res.json())?.error ?? code
    } catch {
      /* not json */
    }
    throw new ApiError(res.status, code)
  }
  return (res.status === 204 ? undefined : await res.json()) as T
}

async function put<T>(path: string, body: unknown): Promise<T> {
  const res = await fetch(path, {
    method: 'PUT',
    headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (res.status === 401) window.dispatchEvent(new Event(LOGGED_OUT))
  const data = await res.json().catch(() => ({}))
  if (!res.ok) throw new Error(data?.error ?? `${res.status}`)
  return data as T
}

async function get<T>(path: string): Promise<T> {
  const res = await fetch(path, { headers: { Accept: 'application/json' } })
  if (res.status === 401) window.dispatchEvent(new Event(LOGGED_OUT))
  if (!res.ok) {
    let msg = `${res.status} ${res.statusText}`
    try {
      const body = await res.json()
      if (body?.error) msg = body.error
    } catch {
      /* not json */
    }
    throw new Error(msg)
  }
  return res.json() as Promise<T>
}

export const api = {
  me: () => get<Session | null>('/api/auth/me'),
  login: (username: string, password: string) => send<Session>('/api/auth/login', { username, password }),
  logout: () => send<void>('/api/auth/logout'),
  changePassword: (current: string, next: string) => send<void>('/api/auth/password', { current, new: next }),
  info: () => get<Info>('/api/info'),
  overview: (f: Filter) => get<Overview>(`/api/overview?${qs(f)}`),
  exporters: () => get<Exporter[]>('/api/exporters'),
  ip: (ip: string, f: Filter) => get<IPReport>(`/api/ip/${encodeURIComponent(ip)}?${qs(f)}`),
  flows: (ip: string, f: Filter, peer?: string) =>
    get<FlowRow[]>(`/api/ip/${encodeURIComponent(ip)}/flows?${qs(f, { limit: '200', peer })}`),
  mac: (mac: string, f: Filter) => get<MacReport>(`/api/mac/${encodeURIComponent(mac)}?${qs(f)}`),
  alerts: (f: AlertFilter) => get<AlertList>(`/api/alerts?${new URLSearchParams(Object.entries(f).filter(([, v]) => v) as [string, string][])}`),
  alertCounts: () => get<AlertCounts>('/api/alerts/counts'),
  ackAlerts: (ids: string[], acked = true) => send<{ updated: number }>('/api/alerts/ack', { ids, acked }),
  intel: () => get<{ feeds: FeedStatus[] | null }>('/api/intel'),
  notifySettings: () => get<NotifySettings>('/api/settings/notify'),
  saveNotify: (s: unknown) => put<NotifySettings>('/api/settings/notify', s),
  testNotify: (s: unknown) => send<{ ok: boolean }>('/api/settings/notify/test', s),
  unifiSettings: () => get<UnifiSettings>('/api/settings/unifi'),
  saveUnifi: (s: unknown) => put<UnifiSettings>('/api/settings/unifi', s),
  testUnifi: (s: unknown) => send<UnifiStatus>('/api/settings/unifi/test', s),
  dnsSettings: () => get<DnsSettings>('/api/settings/dnslog'),
  saveDns: (s: DnsSettings) => put<DnsSettings>('/api/settings/dnslog', s),
  timeline: (ip: string, from: string, to: string) =>
    get<Timeline>(`/api/timeline/${encodeURIComponent(ip)}?${new URLSearchParams({ from, to })}`),
  audit: (range: string, action: string) => get<AuditEntry[]>(`/api/audit?${new URLSearchParams(action ? { range, action } : { range })}`),
  retention: () => get<RetentionInfo>('/api/settings/retention'),
  saveRetention: (r: Retention) => put<RetentionInfo>('/api/settings/retention', r),
  flowsCsvUrl: (ip: string, f: Filter) => `/api/ip/${encodeURIComponent(ip)}/flows?${qs(f, { limit: '5000', format: 'csv' })}`,
}
