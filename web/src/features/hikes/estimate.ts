// Other kipit apps get the same estimate from walkS (internal/usecase/hike/planned.go): keep the two alike.

/** The ground covered around one gradient, in percent, and the time spent moving on it (0 without times). */
export type PaceBucket = { gradient: number; distanceM: number; movingS: number }

export type Pace = {
  /** Walking speed at a gradient in percent, in m/s. */
  speedMS: (gradient: number) => number
  /** Whether it comes from your hikes: they hold at least an hour of walking. */
  personal: boolean
}

const MIN_PERSONAL_S = 3600
/** How much Tobler's speed weighs against yours: as this much time overall, and this much ground at each gradient. */
const PRIOR_S = 1800
const PRIOR_M = 1000

/** Tobler's hiking function: an average hiker's speed at a gradient in percent, in m/s, fastest slightly downhill. */
export function toblerMS(gradient: number): number {
  return (6 * Math.exp(-3.5 * Math.abs(gradient / 100 + 0.05))) / 3.6
}

/** Your pace from the ground you walked: Tobler's, made as fast as you are, where you walked little. */
export function paceFrom(walked: PaceBucket[]): Pace {
  const total = walked.reduce((s, b) => s + b.movingS, 0)
  if (total < MIN_PERSONAL_S) return { speedMS: toblerMS, personal: false }
  const average = walked.reduce((s, b) => s + b.distanceM / toblerMS(b.gradient), 0)
  const slower = (total + PRIOR_S) / (average + PRIOR_S)
  const at = new Map(walked.map((b) => [b.gradient, b]))
  return {
    speedMS: (gradient) => {
      const b = at.get(gradient)
      return ((b?.distanceM ?? 0) + PRIOR_M) / ((b?.movingS ?? 0) + (PRIOR_M / toblerMS(gradient)) * slower)
    },
    personal: true,
  }
}

/** Time to walk a route, without breaks: gradient by gradient when its elevation is known, else as flat ground. */
export function estimatedDurationS(route: { distanceM: number; pace?: PaceBucket[] }, { speedMS }: Pace): number {
  const known = route.pace?.reduce((s, b) => s + b.distanceM, 0) ?? 0
  if (!route.pace || known === 0) return route.distanceM / speedMS(0)
  const time = route.pace.reduce((s, b) => s + b.distanceM / speedMS(b.gradient), 0)
  return (time / known) * route.distanceM
}
