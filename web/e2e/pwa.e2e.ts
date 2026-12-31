import { expect, test } from './fixtures'

test('the account invites to install the app', async ({ page, account: _, phone }) => {
  await page.goto('/settings')
  await expect(page.getByRole('button', { name: 'Change your name' })).toBeVisible()
  const card = page.getByRole('region', { name: 'Install the app' })
  if (phone) {
    // iPhone Safari has no install prompt: the card says how.
    await expect(card).toContainText('tap Share, then Add to Home Screen')
    return
  }
  // The browser's own prompt can't be opened from a test: this one stands in for it.
  await expect(card).toHaveCount(0)
  await page.evaluate(() => {
    const prompt = Object.assign(new Event('beforeinstallprompt', { cancelable: true }), {
      prompt: () => Promise.resolve(void (document.title = 'prompted')),
      userChoice: Promise.resolve({ outcome: 'accepted' }),
    })
    window.dispatchEvent(prompt)
  })
  await card.getByRole('button', { name: 'Install' }).click()
  await expect(card).toHaveCount(0)
  await expect(page).toHaveTitle('prompted')
})

// What browsers ask of an app before they offer to install it. Headless Chromium doesn't say what it finds missing.
test('the app has what installing it takes', async ({ page }) => {
  await page.goto('/login')
  const href = await page.locator('link[rel=manifest]').getAttribute('href')
  const manifest = await (await page.request.get(href!)).json()
  expect(manifest).toMatchObject({ name: 'kipitrek', start_url: '/', display: 'standalone' })
  expect(manifest.icons.map((i: { sizes: string }) => i.sizes)).toEqual(expect.arrayContaining(['192x192', '512x512']))
  for (const { src } of manifest.icons) {
    expect((await page.request.get(src)).headers()['content-type'], src).toBe('image/png')
  }
  await page.evaluate(() => navigator.serviceWorker.ready.then(() => {})) // what opens it with no signal
})
