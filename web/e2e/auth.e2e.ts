import { expect, openNav, PASSWORD, test } from './fixtures'

// The service worker would answer the requests page.route changes.
test.use({ serviceWorkers: 'block' })

test('sign out, a wrong password, and sign in again', async ({ page, account, phone }) => {
  await openNav(page, phone)
  await page.getByRole('button', { name: account.email }).click()
  await page.getByRole('menuitem', { name: 'Log out' }).click()
  await expect(page).toHaveURL(/\/login$/)

  await page.getByLabel('Email').fill(account.email)
  await page.getByLabel('Password').fill('not my password')
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await expect(page.getByRole('alert')).toHaveText('Wrong email or password.')

  await page.getByLabel('Password').fill(PASSWORD)
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await expect(page.getByRole('region', { name: 'Map' })).toBeVisible()
})

test('signed-out visitors are sent to sign in', async ({ visitor }) => {
  const page = await visitor()
  await page.goto('/hikes')
  await expect(page).toHaveURL(/\/login/)
})

test('the language switch translates the page', async ({ visitor }) => {
  const page = await visitor()
  await page.goto('/register')
  await page.getByRole('radio', { name: 'Français' }).click()
  await expect(page.getByRole('heading', { name: 'Créer votre compte' })).toBeVisible()
  await page.getByRole('radio', { name: 'English' }).click()
  await expect(page.getByRole('heading', { name: 'Create your account' })).toBeVisible()
})

// This server sends no email: the change is made at once. With one, TestAPIChangeEmail opens the link.
test('an email changes from the settings', async ({ page, account }) => {
  const email = `new-${account.email}`
  await page.goto('/settings')
  const dialog = page.getByRole('dialog', { name: 'Change email' })
  await page.getByRole('button', { name: 'Change email' }).click()
  await dialog.getByLabel('New email').fill(email)
  await dialog.getByLabel('Password').fill('not my password')
  await dialog.getByRole('button', { name: 'Change email' }).click()
  await expect(dialog.getByLabel('Password')).toHaveAccessibleDescription('Wrong password.')
  await dialog.getByLabel('Password').fill(PASSWORD)
  await dialog.getByRole('button', { name: 'Change email' }).click()
  await expect(page.getByText('Email changed.')).toBeVisible()
  await expect(page.getByRole('main').getByText(email, { exact: true })).toBeVisible()

  // Back to the old one, which the account fixture deletes the account with.
  const back = await page.request.put('/api/me/email', { data: { email: account.email, password: PASSWORD } })
  expect(back.ok()).toBeTruthy()
})

// Reset links, and invites (accounts with a reset link), emailed before the accounts package carried their token in
// the query; it reads it after #. Email verifications are gone: those accounts sign in.
test('links emailed before open the new pages', async ({ visitor }) => {
  const page = await visitor()
  for (const [link, token] of [
    ['/reset-password?token=old-reset', 'old-reset'],
    ['/reset-password?invite=1&token=old-invite', 'old-invite'],
  ]) {
    await page.goto(link)
    await expect(page.getByRole('heading', { name: 'Choose a new password' })).toBeVisible()
    await page.getByLabel('New password').fill(PASSWORD)
    const sent = page.waitForRequest((r) => r.url().endsWith('/api/auth/password/reset'))
    await page.getByRole('button', { name: 'Save and sign in' }).click()
    expect((await sent).postDataJSON().token).toBe(token)
    await expect(page.getByRole('alert')).toHaveText('This link is invalid, used or expired: ask for a new one.')
  }

  await page.goto('/verify?token=old-verify')
  await expect(page).toHaveURL(/\/login$/)
  await expect(page.getByRole('heading', { name: 'Sign in', exact: true })).toBeVisible()
})

// The shared database has accounts already: the state says what a fresh server's would.
test('a server with no account yet asks for its first admin', async ({ page }) => {
  await page.route('**/api/auth/state', async (route) => {
    const res = await route.fetch()
    await route.fulfill({ response: res, json: { ...(await res.json()), setupRequired: true } })
  })
  await page.goto('/hikes')
  await expect(page).toHaveURL(/\/login$/)
  await expect(page.getByRole('heading', { name: 'Create the admin account' })).toBeVisible()
  await expect(page.getByLabel('Setup token')).toBeVisible()
})

test('deleting an account says what goes with it', async ({ page, account }) => {
  await page.goto('/settings/account')
  await expect(
    page.getByText('Deleting your account removes your hikes, tags, friends, kudos and comments for good. It cannot be undone.'),
  ).toBeVisible()
  await page.getByRole('button', { name: 'Delete my account' }).click()
  const dialog = page.getByRole('dialog', { name: 'Delete your account?' })
  await expect(
    dialog.getByText(/^This permanently deletes all your hikes and planned routes with their GPX files, .* Type your password to confirm\.$/),
  ).toBeVisible()
  await dialog.getByLabel('Password').fill(PASSWORD)
  await dialog.getByRole('button', { name: 'Delete my account forever' }).click()
  await expect(page).toHaveURL(/\/login$/)

  const login = await page.request.post('/api/auth/login', { data: { email: account.email, password: PASSWORD } })
  expect(login.ok()).toBe(false)
})
