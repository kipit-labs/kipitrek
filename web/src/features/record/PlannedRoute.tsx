import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { MapRoute } from '@/components/ui/map'
import { linesBetween, type Profile } from '@/features/hike-detail/profile'
import { formatDistance, formatElevation, formatTime } from '@/lib/format'

import { ElevationLine } from './ElevationLine'
import { gainAfter, ROUTE_COLOR, type RouteProgress } from './route'
import type { Totals } from './track'
import { useNow } from './useNow'

/** Below this the walk so far says little about the pace; the route's estimate is used. */
const MIN_PACE_DISTANCE_M = 1000

/** The planned route under the recorded track. */
export function PlannedRouteLine({ profile }: { profile: Profile }) {
  const lines = useMemo(() => linesBetween(profile, 0, profile.lon.length - 1), [profile])
  return lines.map((line, i) => (
    <MapRoute key={i} id={`planned-${i}`} coordinates={line} color={ROUTE_COLOR} width={5} opacity={0.6} dashArray={[2, 1.5]} interactive={false} />
  ))
}

type Props = {
  profile: Profile
  /** How long the whole route is estimated to take. */
  estimatedS: number
  progress: RouteProgress | null
  walked: Totals
}

/** Distance and climb left on the route, the arrival time and the elevation ahead. */
export function RoutePanel({ profile, estimatedS, progress, walked }: Props) {
  const { t } = useTranslation()
  const total = profile.dist[profile.dist.length - 1] ?? 0
  const index = progress?.index ?? 0
  const leftM = Math.max(0, total - profile.dist[index])
  const leftS =
    walked.distanceM >= MIN_PACE_DISTANCE_M && walked.durationS > 0
      ? (leftM / walked.distanceM) * walked.durationS
      : total > 0
        ? (leftM / total) * estimatedS
        : 0
  const now = useNow(30_000)
  const arrival = new Date(now + leftS * 1000)

  return (
    <div className="space-y-1">
      <p className="text-muted-foreground flex justify-between gap-2 text-xs tabular-nums">
        <span>{t('record.left', { distance: formatDistance(leftM), gain: formatElevation(gainAfter(profile, index)) })}</span>
        <span>{t('record.arrival', { time: formatTime(arrival) })}</span>
      </p>
      {profile.has.ele && <ElevationLine dist={profile.dist} ele={profile.ele ?? []} index={index} />}
    </div>
  )
}
