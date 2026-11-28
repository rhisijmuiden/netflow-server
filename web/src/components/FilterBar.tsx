import { useEffect, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import type { Filter } from '../api'
import { RangePicker } from './RangePicker'

const PRESETS: { label: string; proto?: string; port?: string }[] = [
  { label: 'HTTPS', proto: 'tcp', port: '443' },
  { label: 'QUIC', proto: 'udp', port: '443' },
  { label: 'DNS', port: '53' },
  { label: 'HTTP', proto: 'tcp', port: '80' },
  { label: 'SSH', proto: 'tcp', port: '22' },
  { label: 'ICMP', proto: 'icmp' },
]

/** Time range, protocol and port filter shared by the statistics pages. */
export function FilterBar({ filter, onChange }: { filter: Filter; onChange: (f: Partial<Filter>) => void }) {
  const { t } = useTranslation()
  const [port, setPort] = useState(filter.port ?? '')
  useEffect(() => setPort(filter.port ?? ''), [filter.port])
  const portInvalid = port !== '' && (!/^\d{1,5}$/.test(port) || Number(port) > 65535)

  const applyPort = (e?: FormEvent) => {
    e?.preventDefault()
    if (!portInvalid && port !== (filter.port ?? '')) onChange({ port: port || undefined })
  }
  const active = !!(filter.proto || filter.port)

  return (
    <div className="card p-3 flex flex-wrap items-center gap-2.5" role="group" aria-label={t('filter.label')}>
      <RangePicker value={filter.range} onChange={(range) => onChange({ range })} />
      <label className="sr-only" htmlFor="f-proto">{t('filter.protocol')}</label>
      <select
        id="f-proto" value={filter.proto ?? ''} onChange={(e) => onChange({ proto: e.target.value || undefined })}
        className="input !w-auto !min-h-10 cursor-pointer"
      >
        <option value="">{t('filter.allProtocols')}</option>
        <option value="tcp">TCP</option>
        <option value="udp">UDP</option>
        <option value="icmp">ICMP</option>
        <option value="58">ICMPv6</option>
        <option value="47">GRE</option>
        <option value="50">ESP</option>
        {filter.proto && !['tcp', 'udp', 'icmp', '58', '47', '50'].includes(filter.proto) && <option value={filter.proto}>{filter.proto}</option>}
      </select>
      <form onSubmit={applyPort} className="flex items-center gap-1.5">
        <label className="sr-only" htmlFor="f-port">{t('filter.port')}</label>
        <input
          id="f-port" inputMode="numeric" placeholder={t('filter.portPlaceholder')} value={port}
          onChange={(e) => setPort(e.target.value.trim())} onBlur={() => applyPort()} aria-invalid={portInvalid}
          className="input !w-[130px] !min-h-10"
        />
      </form>
      <div className="flex flex-wrap gap-1.5">
        {PRESETS.map((p) => {
          const on = (filter.proto ?? '') === (p.proto ?? '') && (filter.port ?? '') === (p.port ?? '')
          return (
            <button
              key={p.label} type="button" aria-pressed={on}
              onClick={() => onChange(on ? { proto: undefined, port: undefined } : { proto: p.proto, port: p.port })}
              className={`min-h-9 px-3 rounded-full border text-[12px] cursor-pointer ${on ? 'bg-accent text-on-accent border-accent font-semibold' : 'bg-transparent text-soft border-line hover:border-accent'}`}
            >
              {p.label}
            </button>
          )
        })}
      </div>
      {active && (
        <button type="button" className="btn !min-h-9 ml-auto" onClick={() => onChange({ proto: undefined, port: undefined })}>
          {t('filter.clear')}
        </button>
      )}
    </div>
  )
}
