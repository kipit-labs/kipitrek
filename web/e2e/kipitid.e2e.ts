import type { Page } from '@playwright/test'

import { connectedURL, kipitidURL } from '../playwright.config'
import { test as base, expect } from './fixtures'

// The app connected to kipitid (e2e/oidc.mjs kipitid, a fake one): friends and profiles are kipitid's, and deleting
// an account leaves kipitrek only.

type Member = { page: Page; id: string; email: string }

const test = base.extend<{ member: (name: string) => Promise<Member> }>({
  /** Someone of kipitid's world, signed in to the connected app in their own browser; deleted at kipitid after. */
  member: async ({ visitor, request }, use) => {
    const subjects: string[] = []
    await use(async (name) => {
      const page = await visitor(connectedURL)
      const email = `e2e-${crypto.randomUUID()}@test.local`
      await page.goto('/login')
      await page.getByRole('link', { name: /^Continue with localhost:\d+$/ }).click()
      await page.getByLabel('Email').fill(email)
      await page.getByLabel('Name').fill(name)
      await page.getByRole('button', { name: 'Sign in' }).click()
      await expect(page.getByRole('region', { name: 'Map' })).toBeVisible()
      // Leaving the map before it loaded cuts off its worker's import, an error in WebKit.
      await page.waitForLoadState('networkidle')
      subjects.push(`sub-${email}`)
      const { id } = await (await page.request.get('/api/me')).json()
      return { page, id, email }
    })
    // kipitid answers once the app pulled the deletion: the user and their data are gone by then.
    for (const subject of subjects) {
      expect((await request.post(`${kipitidURL}/test/delete`, { data: { subject } })).ok()).toBeTruthy()
    }
  },
})

test('friends, profile and leaving kipitrek go through kipitid', async ({ member, request }) => {
  const ana = await member('Ana')
  const bo = await member('Bo')

  // Ana asks Bo by the link he shared; he sees it at once, and accepts.
  await ana.page.goto('/friends')
  await ana.page.getByLabel('Their profile link').fill(`${connectedURL}/u/${bo.id}`)
  await ana.page.getByRole('button', { name: 'Add friend' }).click()
  const sent = ana.page.getByRole('list', { name: 'Sent requests' })
  await expect(sent.getByRole('link', { name: 'Bo' })).toBeVisible()

  await bo.page.goto('/friends')
  const requests = bo.page.getByRole('list', { name: 'Friend requests' })
  await expect(requests.getByRole('link', { name: 'Ana' })).toBeVisible()
  await requests.getByRole('button', { name: 'Accept' }).click()
  await expect(bo.page.getByRole('list', { name: '1 friend' }).getByRole('link', { name: 'Ana' })).toBeVisible()
  await ana.page.reload()
  await expect(ana.page.getByRole('list', { name: '1 friend' }).getByRole('link', { name: 'Bo' })).toBeVisible()

  // Her profile is kipitid's: the account page shows it, to read alone, and links to its account page.
  const speaks = await request.post(`${kipitidURL}/test/profile`, { data: { subject: `sub-${ana.email}`, language: 'en' } })
  expect(speaks.ok()).toBeTruthy()
  await ana.page.goto('/settings')
  // For the profile, and again for the ways to sign in.
  const account = ana.page.getByRole('link', { name: /^Open your localhost:\d+ account$/ })
  await expect(account).toHaveCount(2)
  await expect(account.first()).toHaveAttribute('href', `${kipitidURL}/account?from=kipitrek`)
  await expect(ana.page.getByRole('main').getByText(ana.email)).toBeVisible()
  await expect(ana.page.getByRole('group', { name: 'Name' })).toContainText('Ana')
  await expect(ana.page.getByRole('group', { name: 'Language' })).toContainText('English')
  await expect(ana.page.getByRole('main').getByRole('textbox')).toHaveCount(0)
  await expect(ana.page.getByRole('button', { name: 'Change your name' })).toHaveCount(0)
  await expect(ana.page.getByRole('radiogroup', { name: 'Theme' })).toBeVisible()
  await expect(ana.page.getByRole('radiogroup', { name: 'Language' })).toHaveCount(0)

  // The name she sets there reaches Bo.
  const changed = await request.post(`${kipitidURL}/test/profile`, { data: { subject: `sub-${ana.email}`, name: 'Ana K' } })
  expect(changed.ok()).toBeTruthy()
  await bo.page.reload()
  await expect(bo.page.getByRole('list', { name: '1 friend' }).getByRole('link', { name: 'Ana K' })).toBeVisible()

  // She leaves kipitrek: her kipitid account and her friends stay, and Bo sees her as not on kipitrek.
  await ana.page.goto('/settings')
  await expect(ana.page.getByText(/^Leaving removes your hikes, .* Your localhost:\d+ account stays\. Your name, language and friends stay there too, for your other apps\.$/)).toBeVisible()
  await ana.page.getByRole('button', { name: 'Leave kipitrek' }).click()
  const leave = ana.page.getByRole('dialog', { name: 'Leave kipitrek?' })
  await expect(leave.getByText(/Your localhost:\d+ account stays: delete it there to leave every app\./)).toBeVisible()
  await expect(leave.getByLabel('Password')).toHaveCount(0)
  await leave.getByRole('button', { name: 'Leave kipitrek for good' }).click()
  await expect(ana.page).toHaveURL(/\/login$/)

  await bo.page.goto(`/u/${ana.id}`)
  await expect(bo.page.getByText('Not on kipitrek yet')).toBeVisible()
  await bo.page.goto('/friends')
  const friends = bo.page.getByRole('list', { name: '1 friend' })
  await expect(friends.getByRole('link', { name: 'Ana K' })).toBeVisible()
  await expect(friends.getByText('Not on kipitrek yet')).toBeVisible()
  await bo.page.getByLabel('Their profile link').fill(ana.id)
  await expect(bo.page.getByRole('main').getByText('Not on kipitrek yet')).toHaveCount(2)
})

