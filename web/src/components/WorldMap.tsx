import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import * as echarts from 'echarts'
import { feature } from 'topojson-client'
import type { Topology, GeometryCollection } from 'topojson-specification'
import countries110m from 'world-atlas/countries-110m.json'
import isoCountries from 'i18n-iso-countries'
import type { Share } from '../api'
import { bytes, countryName } from '../format'
import { EChart, cssVar } from './EChart'

type Ring = [number, number][]

// Register the map once: world-atlas uses numeric ISO codes, the API uses
// two-letter codes, so each feature is renamed to its alpha-2 code.
const centroids = new Map<string, [number, number]>()
let registered = false
function ensureMap() {
  if (registered) return
  const topo = countries110m as unknown as Topology<{ countries: GeometryCollection }>
  const fc = feature(topo, topo.objects.countries) as unknown as GeoJSON.FeatureCollection
  fc.features = fc.features.filter((f) => f.id !== '010') // Antarctica
  for (const f of fc.features) {
    const cc = isoCountries.numericToAlpha2(String(f.id)) ?? String(f.id)
    f.properties = { ...(f.properties ?? {}), name: cc }
    // Centre of the largest polygon, good enough to anchor a line.
    const g = f.geometry
    const polys: Ring[][] = g.type === 'Polygon' ? [g.coordinates as Ring[]] : g.type === 'MultiPolygon' ? (g.coordinates as Ring[][]) : []
    // Rings that cross the date line (Russia, Fiji) would be drawn as a band
    // across the whole map; move their western half past 180 degrees.
    for (const p of polys) {
      for (const ring of p) {
        const xs = ring.map((c) => c[0])
        if (Math.max(...xs) - Math.min(...xs) > 180) for (const c of ring) if (c[0] < 0) c[0] += 360
      }
    }
    let best: Ring | null = null
    for (const p of polys) if (!best || p[0].length > best.length) best = p[0]
    if (best) {
      const xs = best.map((c) => c[0])
      const ys = best.map((c) => c[1])
      centroids.set(cc, [(Math.min(...xs) + Math.max(...xs)) / 2, (Math.min(...ys) + Math.max(...ys)) / 2])
    }
  }
  echarts.registerMap('world', fc as never)
  registered = true
}

/** Which connections the map shows: started by your network, by the internet, or both. */
export type Direction = 'both' | 'out' | 'in'

/** Traffic of a share in the chosen direction. */
export function dirBytes(d: Share, mode: Direction): number {
  return mode === 'out' ? d.out_bytes ?? 0 : mode === 'in' ? d.in_bytes ?? 0 : d.bytes
}

function rgb(hex: string): [number, number, number] {
  const h = hex.replace('#', '')
  const n = parseInt(h.length === 3 ? h.split('').map((c) => c + c).join('') : h, 16)
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255]
}

/** Mix the inbound and outbound colour by the outbound share, faded by volume. */
function blend(inC: string, outC: string, outShare: number, alpha: number): string {
  const a = rgb(inC)
  const b = rgb(outC)
  const m = a.map((v, i) => Math.round(v + (b[i] - v) * outShare))
  return `rgba(${m[0]},${m[1]},${m[2]},${alpha.toFixed(3)})`
}

