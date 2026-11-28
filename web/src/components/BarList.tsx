import type { ReactNode } from 'react'
import { bytes } from '../format'

export interface BarItem {
  key: string
  label: ReactNode
  sub?: ReactNode
  bytes: number
  color?: string
  onClick?: () => void
  active?: boolean
}

/** Ranked list with a proportional bar behind each row. */
export function BarList({ items, empty, total: grand }: { items: BarItem[]; empty: string; total?: number }) {
  if (items.length === 0) return <p className="m-0 text-muted text-[13px]">{empty}</p>
  const max = Math.max(1, ...items.map((i) => i.bytes))
  const total = grand || items.reduce((s, i) => s + i.bytes, 0) || 1
  return (
    <ul className="m-0 p-0 list-none flex flex-col gap-1">
      {items.map((it) => {
        const inner = (
          <>
            <span
              className="absolute inset-y-0 left-0 rounded-lg opacity-[0.16]"
              style={{ width: `${(100 * it.bytes) / max}%`, background: it.color ?? 'var(--accent)' }}
              aria-hidden="true"
            />
            <span className="relative flex flex-col grow min-w-0">
              <span className="truncate font-medium">{it.label}</span>
              {it.sub && <span className="truncate text-[11px] text-muted">{it.sub}</span>}
            </span>
            <span className="relative text-right shrink-0">
              <span className="block text-[13px] font-semibold tabular-nums">{bytes(it.bytes)}</span>
              <span className="block text-[11px] text-muted tabular-nums">{((100 * it.bytes) / total).toFixed(1)}%</span>
            </span>
          </>
        )
        const cls = `relative w-full flex items-center gap-3 min-h-11 px-3 py-1.5 rounded-lg text-left text-fg ${it.active ? 'ring-1 ring-accent' : ''}`
        return (
          <li key={it.key}>
            {it.onClick ? (
              <button type="button" onClick={it.onClick} aria-pressed={it.active} className={`${cls} border-0 bg-transparent cursor-pointer hover:bg-surface-2`}>{inner}</button>
            ) : (
              <div className={cls}>{inner}</div>
            )}
          </li>
        )
      })}
    </ul>
  )
}