test('who sees the hikes follows kipitid, until picked in kipitrek', async ({ member, request }) => {
  const ana = await member('Ana')
  const bo = await member('Bo')
  const change = async (visibility: string) => {
    const res = await request.post(`${kipitidURL}/test/profile`, { data: { subject: `sub-${ana.email}`, visibility } })
    expect(res.ok()).toBeTruthy()
  }
  await change('public')
  await ana.page.goto('/settings')
  const main = ana.page.getByRole('main')
  const same = main.getByRole('switch', { name: 'Same as kipitid (Everyone)' })
  await expect(same).toBeChecked()

  // Her own from the switch on, which kipitid no longer changes.
  await same.click()
  await expect(same).not.toBeChecked()
  await main.getByRole('radio', { name: 'Only me' }).click()
  await expect(main.getByRole('radio', { name: 'Only me' })).toBeChecked()
  await bo.page.goto(`/u/${ana.id}`)
  await expect(bo.page.getByText('Ana keeps their hikes to themselves.')).toBeVisible()
  await change('friends')
  await ana.page.reload()
  await expect(main.getByRole('switch', { name: 'Same as kipitid (Friends)' })).not.toBeChecked()
  await expect(main.getByRole('radio', { name: 'Only me' })).toBeChecked()

  await main.getByRole('switch', { name: 'Same as kipitid (Friends)' }).click()
  await expect(main.getByRole('radio', { name: 'Only me' })).toHaveCount(0)
  await bo.page.reload()
  await expect(bo.page.getByText("Only Ana's friends can see their hikes.")).toBeVisible()
})

test('pictures come from kipitid, and blocks go there', async ({ member, request }) => {
  const ana = await member('Ana')
  const bo = await member('Bo')
  const change = async (data: object) => expect((await request.post(`${kipitidURL}/test/profile`, { data })).ok()).toBeTruthy()
  await change({ subject: `sub-${ana.email}`, picture: 'v1', visibility: 'public' })

  // Over the generated avatar, on her profile and next to her own name.
  await bo.page.goto(`/u/${ana.id}`)
  await expect(bo.page.locator('img[src$="/picture?v=v1"]').first()).toHaveJSProperty('naturalWidth', 8)
  await ana.page.goto('/settings')
  await expect(ana.page.locator('img[src$="/picture?v=v1"]').first()).toBeAttached()
  await change({ subject: `sub-${ana.email}`, picture: '' })
  await bo.page.reload()
  await expect(bo.page.getByRole('heading', { name: 'Ana', level: 2 })).toBeVisible()
  await expect(bo.page.locator('img[src*="/picture"]')).toHaveCount(0)

  await bo.page.getByRole('button', { name: 'Actions for Ana' }).click()
  await bo.page.getByRole('menuitem', { name: 'Block' }).click()
  await bo.page.getByRole('alertdialog', { name: 'Block Ana?' }).getByRole('button', { name: 'Block' }).click()
  await expect(bo.page.getByText('You blocked Ana.')).toBeVisible()
  const blocks = async () => (await (await request.get(`${kipitidURL}/test/blocks`)).json()) as { blocker: string; blocked: string }[]
  const theirs = async () => (await blocks()).filter((b) => b.blocker === `sub-${bo.email}`).map((b) => b.blocked)
  expect(await theirs()).toEqual([`sub-${ana.email}`])
  await bo.page.getByRole('button', { name: 'Unblock' }).click()
  await expect(bo.page.getByText('Ana is unblocked')).toBeVisible()
  expect(await theirs()).toEqual([])
})

test('the admin pages send to kipitid for what is managed there', async ({ visitor, request }) => {
  const page = await visitor(connectedURL)
  const email = `e2e-${crypto.randomUUID()}@test.local`
  await page.goto('/login')
  await page.getByRole('link', { name: /^Continue with localhost:\d+$/ }).click()
  await page.getByLabel('Email').fill(email)
  await page.getByLabel('Name').fill('Kit')
  await page.getByLabel('Admin of kipitrek').check()
  await page.getByRole('button', { name: 'Sign in' }).click()
  await expect(page.getByRole('region', { name: 'Map' })).toBeVisible()
  await page.waitForLoadState('networkidle') // as member does

  await page.goto('/admin')
  await expect(page.getByRole('link', { name: /^Manage people at localhost:\d+/ })).toHaveAttribute('href', `${kipitidURL}/admin`)
  expect((await request.post(`${kipitidURL}/test/delete`, { data: { subject: `sub-${email}` } })).ok()).toBeTruthy()
})
