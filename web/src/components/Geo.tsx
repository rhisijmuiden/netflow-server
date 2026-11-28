import { useTranslation } from 'react-i18next'
import type { GeoInfo } from '../api'
import { countryName, flag } from '../format'

/** Small flag + network owner next to an address. Renders nothing for local addresses. */
export function GeoTag({ info, withOrg = true }: { info?: GeoInfo; withOrg?: boolean }) {
  const { t, i18n } = useTranslation()
  if (!info) return null
  if (info.private) return <span className="text-[11px] text-muted">{t('geo.local')}</span>
  const name = info.country ? countryName(info.country, i18n.language) : ''
  return (
    <span className="inline-flex items-center gap-1.5 text-[11px] text-muted min-w-0" title={[name, info.asn ? `AS${info.asn} ${info.org ?? ''}` : ''].filter(Boolean).join(' · ')}>
      {info.country && <span aria-label={name} role="img" className="text-[13px] leading-none">{flag(info.country)}</span>}
      {withOrg && info.org && <span className="truncate max-w-[180px]">{info.org}</span>}
    </span>
  )
}

/** Attribution required by the DB-IP Lite licence (CC BY 4.0). */
export function GeoCredit() {
  return (
    <a href="https://db-ip.com" target="_blank" rel="noreferrer" className="text-[11px] text-muted no-underline hover:underline">
      IP Geolocation by DB-IP
    </a>
  )
}
