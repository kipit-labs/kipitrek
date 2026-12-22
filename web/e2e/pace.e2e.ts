import type { Page } from '@playwright/test'

import { expect, test } from './fixtures'

type Leg = { meters: number; gradient: number; speedKmh: number }

/** A track going north over legs, a fix every 10 m; with times, at their speeds. */
function gpx(name: string, legs: Leg[], timed: boolean): string {
  let [lat, ele, ms] = [45, 1000, Date.UTC(2026, 5, 1, 8)]
  const points: string[] = []
  const fix = () =>
    points.push(`<trkpt lat="${lat.toFixed(7)}" lon="6"><ele>${ele.toFixed(2)}</ele>${timed ? `<time>${new Date(ms).toISOString()}</time>` : ''}</trkpt>`)
  fix()
  for (const { meters, gradient, speedKmh } of legs) {
    for (let d = 0; d < meters; d += 10) {
      lat += 10 / 111195
      ele += gradient / 10
      ms += (10 / (speedKmh / 3.6)) * 1000
      fix()
    }
  }
  return `<?xml version="1.0"?><gpx version="1.1" creator="e2e" xmlns="http://www.topografix.com/GPX/1/1"><trk><name>${name}</name><trkseg>${points.join('')}</trkseg></trk></gpx>`
}

async function upload(page: Page, body: string, planned: boolean) {
  const res = await page.request.post(`/api/hikes?planned=${planned}`, {
    multipart: { files: { name: 'hike.gpx', mimeType: 'application/gpx+xml', buffer: Buffer.from(body) } },
  })
  return (await res.json()).results[0].hike.id as string
}

test('planned routes take as long as you walk', async ({ page, account: _ }) => {
  // 5 km flat and 5 km at 20 %: an average hiker needs about an hour, then two.
  const route = [
    { meters: 5000, gradient: 0, speedKmh: 0 },
    { meters: 5000, gradient: 20, speedKmh: 0 },
  ]
  const planned = await upload(page, gpx('Planned', route, false), true)
  const duration = page.locator('dl > div').filter({ hasText: 'Est. duration' })
  await page.goto(`/hikes/${planned}`)
  await expect(duration).toContainText('Based on an average hiker')
  await expect(duration).toContainText(/~(2h5|3h0)\d/)

  await page.goto('/stats')
  await expect(page.getByText('Import some hikes to see your stats.')).toBeVisible()

  // Half as fast as that, day after day.
  const legs = [
    { meters: 20_000, gradient: 0, speedKmh: 2.5 },
    { meters: 10_000, gradient: 20, speedKmh: 1.25 },
    { meters: 10_000, gradient: -20, speedKmh: 1.8 },
  ]
  await upload(page, gpx('Slow', legs, true), false)
  await page.goto(`/hikes/${planned}`)
  await expect(duration).toContainText('Based on your pace')
  await expect(duration).toContainText(/~(5h5|6h0)\d/)

  await page.goto('/stats')
  const card = page.locator('section').filter({ has: page.getByRole('heading', { name: 'Pace by slope' }) })
  await expect(card.getByText(/You climb 2[4-6]0 m an hour on slopes around \+20 %/)).toBeVisible()
  await card.getByText('Show as table').click()
  await expect(card.getByRole('row', { name: /^\+20 % 1\.3 km\/h 2\.5 km\/h$/ })).toBeVisible()
  await card.getByRole('radio', { name: 'Vertical speed' }).click()
  await expect(card.getByRole('row', { name: /^\+20 % 2[4-6]\d m\/h 50\d m\/h$/ })).toBeVisible()
})
