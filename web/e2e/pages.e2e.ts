import type { Locator, Page } from '@playwright/test'
import postgres from 'postgres'

import { databaseURL } from '../playwright.config'
import { test as base, expect, importGPX, navTo, PASSWORD } from './fixtures'
import { totp } from './totp'

// Every page and every tab, opened once with data in it. The app has no error boundary: a component that throws
// while rendering blanks the page and reports an uncaught error, which fails only a test that opens that page. The
// journeys test what pages do; this, that they all open.

/** Waits for the page's data to arrive, then checks the page is still there: a render error empties it. */
async function renders(page: Page, where: Locator) {
  await expect(where).toBeVisible()
  await page.waitForLoadState('networkidle')
  await expect(where).toBeVisible()
}

const h1 = (page: Page, name: string) => page.getByRole('heading', { name, level: 1, exact: true })

/** Picks every option of a segmented control in turn: each one renders the page another way. */
async function everyOption(page: Page, name: string, where: Locator) {
  const group = page.getByRole('radiogroup', { name })
  const options = group.getByRole('radio')
  await expect(options.first()).toBeVisible()
  for (const name of await options.allInnerTexts()) {
    const option = group.getByRole('radio', { name, exact: true })
    if (await option.isDisabled()) continue
    await option.click()
    await expect(option).toBeChecked()
    await expect(where).toBeVisible()
  }
}

const test = base.extend<{ friend: { page: Page; id: string }; admin: void }>({
  /** A second account, signed up through the API in its own browser and friends with account. Deleted after. */
  friend: async ({ page, account, visitor }, use) => {
    const friend = await visitor()
    const email = `e2e-${crypto.randomUUID()}@test.local`
    // Without email, sign-up signs in at once.
    const signedUp = await friend.request.post('/api/auth/register', { data: { email, name: '', password: PASSWORD } })
    expect(signedUp.ok()).toBeTruthy()
    const { id } = await signedUp.json()
    expect((await friend.request.put(`/api/social/friends/${account.id}`)).ok()).toBeTruthy()
    expect((await page.request.put(`/api/social/friends/${id}`)).ok()).toBeTruthy()

    await use({ page: friend, id })

    await friend.request.delete('/api/me', { data: { password: PASSWORD } })
  },
  /**
   * Makes account an admin named Trail Admin, straight in the database (only an admin can make one), with the
   * authenticator app admin pages need: adding it passes it for the session.
   */
  admin: async ({ account, page }, use) => {
    const sql = postgres(databaseURL)
    await sql`INSERT INTO user_groups (user_id, name) VALUES (${account.id}, 'admin')`
    expect((await page.request.patch('/api/me', { data: { name: 'Trail Admin' } })).ok()).toBeTruthy()
    const setup = await page.request.post('/api/me/totp', { data: { password: PASSWORD } })
    expect(setup.ok()).toBeTruthy()
    const { secret } = await setup.json()
    const on = await page.request.put('/api/me/totp', { data: { code: totp(secret) } })
    expect(on.ok()).toBeTruthy()
    // Turning on the first second factor passes it for this session: nothing denies the admin pages.
    const { adminAccess } = await (await page.request.get('/api/auth/state')).json()
    expect(adminAccess).toBeUndefined()

    await use()

    // A plain account again, which the account fixture signs in to with its password and deletes.
    await page.request.delete('/api/me/totp', { data: { password: PASSWORD } })
    await sql`DELETE FROM user_groups WHERE user_id = ${account.id} AND name = 'admin'`
    await sql.end()
  },
})

