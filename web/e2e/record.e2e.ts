import type { BrowserContext, Page } from '@playwright/test'

import { expect, test } from './fixtures'

test.use({ permissions: ['geolocation'], geolocation: { latitude: 45.9, longitude: 6.8 } })

const distance = (page: Page, text: string) => expect(page.getByRole('definition').filter({ hasText: text })).toBeVisible()

/** Moves to 45.9 + lat thousandths of a degree: 111 m each. The accuracy, shown, tells when the fix is in. */
async function walk(page: Page, context: BrowserContext, thousandths: number) {
  const accuracy = 5 + (thousandths % 40)
  await context.setGeolocation({ latitude: 45.9 + thousandths / 1000, longitude: 6.8, accuracy })
  await expect(page.getByText(`GPS ± ${accuracy} m`)).toBeVisible()
}

/** Leaves no room in localStorage, as a track of some hours does. */
const fillLocalStorage = (page: Page) =>
  page.evaluate(() => {
    let kept = ''
    for (let size = 4 << 20; size >= 1; size /= 2) {
      try {
        localStorage.setItem('filler', kept + 'x'.repeat(size))
        kept += 'x'.repeat(size)
      } catch {
        // Too much: half of it may fit.
      }
    }
  })

test('a hike too long for localStorage is still there after a reload', async ({ page, context, account: _ }) => {
  await page.goto('/record')
  await page.getByRole('button', { name: 'Start recording' }).click()
  await walk(page, context, 1)
  await fillLocalStorage(page)
  await walk(page, context, 2)
  await walk(page, context, 3)
  await distance(page, '222 m')
  await page.reload()
  await distance(page, '222 m')
  await expect(page.getByRole('button', { name: 'Pause' })).toBeVisible()
})
