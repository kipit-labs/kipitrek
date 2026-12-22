import type { Page } from '@playwright/test'

import { expect, importGPX, test } from './fixtures'

async function setVisibility(page: Page, name: RegExp) {
  const saved = page.waitForResponse((r) => r.url().endsWith('/api/me') && r.request().method() === 'PATCH' && r.ok())
  await page.getByRole('radio', { name }).click()
  await saved
  await expect(page.getByRole('radio', { name })).toBeChecked()
}

test('profile visibility decides who sees a hike', async ({ page, account: _, visitor }) => {
  const hike = await importGPX(page, 'track.gpx')
  const anon = await visitor()

  await anon.goto(`/hikes/${hike.id}`)
  await expect(anon.getByText('Hike not found')).toBeVisible()

  await page.goto('/settings')
  await setVisibility(page, /Everyone/)
  await expect(page.getByText('Visibility updated')).toBeVisible()
  await anon.reload()
  await expect(anon.getByRole('heading', { name: 'Col de la Croix' })).toBeVisible()

  await setVisibility(page, /Only me/)
  await anon.reload()
  await expect(anon.getByText('Hike not found')).toBeVisible()
})

test('a hike can be kept to fewer people than the profile', async ({ page, account: _, visitor }) => {
  const hike = await importGPX(page, 'track.gpx')
  await page.request.patch('/api/me', { data: { visibility: 'public' } })
  const anon = await visitor()

  await page.goto(`/hikes/${hike.id}`)
  const picker = page.getByRole('combobox', { name: 'Who can see this hike' })
  await expect(picker).toHaveText('Like my profile (Everyone)')
  await picker.click()
  await page.getByRole('option', { name: 'Only me and tagged friends' }).click()
  await expect(page.getByText('Visibility updated')).toBeVisible()
  await page.reload()
  await expect(picker).toHaveText('Only me and tagged friends')
  await anon.goto(`/hikes/${hike.id}`)
  await expect(anon.getByText('Hike not found')).toBeVisible()

  await picker.click()
  await page.getByRole('option', { name: 'Like my profile (Everyone)' }).click()
  await expect(picker).toHaveText('Like my profile (Everyone)')
  await anon.reload()
  await expect(anon.getByRole('heading', { name: 'Col de la Croix' })).toBeVisible()
  await expect(anon.getByRole('combobox', { name: 'Who can see this hike' })).toBeHidden()
})
