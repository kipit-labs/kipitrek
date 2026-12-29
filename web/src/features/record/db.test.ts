import { describe, expect, it } from 'vitest'

import { latest, split, startsOf, type Recording } from './db'
import type { Segments } from './track'

const fix = (t: number) => ({ lat: 45, lon: 6, ele: null, t })
const recording = (startedAt: number, points: number): Recording => ({
  startedAt,
  status: 'recording',
  plannedId: null,
  segments: [Array.from({ length: points }, (_, i) => fix(i))],
})

describe('split', () => {
  it.each<[string, Segments]>([
    ['one stretch', [[fix(1), fix(2)]]],
    ['a pause', [[fix(1), fix(2)], [fix(3)]]],
    ['a pause just ended, no point since', [[fix(1), fix(2)], []]],
    ['two pauses with no point between', [[fix(1)], [], [fix(2)]]],
    ['nothing yet', [[]]],
  ])('gives back %s', (_, segments) => {
    expect(split(segments.flat(), startsOf(segments))).toEqual(segments)
  })
})

describe('latest', () => {
  const short = recording(1000, 2)
  const long = recording(1000, 3)
  const next = recording(2000, 1)
  it('takes the only one', () => {
    expect(latest(null, null)).toBeNull()
    expect(latest(short, null)).toBe(short)
    expect(latest(null, short)).toBe(short)
  })
  it('takes the copy of a hike that has the most points', () => {
    expect(latest(short, long)).toBe(long)
    expect(latest(long, short)).toBe(long)
  })
  it('takes the last hike started, even shorter', () => {
    expect(latest(long, next)).toBe(next)
    expect(latest(next, long)).toBe(next)
  })
})