test('every list of your hikes opens, with hikes in it', async ({ page, account }) => {
  const hike = await importGPX(page, 'track.gpx')
  await importGPX(page, 'no_time_no_ele.gpx')

  await page.goto('/')
  await renders(page, page.getByRole('region', { name: 'Map' }))
  await page.goto('/hikes')
  await renders(page, page.getByRole('link', { name: hike.name }).first())
  // July 2026, the month of track.gpx.
  await page.goto('/calendar?month=2026-07')
  await renders(page, page.getByRole('link', { name: hike.name }))
  await page.goto(`/u/${account.id}`)
  await renders(page, page.getByRole('link', { name: hike.name }).first())

  await page.goto('/stats')
  await renders(page, page.getByRole('heading', { name: 'By year' }))
  await everyOption(page, 'Metric', page.getByRole('heading', { name: 'By year' }))
  await page.getByRole('combobox', { name: 'Period' }).click()
  await page.getByRole('option', { name: '2026' }).click()
  await renders(page, page.getByRole('heading', { name: 'By month in 2026' }))
})

test('every view of a hike opens, planned and recording too', async ({ page, account: _ }) => {
  const hike = await importGPX(page, 'track.gpx')
  const undated = await importGPX(page, 'no_time_no_ele.gpx')
  const planned = await importGPX(page, 'route.gpx', true)

  await page.goto(`/hikes/${hike.id}`)
  await renders(page, h1(page, hike.name))
  await everyOption(page, 'X axis', h1(page, hike.name))
  await everyOption(page, 'Speed unit', h1(page, hike.name))
  // No time and no elevation: nothing to chart.
  await page.goto(`/hikes/${undated.id}`)
  await renders(page, page.getByText('This hike has no elevation, time or sensor data to chart.'))

  await page.goto('/record')
  await renders(page, page.getByRole('button', { name: 'Start recording' }))
  await page.goto('/plan')
  await renders(page, page.getByText('Click the map where the route starts.'))
  await page.goto(`/hikes/${planned.id}`)
  await renders(page, h1(page, planned.name))
  await page.getByRole('button', { name: 'Mark as done' }).click()
  await expect(page.getByRole('dialog', { name: 'Mark as done' })).toBeVisible()
  await page.keyboard.press('Escape')
  await page.getByRole('button', { name: 'Follow on the trail' }).click()
  await expect(page).toHaveURL(/\/record$/)
  await renders(page, page.getByText(`Following ${planned.name}`))
})

test('the account opens, from the addresses its parts had too', async ({ page, account: _ }) => {
  for (const path of ['/settings', '/settings/security', '/settings/preferences', '/settings/account']) {
    await page.goto(path)
    await renders(page, h1(page, 'Account'))
    await expect(page).toHaveURL(/\/settings$/)
  }
  for (const name of ['Profile', 'Signing in', "Where you're signed in", 'Connected AI agents', 'Your data'])
    await expect(page.getByRole('heading', { name, exact: true })).toBeVisible()
})

test('every page about a friend opens, with their hikes in it', async ({ page, account: _, friend }) => {
  const hike = await importGPX(friend.page, 'track.gpx')
  const shared = await friend.page.request.patch('/api/me', { data: { name: 'Trail Friend', visibility: 'friends' } })
  expect(shared.ok()).toBeTruthy()

  await page.goto('/feed')
  await renders(page, page.getByRole('link', { name: hike.name }).first())
  await page.goto('/friends')
  await renders(page, page.getByRole('link', { name: 'Trail Friend' }).first())
  await page.goto(`/u/${friend.id}`)
  await renders(page, page.getByRole('link', { name: hike.name }).first())
  await expect(page.getByText(/^Hiking since /)).toBeVisible()
  await page.goto(`/hikes/${hike.id}`)
  await renders(page, h1(page, hike.name))
})

test('every shared and signed-out page opens', async ({ page, account, visitor }) => {
  const hike = await importGPX(page, 'track.gpx')
  expect((await page.request.patch('/api/me', { data: { visibility: 'public' } })).ok()).toBeTruthy()
  const anon = await visitor()

  await anon.goto(`/u/${account.id}`)
  await renders(anon, anon.getByRole('link', { name: hike.name }).first())
  await anon.goto(`/hikes/${hike.id}`)
  await renders(anon, h1(anon, hike.name))

  for (const [path, text] of [
    ['/login', 'Welcome back to kipitrek.'],
    ['/register', 'Create your account'],
    // No mail server: an admin hands out the link.
    ['/forgot-password', 'This server sends no email: ask an admin for a link to choose a new password.'],
    ['/reset-password#token=nope', 'Choose a new password'],
    ['/verify-email#token=nope', 'Confirm your email'],
    ['/confirm-email#token=nope', 'Welcome back to kipitrek.'], // it signs in first
    ['/invite#token=nope', "This invite doesn't work"],
    ['/link-account', 'Sign in again'], // nothing to link: oidc.e2e.ts opens it with an account to link
  ]) {
    await anon.goto(path)
    await renders(anon, anon.getByText(text, { exact: true }).first())
  }
})

