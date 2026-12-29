import type { Page } from '@playwright/test'

import { connectedURL } from '../playwright.config'
import { expect, importGPX, openNav, test } from './fixtures'

/** Clicks the map at a place of its visible part, as fractions of the screen. */
async function clickMap(page: Page, x: number, y: number) {
  const { width, height } = page.viewportSize()!
  await page.mouse.click(width * x, height * y)
}

/** Clicks until point n is there: a loading map takes no click. */
async function firstClick(page: Page, n: number, x: number, y: number) {
  await expect(async () => {
    await clickMap(page, x, y)
    await expect(point(page, n)).toBeVisible({ timeout: 500 })
  }).toPass()
}

const point = (page: Page, n: number) => page.getByRole('button', { name: `Remove point ${n}`, exact: true })

test('draw a route along paths and save it as a planned hike', async ({ page, account: _, phone }) => {
  await importGPX(page, 'track.gpx') // the map opens where one hikes
  await page.goto('/')
  await openNav(page, phone)
  await page.getByRole('link', { name: 'Plan', exact: true }).click()
  await expect(page.getByText('Click the map where the route starts.')).toBeVisible()

  await firstClick(page, 1, 0.55, 0.2)
  await clickMap(page, 0.7, 0.3)
  await expect(point(page, 2)).toBeVisible()
  const stats = page.locator('dl')
  await expect(stats).toContainText('D+100 m')
  await clickMap(page, 0.55, 0.42)
  await expect(stats).toContainText('D+200 m')
  await expect(page.getByRole('img', { name: 'Elevation along the route' })).toBeVisible()

  // Straight on, whose climb nobody knows; then back.
  await page.getByRole('radio', { name: 'Straight' }).click()
  await clickMap(page, 0.75, 0.45)
  await expect(point(page, 4)).toBeVisible()
  await expect(stats).toContainText('D+200 m')
  await page.getByRole('button', { name: 'Undo' }).click()
  await expect(point(page, 4)).toBeHidden()

  // Moved, then the middle one removed: one way is left, from the first to the last.
  const from = (await point(page, 2).boundingBox())!
  await page.mouse.move(from.x + 10, from.y + 10)
  await page.mouse.down()
  await page.mouse.move(from.x + 40, from.y + 30, { steps: 5 })
  await page.mouse.up()
  await expect.poll(async () => Math.round((await point(page, 2).boundingBox())!.x - from.x)).toBeGreaterThan(20)
  await expect(page.getByRole('button', { name: /^Remove point/ })).toHaveCount(3)
  await expect(stats).toContainText('D+200 m')
  await point(page, 2).click()
  await expect(point(page, 3)).toBeHidden()
  await expect(stats).toContainText('D+100 m')

  await page.getByLabel('Name').fill('Tour <des> lacs')
  await page.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByRole('heading', { name: 'Tour <des> lacs' })).toBeVisible()
  await expect(page.getByText('Planned', { exact: true })).toBeVisible()
  await expect(page.locator('dl').first()).toContainText('+100 m')
})

test('the route being drawn is kept until it is saved, cleared or signed out from', async ({ page, account: _, phone }) => {
  await importGPX(page, 'track.gpx')
  await page.goto('/plan')
  await firstClick(page, 1, 0.55, 0.2)
  await clickMap(page, 0.7, 0.3)
  await expect(point(page, 2)).toBeVisible()

  // Another page, then a reload.
  await openNav(page, phone)
  await page.getByRole('link', { name: 'Hikes', exact: true }).click()
  await expect(page).toHaveURL(/\/hikes/)
  await page.goto('/plan')
  await expect(point(page, 2)).toBeVisible()
  await page.reload()
  await expect(point(page, 2)).toBeVisible()
  await expect(page.locator('dl')).toContainText('D+100 m')

  // Cleared by mistake, it comes back; a new point after a reload is one more, not one of those there.
  await page.getByRole('button', { name: 'Clear' }).click()
  await expect(page.getByText('Click the map where the route starts.')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Clear' })).toBeDisabled()
  await page.getByRole('button', { name: 'Undo' }).click()
  await firstClick(page, 3, 0.5, 0.35)
  await expect(page.getByRole('button', { name: /^Remove point/ })).toHaveCount(3)

  await expect(page.getByRole('button', { name: 'Save' })).toBeEnabled()
  await page.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByRole('heading', { name: 'Planned route' })).toBeVisible()
  await page.goto('/plan')
  await expect(page.getByText('Click the map where the route starts.')).toBeVisible()

  // Signed out, nothing is left for the next account on this browser.
  await firstClick(page, 1, 0.55, 0.2)
  expect(await page.evaluate(() => localStorage.getItem('plan'))).toContain('"lon"')
  await page.request.post('/api/auth/logout')
  await page.goto('/login')
  await expect.poll(() => page.evaluate(() => localStorage.getItem('plan'))).not.toContain('"lon"')
})

test('a way the router cannot find is said, and not saved', async ({ page, account: _ }) => {
  // The fake router (router.mjs) knows no path this far south.
  const south = '<gpx version="1.1" creator="e2e"><trk><name>South</name><trkseg><trkpt lat="43" lon="6"/><trkpt lat="43.02" lon="6.02"/></trkseg></trk></gpx>'
  const imported = await page.request.post('/api/hikes', {
    multipart: { files: { name: 'south.gpx', mimeType: 'application/gpx+xml', buffer: Buffer.from(south) } },
  })
  expect(imported.ok()).toBe(true)
  await page.goto('/plan')
  await expect(page.getByText('Click the map where the route starts.')).toBeVisible()
  // From a keyboard: the point goes at the centre of the map.
  const add = page.getByRole('button', { name: 'Add a point at the centre of the map' })
  await add.press('Enter')
  await expect(point(page, 1)).toBeVisible()
  await firstClick(page, 2, 0.6, 0.3)
  await expect(page.getByRole('alert').filter({ hasText: 'No path leads there.' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Save' })).toBeDisabled()
  await page.getByRole('button', { name: 'Try again' }).click()
  await expect(page.getByRole('alert').filter({ hasText: 'No path leads there.' })).toBeVisible()

  // Straight on, there is always a way.
  await page.getByRole('button', { name: 'Undo' }).click()
  await page.getByRole('radio', { name: 'Straight' }).click()
  await clickMap(page, 0.6, 0.3)
  await expect(page.getByRole('button', { name: 'Save' })).toBeEnabled()
})

test('no router, no planner', async ({ visitor }) => {
  const page = await visitor(connectedURL)
  expect((await (await page.request.get('/api/auth/state')).json()).planner).toBeUndefined()
  expect((await page.request.post('/api/routes/preview', { data: { from: [6, 45], to: [6, 45.01] } })).status()).toBe(401)
})
