import { describe, expect, it } from 'vitest'

import { joinLegs, straightLeg, type Leg } from './route'

const leg = (points: Leg['points'], distanceM: number): Leg => ({
  points,
  distanceM,
  elevationGainM: 10,
  elevationLossM: 5,
  pace: [{ gradient: 5, distanceM, movingS: 0 }],
})

describe('joinLegs', () => {
  it('adds legs up, the point where they meet once', () => {
    const a = leg([[6, 45, 1000], [6.1, 45, 1010]], 100)
    const b = leg([[6.1, 45, 1010], [6.2, 45, 1020]], 200)
    expect(joinLegs([a, b])).toEqual({
      points: [[6, 45, 1000], [6.1, 45, 1010], [6.2, 45, 1020]],
      distanceM: 300,
      elevationGainM: 20,
      elevationLossM: 10,
      pace: [...a.pace, ...b.pace],
    })
  })

  it('keeps both ends where they do not quite meet', () => {
    expect(joinLegs([leg([[6, 45, 1], [6.1, 45, 1]], 1), leg([[6.1001, 45, 1], [6.2, 45, 1]], 1)]).points).toHaveLength(4)
  })
})

it('straightLeg goes straight, over unknown ground', () => {
  const l = straightLeg({ id: 1, lon: 6, lat: 45, straight: false }, { id: 2, lon: 6, lat: 45.01, straight: true })
  expect(l.distanceM).toBeCloseTo(1112, 0)
  expect(l.points).toEqual([[6, 45, null], [6, 45.01, null]])
})
