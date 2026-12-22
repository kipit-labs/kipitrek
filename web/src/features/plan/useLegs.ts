import { useQueries } from '@tanstack/react-query'

import { api } from '@/lib/api'

import { straightLeg, type Leg, type Waypoint } from './route'

type LegState = { leg: Leg; /** Drawn straight while the way is looked for, or none was found. */ rough: boolean; error: unknown; loading: boolean; retry: () => void }

/** The way to each waypoint from the one before, asked for once: undoing or moving another point asks for nothing. */
export function useLegs(waypoints: Waypoint[]): LegState[] {
  const pairs = waypoints.slice(1).map((to, i) => ({ from: waypoints[i], to }))
  const answers = useQueries({
    queries: pairs.map(({ from, to }) => {
      const body = { from: [from.lon, from.lat], to: [to.lon, to.lat] }
      return {
        queryKey: ['route', body],
        queryFn: ({ signal }: { signal: AbortSignal }) => api<Leg>('/routes/preview', { method: 'POST', body: JSON.stringify(body), signal }),
        enabled: !to.straight,
        staleTime: Infinity,
        retry: false,
      }
    }),
  })
  return pairs.map(({ from, to }, i) => {
    const { data, error, isFetching, refetch } = answers[i]
    if (to.straight) return { leg: straightLeg(from, to), rough: false, error: null, loading: false, retry: () => {} }
    return { leg: data ?? straightLeg(from, to), rough: !data, error: isFetching ? null : error, loading: isFetching, retry: () => void refetch() }
  })
}
