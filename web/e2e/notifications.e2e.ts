import { PASSWORD, expect, importGPX, test } from './fixtures'

test('kudos and comments ring the bell until they are read', async ({ page, account: _, visitor }) => {
  const hike = await importGPX(page, 'track.gpx')
  await page.request.patch('/api/me', { data: { visibility: 'public' } })
  await page.clock.install()
  await page.goto('/hikes')
  await expect(page.getByRole('button', { name: 'Notifications', exact: true })).toBeVisible()

  const bo = await visitor()
  await bo.request.post('/api/auth/register', { data: { email: `e2e-${crypto.randomUUID()}@test.local`, password: PASSWORD, name: 'Bo' } })
  try {
    await bo.request.patch('/api/me', { data: { name: 'Bo' } })
    expect((await bo.request.put(`/api/hikes/${hike.id}/kudos`)).ok()).toBe(true)
    expect((await bo.request.post(`/api/hikes/${hike.id}/comments`, { data: { body: 'Nice one' } })).ok()).toBe(true)

    // The count comes by itself, within a minute.
    await page.clock.fastForward('01:01')
    const bell = page.getByRole('button', { name: /^Notifications/ })
    await expect(bell).toHaveAccessibleName('Notifications, 2 unread')

    // Opening one reads it.
    await bell.click()
    const panel = page.getByRole('dialog', { name: 'Notifications' })
    await expect(panel.getByRole('link', { name: /Bo gave kudos on Col de la Croix/ })).toBeVisible()
    await panel.getByRole('link', { name: /Bo commented on Col de la Croix/ }).click()
    await expect(page).toHaveURL(`/hikes/${hike.id}#comments`)
    await expect(page.getByText('Nice one')).toBeVisible()
    await expect(bell).toHaveAccessibleName('Notifications, 1 unread')

    await bell.click()
    await panel.getByRole('button', { name: 'Mark all as read' }).click()
    await expect(bell).toHaveAccessibleName('Notifications')
    await expect(panel.getByRole('link', { name: /Unread/ })).toHaveCount(0)

    // Taken back, it is gone.
    await bo.request.delete(`/api/hikes/${hike.id}/kudos`)
    await page.reload()
    await bell.click()
    await expect(panel.getByRole('link')).toHaveCount(1)
  } finally {
    await bo.request.delete('/api/me', { data: { password: PASSWORD } })
  }
})
