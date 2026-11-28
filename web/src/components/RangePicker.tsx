import { useTranslation } from 'react-i18next'
import type { Range } from '../api'

const RANGES: Range[] = ['1h', '24h', '7d', '30d']

export function RangePicker({ value, onChange }: { value: Range; onChange: (r: Range) => void }) {
  const { t } = useTranslation()
  return (
    <div className="seg" role="group" aria-label={t('range.label')}>
      {RANGES.map((r) => (
        <button key={r} type="button" aria-pressed={r === value} onClick={() => onChange(r)}>
          {r}
        </button>
      ))}
    </div>
  )
}

export const RANGE_SECONDS: Record<Range, number> = { '1h': 3600, '24h': 86400, '7d': 604800, '30d': 2592000 }
