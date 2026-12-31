import { expect, test } from 'vitest'

import { season } from './seed'

test.each([new Date(2027, 0, 1, 9), new Date(2027, 0, 1, 14), new Date(2027, 4, 2, 12), new Date(2026, 7, 31, 8), new Date(2028, 1, 29, 23)])('on %s, there are over a year of hikes, none ahead', (now) => {
  const walks = season(now)
  expect(walks.length).toBeGreaterThan(30)
  expect(walks.length).toBeLessThan(90)
  const starts = walks.map((w) => w.at)
  expect(starts).toEqual(starts.toSorted((a, b) => a - b))
  // Over by now, however long.
  expect(now.getTime() - starts[starts.length - 1]).toBeGreaterThan(3 * 3_600_000)
  expect(starts.filter((at) => now.getTime() - at < 40 * 86_400_000).length).toBeGreaterThanOrEqual(5)
})
