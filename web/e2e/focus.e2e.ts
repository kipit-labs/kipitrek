import type { Page } from '@playwright/test'

import { expect, importGPX, openNav, test } from './fixtures'

/** The focus and the tab say the page called name, seen from its top. */
async function arrived(page: Page, name: string, tab = name) {
  await expect(page.getByRole('heading', { level: 1, name, exact: true }).first()).toBeFocused()
  await expect(page).toHaveTitle(`${tab} · kipitrek`)
  const scrolled = () => [document.scrollingElement!, ...document.querySelectorAll('main')].some((e) => e.scrollTop > 0 || e.scrollLeft > 0)
  expect(await page.evaluate(scrolled), `${name} is scrolled`).toBe(false)
}

/** Opens a page from the sidebar. */
async function follow(page: Page, phone: boolean, name: string) {
  await openNav(page, phone)
  await page.getByRole('link', { name, exact: true }).click()
}

test('each page of the menu gets the focus on its heading and its name in the tab', async ({ page, account: _, phone }) => {
  await page.goto('/')
  await expect(page).toHaveTitle('Map · kipitrek')
  for (const name of ['Stats', 'Calendar', 'Record', 'Map']) {
    await follow(page, phone, name)
    await arrived(page, name)
  }
  await follow(page, phone, 'Plan')
  await arrived(page, 'Plan a route', 'Plan')
})

test('so do a hike, the page before it, and a part of the settings, in French too', async ({ page, account, phone }) => {
  // A hike is under another layout, and names itself once loaded; back is a new page too.
  const hike = await importGPX(page, 'track.gpx')
  await page.request.patch('/api/me', { data: { language: 'fr' } })
  await page.goto('/hikes')
  await expect(page).toHaveTitle('Randonnées · kipitrek')
  await page.getByRole('link', { name: hike.name }).filter({ visible: true }).first().click()
  await arrived(page, hike.name)
  await page.goBack()
  await arrived(page, 'Randonnées')

  // From the account's menu, on a phone inside the sidebar's sheet: both close first.
  if (phone) await page.locator('[data-sidebar=trigger]').click()
  await page.getByRole('button', { name: account.email }).click()
  await page.getByRole('menuitem', { name: 'Paramètres' }).click()
  await page.getByRole('menuitem', { name: 'Sécurité' }).click()
  await arrived(page, 'Sécurité', 'Paramètres')
})

test('signed out, a page keeps the focus on the field it asks for, and a public hike names itself', async ({ page, account, visitor }) => {
  const hike = await importGPX(page, 'track.gpx')
  await page.request.patch('/api/me', { data: { visibility: 'public' } })
  const anon = await visitor()
  await anon.goto(`/u/${account.id}`)
  await anon.getByRole('link', { name: hike.name }).filter({ visible: true }).first().click()
  await arrived(anon, hike.name)
  await anon.getByRole('link', { name: 'Create account' }).click()
  await expect(anon.getByLabel('Name')).toBeFocused()
  await expect(anon).toHaveTitle('kipitrek')
})

test.describe('recording', () => {
  test.use({ permissions: ['geolocation'], geolocation: { latitude: 45.9, longitude: 6.8 } })

  test('goes on while the focus follows the pages', async ({ page, context, account: _, phone }) => {
    await page.goto('/record')
    await page.getByRole('button', { name: 'Start recording' }).click()
    await context.setGeolocation({ latitude: 45.901, longitude: 6.8, accuracy: 5 })
    await expect(page.getByText('GPS ± 5 m')).toBeVisible()
    for (const name of ['Stats', 'Record']) {
      await openNav(page, phone)
      await page.getByRole('link', { name, exact: true }).click()
      await arrived(page, name)
    }
    await context.setGeolocation({ latitude: 45.902, longitude: 6.8, accuracy: 5 })
    await expect(page.getByText('111 m')).toBeVisible()
    await expect(page.getByRole('button', { name: 'Pause' })).toBeVisible()
  })
})
