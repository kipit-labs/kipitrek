import { describe, expect, it } from 'vitest'

import { estimatedDurationS, paceFrom, toblerMS, type PaceBucket } from './estimate'

const bucket = (gradient: number, distanceM: number, movingS = 0): PaceBucket => ({ gradient, distanceM, movingS })

/** What walking km at each gradient leaves behind, `slower` times Tobler's. */
const walk = (slower: number, km: Record<number, number>) =>
  Object.entries(km).map(([g, d]) => bucket(Number(g), d * 1000, ((d * 1000) / toblerMS(Number(g))) * slower))

describe('toblerMS', () => {
  it('walks 5 km/h on the flat, 6 slightly downhill', () => {
    expect(toblerMS(0) * 3.6).toBeCloseTo(5.04, 2)
    expect(toblerMS(-5) * 3.6).toBeCloseTo(6)
  })
})

describe('paceFrom', () => {
  it('is an average hiker without an hour of walking', () => {
    const pace = paceFrom([bucket(0, 3000, 3000)])
    expect(pace.personal).toBe(false)
    expect(pace.speedMS(0)).toBe(toblerMS(0))
  })

  it('comes to your own speed where you walked a lot', () => {
    const pace = paceFrom([bucket(0, 100_000, 100_000), bucket(20, 50_000, 125_000)])
    expect(pace.personal).toBe(true)
    expect(pace.speedMS(0)).toBeCloseTo(1, 1)
    expect(pace.speedMS(20)).toBeCloseTo(0.4, 1)
  })

  it('makes gradients you never walked as slow as you are', () => {
    const pace = paceFrom(walk(1.5, { 0: 60 }))
    expect(toblerMS(30) / pace.speedMS(30)).toBeCloseTo(1.5, 1)
  })

  it('is not carried away by a few meters', () => {
    const pace = paceFrom([...walk(1, { 0: 60 }), bucket(30, 50, 1000)])
    expect(pace.speedMS(30) / toblerMS(30)).toBeGreaterThan(0.6)
  })
})

describe('estimatedDurationS', () => {
  const pace = paceFrom([])

  it('takes the ground as flat when its elevation is unknown', () => {
    expect(estimatedDurationS({ distanceM: 5040 }, pace)).toBeCloseTo(3600, -1)
    expect(estimatedDurationS({ distanceM: 0 }, pace)).toBe(0)
  })

  it('goes gradient by gradient over the whole distance', () => {
    const steep = { distanceM: 2000, pace: [bucket(0, 500), bucket(30, 500)] }
    expect(estimatedDurationS(steep, pace)).toBeCloseTo(1000 / toblerMS(0) + 1000 / toblerMS(30))
  })

  it("finds a hike of yours again from the others'", () => {
    const pace = paceFrom(walk(1.3, { [-20]: 8, [-10]: 10, 0: 15, 10: 10, 20: 8 }))
    const next = walk(1.3, { [-20]: 3, 0: 4, 20: 3 })
    const actual = next.reduce((s, b) => s + b.movingS, 0)
    const got = estimatedDurationS({ distanceM: 10_000, pace: next }, pace)
    expect(Math.abs(got / actual - 1)).toBeLessThan(0.05)
  })
})
