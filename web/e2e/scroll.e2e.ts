import type { Page } from '@playwright/test'

import { expect, test } from './fixtures'

const top = (page: Page) => page.locator('[data-page-scroll]').evaluate((e) => Math.round(e.scrollTop))

/** Scrolls the page down to y, once it is long enough. */
async function scrollTo(page: Page, y: number) {
  await expect
    .poll(() => page.locator('[data-page-scroll]').evaluate((e, to) => ((e.scrollTop = to), Math.round(e.scrollTop)), y))
    .toBe(y)
}

/** Imports n hikes along the same route, a day apart. */
async function importMany(page: Page, n: number) {
  const point = (day: Date, i: number) =>
    `<trkpt lat="${45.9 + i * 0.001}" lon="6.8"><ele>${1000 + i * 10}</ele><time>${new Date(day.getTime() + i * 60_000).toISOString()}</time></trkpt>`
  const files = Array.from({ length: n }, (_, i) => {
    const day = new Date(Date.UTC(2026, 0, 1 + i, 8))
    const gpx = `<gpx version="1.1" creator="e2e"><trk><name>Hike ${i + 1}</name><trkseg>${Array.from({ length: 20 }, (_, p) => point(day, p)).join('')}</trkseg></trk></gpx>`
    return new File([gpx], `${i + 1}.gpx`, { type: 'application/gpx+xml' })
  })
  const form = new FormData()
  for (const f of files) form.append('files', f)
  const res = await page.request.post('/api/hikes', { multipart: form })
  expect(res.ok()).toBe(true)
}

test('a page opens at its top, and back or forward where it was left', async ({ page, account: _ }) => {
  await importMany(page, 40)
  await page.goto('/hikes')
  await scrollTo(page, 500)
  const link = page.getByRole('link', { name: /^Hike \d+$/ }).filter({ visible: true }).nth(20)
  await link.scrollIntoViewIfNeeded()
  const left = await top(page)
  expect(left).toBeGreaterThan(300)
  await link.click()
  await expect(page).toHaveURL(/\/hikes\/.+/)
  const first = page.url()
  await expect.poll(() => top(page)).toBe(0)

  // Another hike along the same route: the same page, so the same scrolling element.
  await scrollTo(page, 400)
  const other = page.locator('section', { hasText: "You've done this route" }).getByRole('link').first()
  await other.scrollIntoViewIfNeeded()
  const onHike = await top(page)
  await other.click()
  await expect(page).not.toHaveURL(first)
  await expect.poll(() => top(page)).toBe(0)

  await page.goBack()
  await expect(page).toHaveURL(first)
  await expect.poll(() => top(page)).toBe(onHike)
  await page.goBack()
  await expect(page).toHaveURL(/\/hikes$/)
  await expect.poll(() => top(page)).toBe(left)
  await page.goForward()
  await expect(page).toHaveURL(first)
  await expect.poll(() => top(page)).toBe(onHike)
})

test('another month of the calendar comes without moving the page', async ({ page, account: _ }) => {
  await page.setViewportSize({ width: 390, height: 664 }) // a phone's calendar is the one that scrolls
  await importMany(page, 40)
  await page.goto('/calendar?month=2026-01')
  await expect(page.getByRole('link', { name: 'Hike 5' }).filter({ visible: true }).first()).toBeVisible()
  await scrollTo(page, 40)
  await page.getByRole('button', { name: 'Next month' }).click()
  await expect(page).toHaveURL(/month=2026-02/)
  await expect(page.getByRole('link', { name: 'Hike 40' }).filter({ visible: true }).first()).toBeVisible()
  expect(await top(page)).toBe(40)
})
