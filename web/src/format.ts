const PROTO: Record<number, string> = { 1: 'ICMP', 6: 'TCP', 17: 'UDP', 47: 'GRE', 50: 'ESP', 58: 'ICMPv6' }

const SERVICES: Record<string, string> = {
  'tcp/443': 'HTTPS', 'udp/443': 'QUIC', 'tcp/80': 'HTTP', 'udp/53': 'DNS', 'tcp/53': 'DNS',
  'tcp/853': 'DoT', 'tcp/22': 'SSH', 'udp/123': 'NTP', 'tcp/445': 'SMB', 'tcp/139': 'SMB',
  'tcp/25': 'SMTP', 'tcp/587': 'SMTP', 'tcp/465': 'SMTPS', 'tcp/993': 'IMAPS', 'tcp/3389': 'RDP',
  'udp/67': 'DHCP', 'udp/68': 'DHCP', 'udp/5353': 'mDNS', 'udp/1900': 'SSDP', 'udp/51820': 'WireGuard',
  'tcp/8443': 'HTTPS-alt', 'tcp/8080': 'HTTP-alt', 'udp/2055': 'NetFlow', 'udp/514': 'Syslog',
  'tcp/3306': 'MySQL', 'tcp/5432': 'PostgreSQL', 'tcp/1883': 'MQTT', 'tcp/8883': 'MQTTS',
}

export function protoName(p: number): string {
  return PROTO[p] ?? `IP/${p}`
}

/** "HTTPS (TCP/443)" style label. */
export function serviceLabel(proto: number, port: number): string {
  const p = protoName(proto)
  if (proto !== 6 && proto !== 17) return p
  const svc = SERVICES[`${p.toLowerCase()}/${port}`]
  return svc ? `${svc} (${p}/${port})` : `${p}/${port}`
}

export type ServiceGroup = 'https' | 'dns' | 'ssh' | 'ntp' | 'smb' | 'http' | 'other'

export function serviceGroup(proto: number, port: number): ServiceGroup {
  if (port === 443 || port === 8443 || port === 853) return 'https'
  if (port === 53 || port === 5353) return 'dns'
  if (proto === 6 && port === 22) return 'ssh'
  if (proto === 17 && port === 123) return 'ntp'
  if (proto === 6 && (port === 445 || port === 139)) return 'smb'
  if (proto === 6 && (port === 80 || port === 8080)) return 'http'
  return 'other'
}

export const GROUP_COLOR: Record<ServiceGroup, string> = {
  https: '#2DD4BF', dns: '#60A5FA', ssh: '#F59E0B', ntp: '#A78BFA', smb: '#F472B6', http: '#94A3B8', other: '#FDE047',
}
export const GROUP_LABEL: Record<ServiceGroup, string> = {
  https: 'HTTPS/QUIC', dns: 'DNS', ssh: 'SSH', ntp: 'NTP', smb: 'SMB', http: 'HTTP', other: '',
}

export function bytes(n: number): string {
  if (!n) return '0 B'
  const u = ['B', 'KB', 'MB', 'GB', 'TB', 'PB']
  const i = Math.min(u.length - 1, Math.floor(Math.log(n) / Math.log(1000)))
  const v = n / 1000 ** i
  return `${v >= 100 || i === 0 ? v.toFixed(0) : v.toFixed(1)} ${u[i]}`
}

export function bits(perSec: number): string {
  const u = ['bit/s', 'kbit/s', 'Mbit/s', 'Gbit/s', 'Tbit/s']
  let v = perSec
  let i = 0
  while (v >= 1000 && i < u.length - 1) {
    v /= 1000
    i++
  }
  return `${v >= 100 ? v.toFixed(0) : v.toFixed(1)} ${u[i]}`
}

export function count(n: number, lng: string): string {
  return new Intl.NumberFormat(lng === 'nl' ? 'nl-NL' : 'en-GB').format(n)
}

export function dateTime(s: string, lng: string): string {
  const d = new Date(s)
  if (Number.isNaN(d.getTime()) || d.getFullYear() < 2000) return '–'
  return d.toLocaleString(lng === 'nl' ? 'nl-NL' : 'en-GB', { dateStyle: 'short', timeStyle: 'medium' })
}

export function duration(ms: number): string {
  if (ms < 1000) return `${Math.max(0, Math.round(ms))} ms`
  const s = Math.round(ms / 1000)
  if (s < 60) return `${s}s`
  const m = Math.floor(s / 60)
  if (m < 60) return `${m}m ${s % 60}s`
  return `${Math.floor(m / 60)}h ${m % 60}m`
}

export function isIP(s: string): boolean {
  const v4 = /^(25[0-5]|2[0-4]\d|1?\d?\d)(\.(25[0-5]|2[0-4]\d|1?\d?\d)){3}$/
  return v4.test(s) || (s.includes(':') && /^[0-9a-fA-F:.]+$/.test(s))
}

/** Regional-indicator flag for an ISO country code, e.g. "NL" -> the Dutch flag. */
export function flag(cc?: string): string {
  if (!cc || !/^[A-Z]{2}$/.test(cc)) return ''
  return String.fromCodePoint(...[...cc].map((c) => 0x1f1e6 + c.charCodeAt(0) - 65))
}

/** Country name in the UI language, falling back to the code. */
export function countryName(cc: string, lng: string): string {
  try {
    return new Intl.DisplayNames([lng], { type: 'region' }).of(cc) ?? cc
  } catch {
    return cc
  }
}

/** Name for a protocol/port pair as used in the statistics, e.g. "HTTPS", "QUIC", "TCP/8123", "ICMP". */
export function serviceName(proto: number, port: number): string {
  const p = protoName(proto)
  if (!port || (proto !== 6 && proto !== 17)) return p
  return SERVICES[`${p.toLowerCase()}/${port}`] ?? `${p}/${port}`
}

/** Value for the proto filter parameter. */
export function protoParam(proto: number): string {
  return proto === 6 ? 'tcp' : proto === 17 ? 'udp' : proto === 1 ? 'icmp' : String(proto)
}

export function isMAC(s: string): boolean {
  return /^([0-9a-f]{2}[:-]){5}[0-9a-f]{2}$/i.test(s.trim()) || /^[0-9a-f]{12}$/i.test(s.trim())
}

/** aa:bb:cc:dd:ee:ff in lower case. */
export function normMAC(s: string): string {
  const h = s.replace(/[^0-9a-f]/gi, '').toLowerCase()
  return h.match(/.{2}/g)?.join(':') ?? s
}
