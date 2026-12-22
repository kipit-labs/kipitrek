import type { PaceBucket } from '@/features/hikes/estimate'
import { distanceM } from '@/features/record/track'

/** A point of the route being drawn; straight says how the way there goes: straight, or along paths. */
export type Waypoint = { id: number; lon: number; lat: number; straight: boolean }

/** The way between two waypoints; points are [lon, lat, elevation], null when unknown. */
export type Leg = {
  points: [lon: number, lat: number, ele: number | null][]
  distanceM: number
  elevationGainM: number
  elevationLossM: number
  pace: PaceBucket[]
}

/** The straight way, over ground whose elevation nobody knows. */
export function straightLeg(from: Waypoint, to: Waypoint): Leg {
  const d = distanceM(from, to)
  return {
    points: [
      [from.lon, from.lat, null],
      [to.lon, to.lat, null],
    ],
    distanceM: d,
    elevationGainM: 0,
    elevationLossM: 0,
    pace: [{ gradient: 0, distanceM: d, movingS: 0 }],
  }
}

/** The whole route: its legs one after the other, a point where two meet once. */
export function joinLegs(legs: Leg[]): Leg {
  const points: Leg['points'] = []
  for (const leg of legs) {
    const [first, ...rest] = leg.points
    const last = points[points.length - 1]
    points.push(...(last && first && last[0] === first[0] && last[1] === first[1] ? rest : leg.points))
  }
  const sum = (get: (l: Leg) => number) => legs.reduce((s, l) => s + get(l), 0)
  return {
    points,
    distanceM: sum((l) => l.distanceM),
    elevationGainM: sum((l) => l.elevationGainM),
    elevationLossM: sum((l) => l.elevationLossM),
    pace: legs.flatMap((l) => l.pace),
  }
}
