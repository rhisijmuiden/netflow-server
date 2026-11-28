import { useId, type ReactNode } from 'react'

/** A labelled form field; children get the input id. */
export function Field({ label, hint, children, wide }: { label: string; hint?: string; children: (id: string) => ReactNode; wide?: boolean }) {
  const id = useId()
  return (
    <div className={`field min-w-0 ${wide ? 'sm:col-span-2' : ''}`}>
      <label htmlFor={id}>{label}</label>
      {children(id)}
      {hint && <span className="text-[12px] text-muted">{hint}</span>}
    </div>
  )
}

/** An on/off switch. */
export function Toggle({ checked, onChange, label }: { checked: boolean; onChange: (v: boolean) => void; label: string }) {
  return (
    <label className="inline-flex items-center gap-3 cursor-pointer select-none min-h-10">
      <span className="relative inline-block w-10 h-6 shrink-0">
        <input type="checkbox" className="peer sr-only" checked={checked} onChange={(e) => onChange(e.target.checked)} />
        <span className="absolute inset-0 rounded-full bg-surface-2 border border-line peer-checked:bg-accent peer-checked:border-accent transition-colors" />
        <span className="absolute top-1 left-1 h-4 w-4 rounded-full bg-fg peer-checked:translate-x-4 peer-checked:bg-on-accent transition-transform" />
      </span>
      <span className="font-medium">{label}</span>
    </label>
  )
}
