import { expect, openAccount, test } from './fixtures'

// No service worker: it would answer the request page.route changes.
test.use({ serviceWorkers: 'block' })

// The theme kipitid's admin has kipitrek take reaches every page, in both themes, signed out too; the tests' provider
// has none to give, so the state says it here.
test("the app wears kipitid's theme", async ({ page }) => {
  const button = page.getByRole('button', { name: 'Sign in', exact: true })
  await page.emulateMedia({ colorScheme: 'light' })
  await page.goto('/login')
  await expect(button).not.toHaveCSS('background-color', 'rgb(76, 106, 146)') // its own
  await page.route('**/api/auth/state', async (route) => {
    const res = await route.fetch()
    await route.fulfill({ response: res, json: { ...(await res.json()), theme: { accent: '#4c6a92', accentDark: '#88c0d0', radius: 'none' } } })
  })
  await page.reload()
  await expect(button).toHaveCSS('background-color', 'rgb(76, 106, 146)')
  await expect(button).toHaveCSS('border-radius', '0px')
  await page.emulateMedia({ colorScheme: 'dark' })
  await expect(button).toHaveCSS('background-color', 'rgb(136, 192, 208)')
  await expect(button).toHaveCSS('color', 'rgb(22, 22, 26)')
  await page.unrouteAll({ behavior: 'ignoreErrors' })
})

test("the account page's theme choice holds over the device's", async ({ page, account, phone }) => {
  await page.emulateMedia({ colorScheme: 'light' })
  await openAccount(page, phone, account.email)
  const html = page.locator('html')
  await expect(html).toHaveClass(/light/)
  await page.getByRole('radio', { name: 'Dark' }).click()
  await expect(html).toHaveClass(/dark/)
  await page.reload()
  await expect(html).toHaveClass(/dark/)
  await page.getByRole('radio', { name: 'System' }).click()
  await expect(html).toHaveClass(/light/)
})