test('every admin page opens', async ({ page, account, admin: _, phone }) => {
  await page.goto('/admin')
  await renders(page, h1(page, 'People'))
  // The shared database may hold many people: this one, found by email.
  await page.getByRole('searchbox', { name: 'Search by name or email' }).fill(account.email)
  await page.getByRole('button', { name: 'Trail Admin', exact: true }).click()
  await renders(page, page.getByRole('dialog', { name: 'Trail Admin' }))
  await page.keyboard.press('Escape')
  await page.getByRole('button', { name: 'Invite someone' }).click()
  await renders(page, page.getByRole('dialog', { name: 'Invite someone' }))
  await page.keyboard.press('Escape')
  await page.goto('/admin/invites') // a page of its own before
  await renders(page, h1(page, 'People'))
  await expect(page).toHaveURL(/\/admin$/)

  // The audit log, from the navigation and from someone's sheet: their events alone.
  await navTo(page, phone, 'Audit log')
  await renders(page, h1(page, 'Audit log'))
  await expect(page).toHaveTitle('Audit log')
  // A table on a wide screen, a list on a phone: the other one is hidden.
  await expect(page.getByText('Authenticator app added').filter({ visible: true }).first()).toBeVisible()
  await page.goto('/admin')
  await page.getByRole('searchbox', { name: 'Search by name or email' }).fill(account.email)
  await page.getByRole('button', { name: 'Trail Admin', exact: true }).click()
  await page.getByRole('dialog', { name: 'Trail Admin' }).getByRole('link', { name: /audit log/i }).click()
  await expect(page).toHaveURL(`/admin/audit?${new URLSearchParams({ email: account.email })}`)
  await renders(page, page.getByText('Signed up').filter({ visible: true }).first())
})

test('an admin signs a member out everywhere, then deletes their account', async ({ page, admin: _, visitor }) => {
  const member = await visitor()
  const email = `e2e-${crypto.randomUUID()}@test.local`
  const name = `Member ${email.slice(4, 12)}`
  expect((await member.request.post('/api/auth/register', { data: { email, name, password: PASSWORD } })).ok()).toBeTruthy()

  await page.goto('/admin')
  await page.getByRole('searchbox', { name: 'Search by name or email' }).fill(email)
  await page.getByRole('button', { name: `Actions for ${name}` }).click()
  await page.getByRole('menuitem', { name: 'Signed-in devices' }).click()
  const devices = page.getByRole('dialog', { name: `Where ${name} is signed in` })
  await expect(devices.getByRole('list', { name: `Where ${name} is signed in` }).getByRole('listitem')).toHaveCount(1)
  await devices.getByRole('button', { name: 'Sign out everywhere' }).click()
  await expect(page.getByText(`${name} is signed out everywhere.`)).toBeVisible()
  expect((await member.request.get('/api/me')).status()).toBe(401)
  await devices.getByRole('button', { name: 'Close' }).first().click()

  await page.getByRole('button', { name: `Actions for ${name}` }).click()
  await page.getByRole('menuitem', { name: 'Delete account' }).click()
  await page.getByRole('dialog', { name: `Delete ${name}'s account?` }).getByRole('button', { name: 'Delete account' }).click()
  await expect(page.getByText(`${name}'s account is deleted.`)).toBeVisible()
  const login = await member.request.post('/api/auth/login', { data: { email, password: PASSWORD } })
  expect([login.status(), (await login.json()).code]).toEqual([401, 'invalid_credentials'])
})
