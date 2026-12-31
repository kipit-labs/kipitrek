import { expect, importGPX, navTo, openAccount, test } from './fixtures'

// Mobile first: no page scrolls sideways, at phone size above all.
test('every page fits the screen width', async ({ page, account: _ }) => {
  const hike = await importGPX(page, 'track.gpx')
  for (const path of ['/', '/hikes', `/hikes/${hike.id}`, '/plan', '/calendar', '/stats', '/feed', '/friends', '/settings', '/record']) {
    await page.goto(path)
    await page.waitForLoadState('networkidle')
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
    expect(overflow, `${path} scrolls sideways by ${overflow}px`).toBeLessThanOrEqual(0)
  }
})

test('what floats at the bottom of a page stays over the tab bar', async ({ page, account: _, phone }) => {
  test.skip(!phone, 'no tab bar')
  const hike = await importGPX(page, 'track.gpx')
  const bar = page.getByRole('navigation', { name: 'Main' })
  for (const [path, name] of [['/', '1 hike'], ['/record', 'Start recording'], ['/plan', 'Undo'], [`/hikes/${hike.id}`, 'Comment']]) {
    await page.goto(path)
    const button = page.getByRole('button', { name, exact: true })
    await expect(button).toBeVisible()
    const [b, n] = [(await button.boundingBox())!, (await bar.boundingBox())!]
    expect(b.y + b.height, `${name} on ${path}`).toBeLessThanOrEqual(n.y)
  }
})

test('the pages of the navigation lead to one another, and a hike back to its list', async ({ page, account, phone }) => {
  const hike = await importGPX(page, 'track.gpx')
  await page.goto('/')
  for (const name of ['Activity', 'Friends', 'Hikes']) {
    await navTo(page, phone, name)
    await expect(page.getByRole('heading', { level: 1, name, exact: true })).toBeFocused()
  }
  await page.getByRole('link', { name: hike.name }).filter({ visible: true }).first().click()
  await expect(page.getByRole('heading', { level: 1, name: hike.name })).toBeFocused()
  await page.getByRole('navigation', { name: 'breadcrumb' }).getByRole('link', { name: 'Hikes' }).filter({ visible: true }).click()
  await expect(page).toHaveURL(/\/hikes$/)
  await openAccount(page, phone, account.email)
  await expect(page.getByRole('heading', { level: 1, name: 'Account' })).toBeFocused()
})
