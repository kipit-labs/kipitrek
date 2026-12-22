import { expect, gpxFile, importGPX, openNav, test } from './fixtures'

test('import a GPX, open it, rename it and delete it', async ({ page, account: _, phone }) => {
  await openNav(page, phone)
  await page.getByRole('button', { name: 'Import hikes' }).click()
  const dialog = page.getByRole('dialog', { name: 'Import hikes' })
  await dialog.locator('input[type=file]').setInputFiles(gpxFile('track.gpx'))
  await dialog.getByRole('button', { name: 'Import 1' }).click()
  await expect(page.getByText('Imported 1 hike')).toBeVisible()

  await page.goto('/hikes')
  await page.getByRole('link', { name: 'Col de la Croix' }).first().click()
  await expect(page).toHaveURL(/\/hikes\/[0-9a-f-]{36}$/)
  await expect(page.getByRole('heading', { name: 'Col de la Croix' })).toBeVisible()

  await page.getByRole('button', { name: 'Rename hike' }).click()
  await page.getByLabel('Hike name').fill('Croix du Sud')
  await page.getByRole('button', { name: 'Save name' }).click()
  await expect(page.getByRole('heading', { name: 'Croix du Sud' })).toBeVisible()

  await page.getByRole('button', { name: 'Delete hike' }).click()
  const confirm = page.getByRole('alertdialog')
  await expect(confirm).toContainText('Delete this hike?')
  await confirm.getByRole('button', { name: 'Delete' }).click()
  await expect(page.getByText('Hike deleted')).toBeVisible()

  await page.goto('/hikes')
  await expect(page.getByText('No hikes yet.')).toBeVisible()
})

test('a file already imported is left out, unless wanted', async ({ page, account: _, phone }) => {
  await importGPX(page, 'track.gpx')
  await openNav(page, phone)
  await page.getByRole('button', { name: 'Import hikes' }).click()
  const dialog = page.getByRole('dialog')
  await dialog.locator('input[type=file]').setInputFiles([gpxFile('track.gpx'), gpxFile('garmin_ext.gpx')])
  await dialog.getByRole('button', { name: 'Import 2' }).click()
  await expect(page.getByText('Imported 1 hike')).toBeVisible()
  await expect(dialog.getByRole('heading', { name: 'Already imported' })).toBeVisible()
  await expect(dialog.getByRole('link', { name: 'Col de la Croix' })).toBeVisible()
  await dialog.getByRole('button', { name: 'Import anyway' }).click()
  await expect(dialog.getByRole('heading', { name: 'Already imported' })).toBeHidden()
  await page.goto('/hikes')
  await expect(page.getByRole('link', { name: 'Col de la Croix' })).toHaveCount(2)

  await openNav(page, phone)
  await page.getByRole('button', { name: 'Import hikes' }).click()
  await dialog.locator('input[type=file]').setInputFiles(gpxFile('track.gpx'))
  await dialog.getByRole('button', { name: 'Import 1' }).click()
  await dialog.getByRole('link', { name: 'Col de la Croix' }).click()
  await expect(page.getByRole('heading', { name: 'Col de la Croix' })).toBeVisible()
  await expect(dialog).toBeHidden()
})

test('the FIT file of a watch is imported with its sensor data', async ({ page, account: _, phone }) => {
  await openNav(page, phone)
  await page.getByRole('button', { name: 'Import hikes' }).click()
  const dialog = page.getByRole('dialog', { name: 'Import hikes' })
  await dialog.locator('input[type=file]').setInputFiles(gpxFile('watch.fit'))
  await dialog.getByRole('button', { name: 'Import 1' }).click()
  await expect(page.getByText('Imported 1 hike')).toBeVisible()

  await page.goto('/hikes')
  await page.getByRole('link', { name: 'Hiking 2026-05-02' }).first().click()
  await expect(page.getByRole('heading', { name: 'Hiking 2026-05-02' })).toBeVisible()
  await expect(page.getByText('Heart rate').first()).toBeVisible()
})

test('a planned route is marked as planned', async ({ page, account: _, phone }) => {
  await openNav(page, phone)
  await page.getByRole('button', { name: 'Import hikes' }).click()
  const dialog = page.getByRole('dialog', { name: 'Import hikes' })
  await dialog.locator('input[type=file]').setInputFiles(gpxFile('route.gpx'))
  await dialog.getByText('Routes I plan to do').click()
  await dialog.getByRole('button', { name: 'Import 1' }).click()
  await expect(page.getByText('Imported 1 planned hike')).toBeVisible()
})

test('a planned hike is marked as done', async ({ page, account: _ }) => {
  const planned = await importGPX(page, 'route.gpx', true)
  await page.goto(`/hikes/${planned.id}`)
  await page.getByRole('button', { name: 'Mark as done' }).click()
  await page.getByRole('dialog', { name: 'Mark as done' }).getByRole('button', { name: 'Mark as done' }).click()
  await expect(page.getByText('Marked as done')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Mark as done' })).toBeHidden()
})

test('an invalid file is reported, not imported', async ({ page, account: _, phone }) => {
  await openNav(page, phone)
  await page.getByRole('button', { name: 'Import hikes' }).click()
  const dialog = page.getByRole('dialog', { name: 'Import hikes' })
  await dialog.locator('input[type=file]').setInputFiles(gpxFile('invalid.gpx'))
  await dialog.getByRole('button', { name: 'Import 1' }).click()
  await expect(page.getByText(/not a valid GPX/i)).toBeVisible()
  await page.goto('/hikes')
  await expect(page.getByText('No hikes yet.')).toBeVisible()
})

test('the hike page shows its stats', async ({ page, account: _ }) => {
  const hike = await importGPX(page, 'track.gpx')
  await page.goto(`/hikes/${hike.id}`)
  await expect(page.getByRole('heading', { name: 'Col de la Croix' })).toBeVisible()
  await expect(page.getByText('Distance').first()).toBeVisible()
  await expect(page.getByText('2.0 km').first()).toBeVisible()
})

test('a long comment thread scrolls in its panel, the comment box stays in view', async ({ page, account: _ }) => {
  const hike = await importGPX(page, 'track.gpx')
  for (let i = 1; i <= 15; i++) {
    const posted = await page.request.post(`/api/hikes/${hike.id}/comments`, { data: { body: `Comment ${i}\nwith a second line` } })
    expect(posted.ok()).toBeTruthy()
  }
  await page.goto(`/hikes/${hike.id}`)
  await page.getByRole('button', { name: 'Comments · 15' }).click()
  const panel = page.getByRole('region', { name: 'Comments' })
  const box = panel.getByLabel('Add a comment')
  await box.fill('The newest one')
  await box.press('Enter')

  const thread = panel.getByRole('list', { name: 'Comments' })
  await expect(thread.getByText('The newest one')).toBeInViewport()
  await expect(box).toBeInViewport()
  await expect(box).toHaveValue('')
  // The thread scrolled inside the panel instead of growing past the screen.
  await expect(thread.getByText('Comment 1', { exact: true })).not.toBeInViewport()
})
