import { expect, importGPX, PASSWORD, test } from './fixtures'

test('blocking someone hides you from each other until you unblock them', async ({ page, account, visitor }) => {
  const bo = await visitor()
  const signedUp = await bo.request.post('/api/auth/register', {
    data: { email: `e2e-${crypto.randomUUID()}@test.local`, name: 'Bo', password: PASSWORD },
  })
  const { id } = await signedUp.json()
  for (const [who, name] of [[page, 'Ana'], [bo, 'Bo']] as const) {
    expect((await who.request.patch('/api/me', { data: { name, visibility: 'public' } })).ok()).toBeTruthy()
  }
  expect((await bo.request.put(`/api/social/friends/${account.id}`)).ok()).toBeTruthy()
  expect((await page.request.put(`/api/social/friends/${id}`)).ok()).toBeTruthy()
  const mine = await importGPX(page, 'track.gpx')
  const his = await importGPX(bo, 'garmin_ext.gpx')
  expect((await bo.request.post(`/api/hikes/${mine.id}/comments`, { data: { body: 'What a view!' } })).ok()).toBeTruthy()

  // From his profile, once confirmed: his hikes go at once, and the friendship.
  await page.goto(`/u/${id}`)
  await expect(page.getByRole('link', { name: his.name }).first()).toBeVisible()
  await page.getByRole('button', { name: 'Actions for Bo' }).click()
  await page.getByRole('menuitem', { name: 'Block' }).click()
  await page.getByRole('alertdialog', { name: 'Block Bo?' }).getByRole('button', { name: 'Block' }).click()
  await expect(page.getByText('Bo is blocked')).toBeVisible()
  await expect(page.getByText('You blocked Bo.')).toBeVisible()
  await expect(page.getByRole('link', { name: his.name })).toHaveCount(0)
  await page.goto(`/hikes/${mine.id}#comments`)
  await expect(page.getByText('No comments yet.')).toBeVisible()
  await expect(page.getByText('What a view!')).toHaveCount(0)

  // Bo finds someone who isn't a friend and keeps to themselves, and isn't told.
  await bo.goto(`/u/${account.id}`)
  await expect(bo.getByText('Ana keeps their hikes to themselves.')).toBeVisible()
  await expect(bo.getByRole('button', { name: 'Add friend' })).toBeVisible()
  await bo.goto(`/hikes/${mine.id}`)
  await expect(bo.getByText('Hike not found')).toBeVisible()

  await page.goto('/friends')
  const blocked = page.getByRole('list', { name: 'Blocked people' })
  await expect(blocked.getByRole('paragraph')).toHaveText('Bo')
  await blocked.getByRole('button', { name: 'Unblock' }).click()
  await expect(page.getByText('Bo is unblocked')).toBeVisible()
  await expect(blocked).toHaveCount(0)
  await expect(page.getByText('No friends yet.')).toBeVisible()
  await bo.reload()
  await expect(bo.getByRole('heading', { name: mine.name }).first()).toBeVisible()

  await bo.request.delete('/api/me', { data: { password: PASSWORD } })
})
