export type Range = '1h' | '24h' | '7d' | '30d'

export interface Point { t: string; in: number; out: number }
export interface Talker { src: string; dst: string; proto: number; port: number; bytes: number; packets: number; flows: number }
export interface Overview {
  from: string; to: string; bytes: number; packets: number; flows: number; hosts: number
  bucket_secs: number; series: Point[] | null; top: Talker[] | null
}
export interface Peer {
  addr: string; proto: number; port: number; bytes_out: number; bytes_in: number
  packets: number; flows: number; first_seen: string; last_seen: string
}
export interface IPReport {
  ip: string; from: string; to: string; bytes_out: number; bytes_in: number; flows: number; peers: number
  first_seen: string; last_seen: string; mac?: string; vlan?: number
  bucket_secs: number; timeline: Point[] | null; top_peers: Peer[] | null
}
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
  retention_days: number
}

async function get<T>(path: string): Promise<T> {
  const res = await fetch(path, { headers: { Accept: 'application/json' } })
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
  info: () => get<Info>('/api/info'),
  overview: (r: Range) => get<Overview>(`/api/overview?range=${r}`),
  exporters: () => get<Exporter[]>('/api/exporters'),
  ip: (ip: string, r: Range) => get<IPReport>(`/api/ip/${encodeURIComponent(ip)}?range=${r}`),
  flows: (ip: string, r: Range, peer?: string) =>
    get<FlowRow[]>(`/api/ip/${encodeURIComponent(ip)}/flows?range=${r}&limit=200${peer ? `&peer=${encodeURIComponent(peer)}` : ''}`),
  flowsCsvUrl: (ip: string, r: Range) => `/api/ip/${encodeURIComponent(ip)}/flows?range=${r}&limit=5000&format=csv`,
}
