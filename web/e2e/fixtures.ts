import { readFileSync } from 'node:fs'
import path from 'node:path'
import { test as base, expect, request, type Browser, type BrowserContext, type Page, type Request } from '@playwright/test'

export { expect }

export const PASSWORD = 'correct horse battery'
export const gpxFile = (name: string) =>
  path.resolve(import.meta.dirname, '../../internal/infrastructure/gpx/testdata', name)

// The map's outside services (styles, tiles, fonts) are never reached: tests stay offline and deterministic. They get
// harmless answers rather than failed requests, which WebKit reports as uncaught errors: an empty style, an empty
// glyph set, a transparent tile.
const emptyStyle = JSON.stringify({ version: 8, sources: {}, layers: [] })
const transparentPNG = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=',
  'base64',
)
const cors = { 'access-control-allow-origin': '*' }

/** Answers the map's services for context. */
export async function offline(context: BrowserContext) {
  await context.route(
    (url) => url.hostname !== 'localhost' && url.protocol !== 'blob:', // a page's own files
    (route) => {
      const path = new URL(route.request().url()).pathname
      if (path.endsWith('style.json')) return route.fulfill({ headers: cors, contentType: 'application/json', body: emptyStyle })
      if (path.endsWith('.pbf')) return route.fulfill({ headers: cors, contentType: 'application/x-protobuf', body: '' })
      if (/\.(png|jpe?g|webp)$/.test(path) || /\/tile\//.test(path))
        return route.fulfill({ headers: cors, contentType: 'image/png', body: transparentPNG })
      return route.fulfill({ headers: cors, status: 404, body: '' })
    },
  )
}

// Every uncaught error in a page fails the test that caused it. Except one: WebKit reports each request still in
// flight when a test navigates away (page.goto) as "… due to access control checks", same-origin ones included.
// shortcut: matched by message; revisit if a Playwright or WebKit update changes the wording.
const cancelledByNavigation = /due to access control checks\.$/

function watchErrors(page: Page, errors: string[]) {
  page.on('pageerror', (e) => {
    if (!cancelledByNavigation.test(e.message)) errors.push(e.message)
  })
}

// WebKit may also report the map's workers whose module a navigation cuts short ("Importing a module script failed."),
// which a broken build says too, so it is not let through: a page is left once each worker has its own file, then the
// module that file imports. Nothing is in flight between the two, so workers are counted rather than requests.
function leaveOnceImported(page: Page) {
  const importing = new Set<Request>()
  const file = (r: Request) => path.posix.basename(new URL(r.url()).pathname)
  page.on('request', (r) => {
    if (r.isNavigationRequest() && r.frame() === page.mainFrame()) importing.clear()
    if (file(r) === 'maplibre-gl-worker.mjs') importing.add(r)
  })
  const settled = (r: Request) => {
    if (file(r) === 'maplibre-gl-shared.mjs') importing.delete([...importing][0])
  }
  page.on('requestfinished', settled)
  page.on('requestfailed', (r) => {
    importing.delete(r)
    settled(r)
  })
  const imported = () => expect.poll(() => importing.size, { message: "the map's workers have their modules" }).toBe(0)
  const goto = page.goto.bind(page)
  page.goto = async (...args) => {
    await imported()
    return goto(...args)
  }
  const reload = page.reload.bind(page)
  page.reload = async (...args) => {
    await imported()
    return reload(...args)
  }
}

type Account = { email: string; id: string }

type Fixtures = {
  /** A fresh account, signed up through the UI and signed in on page. Deleted after the test. */
  account: Account
  /** Opens a signed-out browser, offline like page, on baseURL (the project's by default). */
  visitor: (baseURL?: string) => Promise<Page>
  /** Whether the project runs at phone size, where navigation is a tab bar. */
  phone: boolean
}

// A client IP per test, so each test has its own rate limits (see playwright.config.ts).
const clientIP = () => `10.${[0, 0, 0].map(() => Math.floor(Math.random() * 254) + 1).join('.')}`

export const test = base.extend<Fixtures & { errors: string[] }>({
  extraHTTPHeaders: async ({}, use) => use({ 'X-Client-IP': clientIP() }),
  errors: async ({}, use) => {
    const errors: string[] = []
    await use(errors)
    expect(errors, 'uncaught errors in the page').toEqual([])
  },
  context: async ({ context }, use) => {
    await offline(context)
    await use(context)
  },
  page: async ({ page, errors }, use) => {
    watchErrors(page, errors)
    leaveOnceImported(page)
    await use(page)
  },
  phone: async ({ isMobile }, use) => use(isMobile),
  visitor: async ({ browser, errors }, use) => {
    const contexts: BrowserContext[] = []
    await use(async (baseURL?: string) => {
      const context = await newContext(browser, baseURL)
      contexts.push(context)
      const page = await context.newPage()
      watchErrors(page, errors)
      leaveOnceImported(page)
      return page
    })
    await Promise.all(contexts.map((c) => c.close()))
  },
  account: async ({ page, baseURL }, use) => {
    const email = `e2e-${crypto.randomUUID()}@test.local`
    await page.goto('/register')
    await page.getByLabel('Email').fill(email)
    await page.getByLabel('Password').fill(PASSWORD)
    await page.getByRole('button', { name: 'Create account' }).click()
    await expect(page.getByRole('region', { name: 'Map' })).toBeVisible()
    const me = await (await page.request.get('/api/me')).json()

    await use({ email, id: me.id })

    // Through its own session: the test may have signed the page out.
    const api = await request.newContext({ baseURL, extraHTTPHeaders: { 'X-Client-IP': clientIP() } })
    await api.post('/api/auth/login', { data: { email, password: PASSWORD } })
    await api.delete('/api/me', { data: { password: PASSWORD } })
    await api.dispose()
  },
})

async function newContext(browser: Browser, baseURL?: string) {
  const { use } = test.info().project
  const context = await browser.newContext({ ...use, baseURL: baseURL ?? use.baseURL, extraHTTPHeaders: { 'X-Client-IP': clientIP() } })
  await offline(context)
  return context
}

/** Opens what the sidebar has: under More on a phone, already there on a desktop. */
export async function openNav(page: Page, phone: boolean) {
  if (phone) await page.getByRole('button', { name: 'More' }).click()
}

const tabs = ['Map', 'Hikes', 'Record', 'Activity']

/** Goes to a page from the navigation: its tab or, on a phone, under More; the admin's are folded on a desktop. */
export async function navTo(page: Page, phone: boolean, name: string) {
  if (!tabs.includes(name)) await openNav(page, phone)
  // The name, then its badge: "Friends (1 friend request)".
  const link = page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: new RegExp(`^${name}( \\(|$)`) })
  if (!phone && ['People', 'Audit log'].includes(name) && !(await link.isVisible())) await page.getByRole('button', { name: 'Admin', exact: true }).click()
  await link.click()
}

/** Goes to the account, from the menu on the person's name. */
export async function openAccount(page: Page, phone: boolean, email: string) {
  await openNav(page, phone)
  await page.getByRole('button', { name: email }).click()
  await page.getByRole('menuitem', { name: 'Account' }).click()
}

/** Imports a GPX file through the API, faster than the UI when the import is not what is tested. */
export async function importGPX(page: Page, file: string, planned = false) {
  const res = await page.request.post(`/api/hikes${planned ? '?planned=true' : ''}`, {
    multipart: { files: { name: file, mimeType: 'application/gpx+xml', buffer: readFileSync(gpxFile(file)) } },
  })
  expect(res.ok()).toBeTruthy()
  const { results } = await res.json()
  return results[0].hike as { id: string; name: string }
}
