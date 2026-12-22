import { useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { api } from '@/lib/api'
import { useMe } from '@/lib/auth'

import { estimatedDurationS, paceFrom, type PaceBucket } from './estimate'

/** The ground the signed-in user walked, by gradient. */
export function useWalked() {
  const signedIn = !!useMe().data
  // Under 'hikes', which every change to them refetches.
  return useQuery({ queryKey: ['hikes', 'pace'], queryFn: () => api<PaceBucket[]>('/pace'), enabled: signedIn, staleTime: 60_000 })
}

/** Estimates how long planned routes take, at your pace once known, and says what it is based on. */
export function useEstimate() {
  const { t } = useTranslation()
  const { data } = useWalked()
  const pace = useMemo(() => paceFrom(data ?? []), [data])
  return {
    durationS: (route: { distanceM: number; pace?: PaceBucket[] }) => estimatedDurationS(route, pace),
    note: t(pace.personal ? 'hike.estimateYours' : 'hike.estimateAverage'),
  }
}
