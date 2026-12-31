import type { Locator, Page } from '@playwright/test'

import { expect, gpxFile, importGPX, openNav, test } from './fixtures'

// A toast lasts a few seconds: it must not sit on the controls the user reaches for next, the header's actions
// above all (on a phone, the top of the screen) nor what floats at the bottom of the page.

const toast = (page: Page, text: string) =>
  page.getByRole('region', { name: /Notifications/ }).getByRole('listitem').filter({ hasText: text })

async function expectClear(shown: Locator, controls: Locator[]) {
  await expect(shown).toBeVisible()
  // It slides in: measure it once it stays put between two looks.
  let last = ''
  await expect
    .poll(async () => {
      const box = JSON.stringify(await shown.boundingBox())
      const settled = box === last
      last = box
      return settled
    })
    .toBe(true)
  const t = JSON.parse(last) as { x: number; y: number; width: number; height: number }
  for (const control of controls) {
    const c = (await control.boundingBox())!
    const overlaps = t.x < c.x + c.width && c.x < t.x + t.width && t.y < c.y + c.height && c.y < t.y + t.height
    expect(overlaps, `the toast covers ${control}`).toBe(false)
  }
}

test('a toast on the map leaves the hike list clear', async ({ page, account: _, phone }) => {
  await openNav(page, phone)
  await page.getByRole('button', { name: 'Import hikes' }).click()
  const dialog = page.getByRole('dialog', { name: 'Import hikes' })
  await dialog.locator('input[type=file]').setInputFiles(gpxFile('track.gpx'))
  await dialog.getByRole('button', { name: 'Import 1' }).click()
  await expect(dialog).toBeHidden()
  if (phone) await page.keyboard.press('Escape') // back to the map, out of More

  // Folded into a button on a phone, open beside the map on a desktop.
  const list = page.getByRole('button', { name: '1 hike' }).or(page.getByRole('region', { name: 'Hikes' }))
  await expect(list).toBeVisible()
  await expectClear(toast(page, 'Imported 1 hike'), [list, phone ? page.getByRole('navigation', { name: 'Main' }) : page.getByRole('button', { name: 'Toggle sidebar' })])
})

test('a toast on a hike leaves its header actions and the comments button clear', async ({ page, account: _ }) => {
  const planned = await importGPX(page, 'route.gpx', true)
  await page.goto(`/hikes/${planned.id}`)
  const actions = [page.getByRole('link', { name: 'Download GPX' }), page.getByRole('button', { name: 'Delete hike' })]
  const comment = page.getByRole('button', { name: 'Comment' })
  await expect(comment).toBeVisible()

  await page.getByRole('button', { name: 'Mark as done' }).click()
  await page.getByRole('dialog', { name: 'Mark as done' }).getByRole('button', { name: 'Mark as done' }).click()

  await expectClear(toast(page, 'Marked as done'), [...actions, comment])
})

test.describe('recording', () => {
  // The service worker would keep the save from page.route in WebKit.
  test.use({ permissions: ['geolocation'], geolocation: { latitude: 45.9, longitude: 6.8 }, serviceWorkers: 'block' })

  test('a failed save leaves the recording controls clear', async ({ page, context, account: _ }) => {
    await page.goto('/record')
    await page.getByRole('button', { name: 'Start recording' }).click()
    // Two fixes, 111 m apart: something to save. The accuracy tells when the first one is in.
    await context.setGeolocation({ latitude: 45.901, longitude: 6.8, accuracy: 5 })
    await expect(page.getByText('GPS ± 5 m')).toBeVisible()
    await context.setGeolocation({ latitude: 45.902, longitude: 6.8 })
    await expect(page.getByText('111 m')).toBeVisible()
    await page.getByRole('button', { name: 'Pause' }).click()
    const save = page.getByRole('button', { name: 'Save hike' })
    await expect(save).toBeEnabled()

    // A file the server could not import (forced: a recording is never left out as a duplicate). Offline, the save
    // would only wait for the network.
    await page.route('**/api/hikes?*force=true', (route) =>
      route.request().method() === 'POST'
        ? route.fulfill({ json: { results: [{ filename: 'recording.gpx' }] } })
        : route.fallback(),
    )
    await save.click()

    await expectClear(toast(page, "Couldn't save the hike"), [
      save,
      page.getByRole('button', { name: 'Resume' }),
      page.getByRole('button', { name: 'Discard' }),
    ])
  })
})
