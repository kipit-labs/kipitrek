import { Clock, MoveUpRight, Route } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { MetaItem } from '@kipit-labs/kipitidy/meta'
import { formatDistance, formatDuration, formatElevation } from '@/lib/format'

/** Distance, climb and time, each led by its icon; goes in a `Meta`. */
export function HikeFacts({ distanceM, elevationGainM, durationS = 0 }: { distanceM: number; elevationGainM: number; durationS?: number }) {
  const { t } = useTranslation()
  return (
    <>
      <MetaItem icon={Route}>{formatDistance(distanceM)}</MetaItem>
      <MetaItem icon={MoveUpRight}>
        {formatElevation(elevationGainM)}
        <span className="sr-only"> {t('hikes.columns.gain')}</span>
      </MetaItem>
      {durationS > 0 && <MetaItem icon={Clock}>{formatDuration(durationS)}</MetaItem>}
    </>
  )
}