export function WorldMap({ data, home, selected, onSelect, mode }: {
  data: Share[]
  home?: string
  selected: string | null
  onSelect: (cc: string | null) => void
  mode: Direction
}) {
  const { t, i18n } = useTranslation()
  ensureMap()

  const option = useMemo<echarts.EChartsOption>(() => {
    const known = data.filter((d) => d.key !== '??' && dirBytes(d, mode) > 0)
    const max = Math.max(1, ...known.map((d) => dirBytes(d, mode)))
    const outC = cssVar('--outbound') || '#2DD4BF'
    const inC = cssVar('--inbound') || '#A78BFA'
    const homeAt = home ? centroids.get(home) : undefined
    const width = (b: number) => 0.6 + 3.4 * Math.sqrt(b / max)
    const dim = (cc: string) => (selected && selected !== cc ? 0.1 : 0.6)
    const targets = known.filter((d) => d.key !== home && centroids.has(d.key))
    // Outgoing lines run from home to the country, incoming lines the other
    // way and bend to the other side, so both stay visible.
    const outLines = homeAt && mode !== 'in'
      ? [...targets].sort((a, b) => (b.out_bytes ?? 0) - (a.out_bytes ?? 0)).filter((d) => (d.out_bytes ?? 0) > 0).slice(0, 40).map((d) => ({
          coords: [homeAt, centroids.get(d.key)!],
          lineStyle: { width: width(d.out_bytes ?? 0), opacity: dim(d.key) },
        }))
      : []
    const inLines = homeAt && mode !== 'out'
      ? [...targets].sort((a, b) => (b.in_bytes ?? 0) - (a.in_bytes ?? 0)).filter((d) => (d.in_bytes ?? 0) > 0).slice(0, 40).map((d) => ({
          coords: [centroids.get(d.key)!, homeAt],
          lineStyle: { width: width(d.in_bytes ?? 0), opacity: dim(d.key) },
        }))
      : []
    const lng = i18n.language
    // With a shared geo component ECharts paints regions from geo.regions,
    // not from the series data, so the colours go there.
    const regions = known.map((d) => {
      const v = dirBytes(d, mode)
      const share = mode === 'out' ? 1 : mode === 'in' ? 0 : (d.out_bytes ?? 0) / Math.max(1, d.bytes)
      const color = blend(inC, outC, share, 0.28 + 0.72 * Math.sqrt(v / max))
      return {
        name: d.key,
        itemStyle: { areaColor: color, ...(selected === d.key ? { borderColor: cssVar('--text'), borderWidth: 1.2 } : {}) },
        emphasis: { itemStyle: { areaColor: color } },
      }
    })
    return {
      tooltip: {
        trigger: 'item',
        formatter: (p) => {
          const x = p as { name?: string; data?: Share }
          if (!x.name) return ''
          const name = countryName(x.name, lng)
          if (!x.data?.bytes) return name
          const d = x.data
          const row = (c: string, label: string, b: number, h: number) =>
            `<span style="display:inline-block;width:8px;height:8px;border-radius:50%;background:${c};margin-right:6px"></span>${label}: <b>${bytes(b)}</b> · ${t('overview.hostsCount', { n: h })}`
          return [
            `<b>${name}</b>`,
            mode !== 'in' ? row(outC, t('overview.dirOut'), d.out_bytes ?? 0, d.out_hosts ?? 0) : '',
            mode !== 'out' ? row(inC, t('overview.dirIn'), d.in_bytes ?? 0, d.in_hosts ?? 0) : '',
          ].filter(Boolean).join('<br/>')
        },
      },
      geo: {
        map: 'world', roam: true, zoom: 1.15, center: [10, 25], silent: true,
        itemStyle: { areaColor: cssVar('--surface-2'), borderColor: cssVar('--bg'), borderWidth: 0.6 },
        regions,
      },
      series: [
        {
          type: 'map', geoIndex: 0, selectedMode: 'single',
          data: known.map((d) => ({ ...d, name: d.key, value: dirBytes(d, mode) })),
        },
        {
          type: 'lines', coordinateSystem: 'geo', zlevel: 1, silent: true,
          effect: { show: true, period: 5, trailLength: 0.3, symbolSize: 3, color: outC },
          lineStyle: { color: outC, curveness: 0.25 },
          data: outLines,
        },
        {
          type: 'lines', coordinateSystem: 'geo', zlevel: 1, silent: true,
          effect: { show: true, period: 5, trailLength: 0.3, symbolSize: 3, color: inC },
          lineStyle: { color: inC, curveness: 0.25 },
          data: inLines,
        },
        ...(homeAt ? [{
          type: 'effectScatter' as const, coordinateSystem: 'geo' as const, zlevel: 2, silent: true,
          data: [{ name: home, value: homeAt }], symbolSize: 8, itemStyle: { color: cssVar('--text') },
        }] : []),
      ],
    }
  }, [data, home, selected, mode, t, i18n.language])

  return (
    <EChart
      option={option} height={380} label={t('overview.map')}
      onClick={(p) => {
        if (p.seriesType !== 'map') return
        const cc = p.name
        onSelect(!cc || cc === selected ? null : cc)
      }}
    />
  )
}

/** Legend and switch for the map. */
export function DirectionLegend({ mode, onChange }: { mode: Direction; onChange: (m: Direction) => void }) {
  const { t } = useTranslation()
  const dot = (v: string) => <span className="h-2.5 w-2.5 rounded-full shrink-0" style={{ background: `var(${v})` }} aria-hidden="true" />
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
      <div className="seg" role="group" aria-label={t('overview.direction')}>
        {(['both', 'out', 'in'] as Direction[]).map((m) => (
          <button key={m} type="button" aria-pressed={mode === m} onClick={() => onChange(m)} className="inline-flex items-center gap-1.5">
            {m === 'out' && dot('--outbound')}
            {m === 'in' && dot('--inbound')}
            {t(`overview.dir_${m}`)}
          </button>
        ))}
      </div>
      <span className="flex flex-wrap gap-x-4 gap-y-1">
        <span className="inline-flex items-center gap-1.5 text-[12px] text-soft">{dot('--outbound')} {t('overview.legendOut')}</span>
        <span className="inline-flex items-center gap-1.5 text-[12px] text-soft">{dot('--inbound')} {t('overview.legendIn')}</span>
      </span>
    </div>
  )
}
