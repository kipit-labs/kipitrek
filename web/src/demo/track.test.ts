import { expect, test } from 'vitest'

import { routes } from './routes'
import { decode, gpx, type RouteId } from './track'

test.each(Object.keys(routes) as RouteId[])('%s is a walk in the Alps', (id) => {
  const way = decode(id)
  for (const { lat, lon, ele } of way) {
    expect(lat).toBeGreaterThan(45)
    expect(lat).toBeLessThan(46.4)
    expect(lon).toBeGreaterThan(5.6)
    expect(lon).toBeLessThan(7.2)
    expect(ele).toBeGreaterThan(200)
    expect(ele).toBeLessThan(4000)
  }
  const start = Date.UTC(2026, 6, 4, 6)
  const times = [...gpx(id, id, start).matchAll(/<time>(.*?)<\/time>/g)].map((m) => Date.parse(m[1]))
  expect(times[0]).toBe(start)
  expect(times.every((t, i) => !i || t > times[i - 1])).toBe(true)
  // Km an hour, the break included.
  const pace = way[way.length - 1].at / 1000 / ((times[times.length - 1] - start) / 3_600_000)
  expect(pace).toBeGreaterThan(1)
  expect(pace).toBeLessThan(5)
})

test('a planned route has no times', () => expect(gpx('vanoise', 'Vanoise')).not.toMatch(/<time>|hr>/))
