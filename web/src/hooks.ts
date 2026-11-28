import { useCallback, useEffect, useMemo, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import type { Filter, Range } from './api'

export function useAsync<T>(fn: () => Promise<T>, deps: unknown[]) {
  const [data, setData] = useState<T | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(true)
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const run = useCallback(fn, deps)

  useEffect(() => {
    let alive = true
    setLoading(true)
    setError(null)
    run()
      .then((d) => alive && setData(d))
      .catch((e: Error) => alive && setError(e.message))
      .finally(() => alive && setLoading(false))
    return () => {
      alive = false
    }
  }, [run])

  return { data, error, loading }
}

/** Re-render every `ms` so data refreshes. Returns a tick counter. */
export function useTick(ms: number) {
  const [n, setN] = useState(0)
  useEffect(() => {
    const id = setInterval(() => setN((x) => x + 1), ms)
    return () => clearInterval(id)
  }, [ms])
  return n
}

export function useTheme() {
  const [theme, setTheme] = useState<'dark' | 'light'>(() => {
    try {
      return localStorage.getItem('theme') === 'light' ? 'light' : 'dark'
    } catch {
      return 'dark'
    }
  })
  useEffect(() => {
    document.documentElement.dataset.theme = theme
    try {
      localStorage.setItem('theme', theme)
    } catch {
      /* ignore */
    }
  }, [theme])
  return [theme, setTheme] as const
}

const RANGES: Range[] = ['1h', '24h', '7d', '30d']

/** The statistics filter lives in the URL (?range=&proto=&port=) so a view can be shared and survives a reload. */
export function useFilter() {
  const [params, setParams] = useSearchParams()
  const filter = useMemo<Filter>(() => {
    const r = params.get('range') as Range
    return {
      range: RANGES.includes(r) ? r : '24h',
      proto: params.get('proto') ?? undefined,
      port: params.get('port') ?? undefined,
    }
  }, [params])
  const setFilter = useCallback(
    (next: Partial<Filter>) => {
      setParams((cur) => {
        const p = new URLSearchParams(cur)
        for (const [k, v] of Object.entries(next)) {
          if (v) p.set(k, String(v))
          else p.delete(k)
        }
        if (p.get('range') === '24h') p.delete('range')
        return p
      }, { replace: true })
    },
    [setParams],
  )
  return [filter, setFilter] as const
}
