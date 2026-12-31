import type { Page } from '@playwright/test'

import { expect, openNav, PASSWORD, test } from './fixtures'

// Signing in at the provider (e2e/oidc.mjs, a fake kipitid), next to passwords.
const provider = /^Continue with localhost:\d+$/

/** Waits for the map to finish loading: leaving it sooner cuts off its worker's module import, an error in WebKit. */
async function onMap(page: Page) {
  await expect(page.getByRole('region', { name: 'Map' })).toBeVisible()
  await page.waitForLoadState('networkidle')
}

/** Signs in at the fake kipitid as email, from the sign-in page. */
async function signInAtProvider(page: Page, email: string) {
  await page.goto('/login')
  await page.getByRole('link', { name: provider }).click()
  await expect(page.getByRole('heading', { name: 'Sign in to fake kipitid' })).toBeVisible()
  await page.getByLabel('Email').fill(email)
  await page.getByRole('button', { name: 'Sign in' }).click()
}

async function signOut(page: Page, email: string, phone: boolean) {
  await openNav(page, phone)
  await page.getByRole('button', { name: email }).click()
  await page.getByRole('menuitem', { name: 'Sign out' }).click()
}

test('an account made before kipitid links to it with its password, once', async ({ page, account, phone }) => {
  await signOut(page, account.email, phone)
  await expect(page).toHaveURL(/\/login$/)

  await signInAtProvider(page, account.email)
  await expect(page.getByText('Link your existing account', { exact: true })).toBeVisible()
  await expect(page.getByText(account.email)).toBeVisible()
  await page.getByLabel('Password').fill('not my password')
  await page.getByRole('button', { name: 'Link account' }).click()
  await expect(page.getByRole('alert')).toHaveText("That isn't this account's password.")
  await page.getByLabel('Password').fill(PASSWORD)
  await page.getByRole('button', { name: 'Link account' }).click()
  await onMap(page)

  // Its password is kipitid's now.
  await page.goto('/settings')
  await expect(
    page.getByText(/^You sign in with localhost:\d+: your password, passkeys and authenticator app are there\.$/),
  ).toBeVisible()
  await expect(page.getByRole('button', { name: 'Change password' })).toHaveCount(0)

  // Signing out signs out of kipitid too: it asks who signs in again, and finds the same account at once.
  await signOut(page, account.email, phone)
  await expect(page).toHaveURL(/\/$/)
  await signInAtProvider(page, account.email)
  await onMap(page)
  expect((await (await page.request.get('/api/me')).json()).id).toBe(account.id)

  // Its password no longer signs in; deleting it ("leave": its account at the provider stays) takes the fresh sign-in
  // at the provider instead.
  const login = await page.request.post('/api/auth/login', { data: { email: account.email, password: PASSWORD } })
  expect([login.status(), (await login.json()).code]).toEqual([401, 'invalid_credentials'])
  await page.goto('/settings')
  await page.getByRole('button', { name: 'Leave kipitrek' }).click()
  await expect(page.getByLabel('Password')).toHaveCount(0)
  await page.getByRole('button', { name: 'Leave kipitrek for good' }).click()
  await expect(page).toHaveURL(/\/login$/)
})

test('not linking leaves the account as it was', async ({ page, account, phone }) => {
  await signOut(page, account.email, phone)
  await signInAtProvider(page, account.email)
  await expect(page.getByText('Link your existing account', { exact: true })).toBeVisible()
  await page.getByRole('button', { name: "Don't link, cancel" }).click()
  await expect(page).toHaveURL(/\/login$/)

  await page.getByLabel('Email').fill(account.email)
  await page.getByLabel('Password').fill(PASSWORD)
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await expect(page.getByRole('region', { name: 'Map' })).toBeVisible()
})

// A failed sign-in at the provider lands on the sign-in page with its code, which the page says in words.
test('a failed sign-in at the provider says what went wrong', async ({ visitor }) => {
  const page = await visitor()
  await page.goto('/login?external_error=oidc_expired')
  await expect(page.getByRole('heading', { name: 'Sign in', exact: true })).toBeVisible()
  await expect(page.getByRole('alert')).toHaveText('This sign-in expired or was started in another browser: start again.')
})

test.describe('with the provider the only way in', () => {
  // No service worker: it would answer the requests page.route changes.
  test.use({ serviceWorkers: 'block' })

  const localOff = (page: Page) =>
    page.route('**/api/auth/state', async (route) => {
      const res = await route.fetch()
      await route.fulfill({ response: res, json: { ...(await res.json()), localOff: true, passkeys: false } })
    })

  test('the sign-in page goes straight there, but not right after signing out', async ({ page, account, phone, visitor }) => {
    const other = await visitor()
    await localOff(other)
    await other.goto('/login')
    await expect(other.getByRole('heading', { name: 'Sign in to fake kipitid' })).toBeVisible()

    await localOff(page)
    await signOut(page, account.email, phone)
    await expect(page).toHaveURL(/\/login$/)
    await expect(page.getByRole('link', { name: provider })).toBeVisible()
  })
})
