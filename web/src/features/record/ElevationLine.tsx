import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { ROUTE_COLOR } from './route'

const W = 300
const H = 48

/** The route's elevation, walked part shaded, with a line where you are. */
export function ElevationLine({ dist, ele, index = 0 }: { dist: number[]; ele: (number | null)[]; index?: number }) {
  const { t } = useTranslation()
  const path = useMemo(() => {
    const known = ele.filter((e): e is number => e !== null)
    const min = Math.min(...known)
    const span = Math.max(1, Math.max(...known) - min)
    const total = dist[dist.length - 1] || 1
    const xs = dist.map((d) => (d / total) * W)
    const ys = ele.map((e) => (e === null ? null : H - 2 - ((e - min) / span) * (H - 4)))
    const points = xs.flatMap((x, i) => (ys[i] === null ? [] : `${x.toFixed(1)},${ys[i].toFixed(1)}`))
    return { xs, d: `M${points.join('L')}` }
  }, [dist, ele])
  const x = path.xs[index] ?? 0

  return (
    <svg viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" className="h-12 w-full" role="img" aria-label={t('record.elevationAhead')}>
      <clipPath id="walked">
        <rect width={x} height={H} />
      </clipPath>
      <path d={`${path.d}L${W},${H}L0,${H}Z`} fill={ROUTE_COLOR} opacity={0.15} />
      <path d={`${path.d}L${W},${H}L0,${H}Z`} fill={ROUTE_COLOR} opacity={0.35} clipPath="url(#walked)" />
      <path d={path.d} fill="none" stroke={ROUTE_COLOR} strokeWidth={1.5} vectorEffect="non-scaling-stroke" />
      <line x1={x} x2={x} y1={0} y2={H} stroke="currentColor" strokeWidth={1} vectorEffect="non-scaling-stroke" />
    </svg>
  )
}
