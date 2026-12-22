import type { Route } from '@playwright/test'

import { expect, test } from './fixtures'

// The service worker would answer the requests page.route holds.
test.use({ serviceWorkers: 'block' })

test('page.goto leaves a map only once its workers have their modules', async ({ page, account: _ }) => {
  const cut: string[] = []
  page.on('requestfailed', (r) => r.url().endsWith('.mjs') && cut.push(r.url()))
  await page.goto('/settings') // no map: nothing to hold yet but what comes next
  const held: Route[] = []
  await page.route('**/maplibre-gl-shared.mjs', (route) => void held.push(route))
  await page.goto('/')
  await expect.poll(() => held.length).toBeGreaterThan(0)

  const left = page.goto('/record')
  await page.unroute('**/maplibre-gl-shared.mjs')
  await Promise.all(held.map((route) => route.continue().catch(() => {}))) // already cut, when goto didn't wait
  await left
  await expect(page.getByRole('button', { name: 'Start recording' })).toBeVisible()
  expect(cut).toEqual([])
})
