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

export function WorldMap({ data, home, selected, onSelect }: {
  data: Share[]
  home?: string
  selected: string | null
  onSelect: (cc: string | null) => void
}) {
  const { t, i18n } = useTranslation()
  ensureMap()

  const option = useMemo<echarts.EChartsOption>(() => {
    const known = data.filter((d) => d.key !== '??')
    const max = Math.max(1, ...known.map((d) => d.bytes))
    const accent = cssVar('--accent')
    const homeAt = home ? centroids.get(home) : undefined
    const lines = homeAt
      ? known.filter((d) => d.key !== home && centroids.has(d.key)).slice(0, 40).map((d) => ({
          coords: [homeAt, centroids.get(d.key)!],
          lineStyle: { width: 0.6 + 3.4 * Math.sqrt(d.bytes / max), opacity: selected && selected !== d.key ? 0.12 : 0.55 },
        }))
      : []
    return {
      tooltip: {
        trigger: 'item',
        formatter: (p) => {
          const x = p as { name?: string; data?: { bytes?: number; hosts?: number } }
          if (!x.name || !x.data?.bytes) return x.name ? countryName(x.name, i18n.language) : ''
          return `${countryName(x.name, i18n.language)}<br/>${bytes(x.data.bytes)} · ${t('overview.hostsCount', { n: x.data.hosts })}`
        },
      },
      visualMap: {
        show: false, min: 0, max: Math.sqrt(max), dimension: 0, seriesIndex: 0,
        inRange: { color: [accent], colorAlpha: [0.3, 1] },
      },
      geo: {
        map: 'world', roam: true, zoom: 1.15, center: [10, 25], silent: true,
        itemStyle: { areaColor: cssVar('--surface-2'), borderColor: cssVar('--bg'), borderWidth: 0.6 },
      },
      series: [
        {
          type: 'map', geoIndex: 0, selectedMode: 'single',
          data: known.map((d) => ({ name: d.key, value: Math.sqrt(d.bytes), bytes: d.bytes, hosts: d.hosts, selected: d.key === selected })),
        },
        {
          type: 'lines', coordinateSystem: 'geo', zlevel: 1, silent: true,
          effect: { show: true, period: 5, trailLength: 0.3, symbolSize: 3, color: accent },
          lineStyle: { color: accent, curveness: 0.25 },
          data: lines,
        },
        ...(homeAt ? [{
          type: 'effectScatter' as const, coordinateSystem: 'geo' as const, zlevel: 2, silent: true,
          data: [{ name: home, value: homeAt }], symbolSize: 8, itemStyle: { color: accent },
        }] : []),
      ],
    }
  }, [data, home, selected, t, i18n.language])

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
