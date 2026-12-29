import type { BrowserContext, Page } from '@playwright/test'

import { expect, openNav, PASSWORD, test } from './fixtures'

test.use({ permissions: ['geolocation'], geolocation: { latitude: 45.9, longitude: 6.8 } })

const distance = (page: Page, text: string) => expect(page.getByRole('definition').filter({ hasText: text })).toBeVisible()

/** Moves to 45.9 + lat thousandths of a degree: 111 m each. The accuracy, shown, tells when the fix is in. */
async function walk(page: Page, context: BrowserContext, thousandths: number) {
  const accuracy = 5 + (thousandths % 40)
  await context.setGeolocation({ latitude: 45.9 + thousandths / 1000, longitude: 6.8, accuracy })
  await expect(page.getByText(`GPS ± ${accuracy} m`)).toBeVisible()
}

/** Leaves no room in localStorage, as a track of some hours does. */
const fillLocalStorage = (page: Page) =>
  page.evaluate(() => {
    let kept = ''
    for (let size = 4 << 20; size >= 1; size /= 2) {
      try {
        localStorage.setItem('filler', kept + 'x'.repeat(size))
        kept += 'x'.repeat(size)
      } catch {
        // Too much: half of it may fit.
      }
    }
  })

test('a hike too long for localStorage is still there after a reload', async ({ page, context, account: _ }) => {
  await page.goto('/record')
  await page.getByRole('button', { name: 'Start recording' }).click()
  await walk(page, context, 1)
  await fillLocalStorage(page)
  await walk(page, context, 2)
  await walk(page, context, 3)
  await distance(page, '222 m')
  await expect.poll(() => count(page, 'points')).toBe(3)
  await page.reload()
  await distance(page, '222 m')
  await expect(page.getByRole('button', { name: 'Pause' })).toBeVisible()
})

const START = 45.9
/** A recording as kept in localStorage before IndexedDB: a point every 10 s, 111 m apart, the last one just now. */
const oldRecording = (points: number, at = Date.now()) => ({
  status: 'recording',
  startedAt: at - points * 10_000,
  plannedId: null,
  segments: [Array.from({ length: points }, (_, i) => ({ lat: START + i / 1000, lon: 6.8, ele: null, t: at - (points - 1 - i) * 10_000 }))],
})

const setOld = (page: Page, state: object) =>
  page.evaluate((state) => localStorage.setItem('recording', JSON.stringify({ state, version: 0 })), state)

/** How many rows a table of the recording's database has. */
const count = (page: Page, table: 'recordings' | 'points') =>
  page.evaluate(
    (table) =>
      new Promise<number>((resolve, reject) => {
        const open = indexedDB.open('recording')
        open.onerror = () => reject(open.error)
        open.onsuccess = () => {
          const rows = open.result.transaction(table).objectStore(table).count()
          rows.onsuccess = () => {
            open.result.close()
            resolve(rows.result)
          }
        }
      }),
    table,
  )

/** Makes the browser refuse to store anything more, or take it again. */
const setFull = (page: Page, full: boolean) =>
  page.evaluate((full) => {
    const w = window as unknown as { put?: IDBObjectStore['put'] }
    w.put ??= IDBObjectStore.prototype.put
    IDBObjectStore.prototype.put = full
      ? () => {
          throw new DOMException('No space left', 'QuotaExceededError')
        }
      : w.put
  }, full)

const alert = (page: Page) => page.getByRole('alert').filter({ hasText: "The recording can't be kept on this device" })

test('a hike being recorded when the app updates carries over from localStorage', async ({ page, context, account: _ }) => {
  await page.goto('/manifest.json') // the app's storage, without the app to read it yet
  await context.setGeolocation({ latitude: 45.903, longitude: 6.8, accuracy: 100 }) // too vague to be recorded
  await setOld(page, oldRecording(4))
  await page.goto('/record')
  await distance(page, '334 m')
  await expect.poll(() => page.evaluate(() => localStorage.getItem('recording'))).toBeNull()
  await walk(page, context, 4)
  await distance(page, '445 m')
  await expect.poll(() => count(page, 'points')).toBe(5)
  await page.reload()
  await distance(page, '445 m')
  await expect(page.getByRole('button', { name: 'Pause' })).toBeVisible()
})

test('an old recording stays in localStorage as long as IndexedDB refuses it', async ({ page, context, account: _ }) => {
  await page.goto('/manifest.json') // the app's storage, without the app to read it yet
  await context.setGeolocation({ latitude: 45.903, longitude: 6.8 })
  await setOld(page, oldRecording(4))
  await page.addInitScript(() => {
    if (sessionStorage.getItem('works')) return
    IDBFactory.prototype.open = () => {
      throw new DOMException('Not here', 'SecurityError')
    }
  })
  await page.goto('/record')
  await expect(alert(page)).toBeVisible()
  await distance(page, '334 m')
  await walk(page, context, 4)
  await distance(page, '445 m')
  expect(await page.evaluate(() => localStorage.getItem('recording'))).toContain('"recording"')

  await page.evaluate(() => sessionStorage.setItem('works', '1'))
  await context.setGeolocation({ latitude: 45.903, longitude: 6.8 })
  await page.reload()
  await distance(page, '334 m') // the point the browser refused is lost, as the page said
  await expect.poll(() => page.evaluate(() => localStorage.getItem('recording'))).toBeNull()
  await expect(alert(page)).toBeHidden()
})

test('an older recording waits in localStorage for the one under way to end', async ({ page, context, account: _ }) => {
  await page.goto('/record')
  await page.getByRole('button', { name: 'Start recording' }).click()
  await walk(page, context, 1)
  await walk(page, context, 2)
  await expect.poll(() => count(page, 'points')).toBe(2)
  await setOld(page, oldRecording(3, Date.now() - 3_600_000)) // ends where the device is
  await page.reload()
  await distance(page, '111 m')
  await page.getByRole('button', { name: 'Pause' }).click()
  await page.getByRole('button', { name: 'Discard' }).click()
  await page.getByRole('alertdialog').getByRole('button', { name: 'Discard' }).click()
  await expect.poll(() => count(page, 'recordings')).toBe(0)
  await page.reload()
  await distance(page, '222 m')
})

test('discarding a hike leaves another one the browser has', async ({ page, context, account: _ }) => {
  await page.goto('/record')
  await page.getByRole('button', { name: 'Start recording' }).click()
  await walk(page, context, 1)
  await expect.poll(() => count(page, 'points')).toBe(1)
  await page.evaluate(
    () =>
      new Promise<void>((resolve) => {
        const open = indexedDB.open('recording')
        open.onsuccess = () => {
          const tx = open.result.transaction(['recordings', 'points'], 'readwrite')
          tx.objectStore('recordings').put({ startedAt: 1000, status: 'paused', plannedId: null, starts: [0] })
          for (const i of [0, 1, 2]) tx.objectStore('points').put({ lat: 45 + i / 1000, lon: 6.8, ele: null, t: 1000 + i }, [1000, i])
          tx.oncomplete = () => resolve()
        }
      }),
  )
  await page.getByRole('button', { name: 'Pause' }).click()
  await page.getByRole('button', { name: 'Discard' }).click()
  await page.getByRole('alertdialog').getByRole('button', { name: 'Discard' }).click()
  await expect.poll(() => count(page, 'recordings')).toBe(1)
  expect(await count(page, 'points')).toBe(3)
  await page.reload()
  await distance(page, '222 m')
})

test('a full device is said at once, and what it refused is kept once it can be', async ({ page, context, account: _, phone }) => {
  await page.goto('/record')
  await page.getByRole('button', { name: 'Start recording' }).click()
  await walk(page, context, 1)
  await expect.poll(() => count(page, 'points')).toBe(1)
  await setFull(page, true)
  await walk(page, context, 2)
  await expect(alert(page)).toBeVisible()
  await walk(page, context, 3)
  await distance(page, '222 m') // recording goes on

  // On the other pages too.
  await openNav(page, phone)
  await page.getByRole('link', { name: 'Stats', exact: true }).click()
  const toast = page.getByRole('listitem').filter({ hasText: "The recording can't be kept on this device" })
  await expect(toast).toBeVisible()
  await setFull(page, false)
  await context.setGeolocation({ latitude: 45.904, longitude: 6.8, accuracy: 9 })
  await expect(toast).toBeHidden()
  expect(await count(page, 'points')).toBe(4)
  await page.goto('/record')
  await distance(page, '334 m')
  await expect(alert(page)).toBeHidden()
})

test('a connection the browser dropped is opened again, with nothing said', async ({ page, context, account: _ }) => {
  await page.addInitScript(() => {
    const open = IDBFactory.prototype.open
    IDBFactory.prototype.open = function (...args) {
      const request = open.apply(this, args)
      request.addEventListener('success', () => Object.assign(window, { connection: request.result }))
      return request
    }
  })
  await page.goto('/record')
  await page.getByRole('button', { name: 'Start recording' }).click()
  await walk(page, context, 1)
  // As iOS does to an app left in the background. Counting would open another connection.
  await page.evaluate(() => (window as unknown as { connection: IDBDatabase }).connection.close())
  await walk(page, context, 2)
  await expect.poll(() => count(page, 'points')).toBe(2)
  await expect(alert(page)).toBeHidden()
})

test('a position that comes before the recording is read loses nothing', async ({ page, context, account: _ }) => {
  await page.goto('/record')
  await page.getByRole('button', { name: 'Start recording' }).click()
  await walk(page, context, 1)
  await expect.poll(() => count(page, 'points')).toBe(1)

  // Another page keeps the tables busy: the app waits for them.
  const busy = await context.newPage()
  await busy.goto('/manifest.json')
  await busy.evaluate(
    () =>
      new Promise<void>((resolve) => {
        const open = indexedDB.open('recording')
        open.onsuccess = () => {
          const table = open.result.transaction('recordings', 'readwrite').objectStore('recordings')
          const hold = () => {
            if (!('done' in window)) table.count().onsuccess = hold
            resolve()
          }
          hold()
        }
      }),
  )
  await page.reload()
  await walk(page, context, 2)
  await expect(page.getByRole('button', { name: 'Start recording' })).toBeDisabled()
  await busy.evaluate(() => void Object.assign(window, { done: true }))
  await expect(page.getByRole('button', { name: 'Pause' })).toBeVisible()
  await walk(page, context, 3)
  await expect.poll(() => count(page, 'points')).toBe(2)
  await page.reload()
  await distance(page, '222 m')
})

test('a pause is still one after a reload, and a discarded hike is gone', async ({ page, context, account: _ }) => {
  await page.goto('/record')
  await page.getByRole('button', { name: 'Start recording' }).click()
  await walk(page, context, 1)
  await walk(page, context, 2)
  await page.getByRole('button', { name: 'Pause' }).click()
  await expect.poll(() => count(page, 'points')).toBe(2)
  await page.reload()
  await expect(page.getByRole('button', { name: 'Resume' })).toBeVisible()
  await walk(page, context, 10) // not recorded, nor joined to what follows
  await page.getByRole('button', { name: 'Resume' }).click()
  await walk(page, context, 11)
  await walk(page, context, 12)
  await distance(page, '222 m')
  await expect.poll(() => count(page, 'points')).toBe(4)
  await page.reload()
  await distance(page, '222 m')

  await page.getByRole('button', { name: 'Pause' }).click()
  await page.getByRole('button', { name: 'Discard' }).click()
  await page.getByRole('alertdialog').getByRole('button', { name: 'Discard' }).click()
  await expect(page.getByRole('button', { name: 'Start recording' })).toBeEnabled()
  await expect.poll(() => count(page, 'points')).toBe(0)
  await page.reload()
  await expect(page.getByRole('button', { name: 'Start recording' })).toBeEnabled()
})

test('a second tab leaves the recording to the first, and goes on with it once that one is closed', async ({ page, context, account: _ }) => {
  const second = await context.newPage()
  await second.goto('/record')
  await expect(second.getByRole('button', { name: 'Start recording' })).toBeEnabled()

  await page.goto('/record')
  await page.getByRole('button', { name: 'Start recording' }).click()
  await walk(page, context, 1)
  await walk(page, context, 2)
  // Opened before the recording started, it can't start over it.
  await second.getByRole('button', { name: 'Start recording' }).click()
  await expect(second.getByRole('status').filter({ hasText: 'The recording is open in another tab.' })).toBeVisible()
  await expect(second.getByRole('button', { name: 'Start recording' })).toBeHidden()
  await walk(page, context, 3)
  await distance(page, '222 m')
  await expect.poll(() => count(page, 'points')).toBe(3)

  await page.close()
  await distance(second, '222 m')
  await expect(second.getByRole('button', { name: 'Pause' })).toBeVisible()
  await walk(second, context, 4)
  await distance(second, '334 m')
})

test('signing out keeps the recording on the device', async ({ page, context, account, phone }) => {
  await page.goto('/record')
  await page.getByRole('button', { name: 'Start recording' }).click()
  await walk(page, context, 1)
  await walk(page, context, 2)
  await expect.poll(() => count(page, 'points')).toBe(2)
  await openNav(page, phone)
  await page.getByRole('button', { name: account.email }).click()
  await page.getByRole('menuitem', { name: 'Log out' }).click()
  await page.getByLabel('Email').fill(account.email)
  await page.getByLabel('Password').fill(PASSWORD)
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await expect(page.getByRole('region', { name: 'Map' })).toBeVisible()
  await page.goto('/record')
  await distance(page, '111 m')
})

test('the notices are in French too', async ({ page, context, account: _ }) => {
  await page.request.patch('/api/me', { data: { language: 'fr' } })
  await page.goto('/record')
  await page.getByRole('button', { name: "Démarrer l'enregistrement" }).click()
  const second = await context.newPage()
  await second.goto('/record')
  await expect(second.getByRole('status').filter({ hasText: "L'enregistrement est ouvert dans un autre onglet." })).toBeVisible()
  await setFull(page, true)
  await walk(page, context, 1)
  await expect(page.getByRole('alert').filter({ hasText: "L'enregistrement ne peut pas être gardé sur cet appareil." })).toBeVisible()
})

test('a 12-hour hike is kept point by point, and saved', async ({ page, account: _ }) => {
  test.slow() // 43,200 points, the most a day of GPS gives: one a second
  await page.addInitScript(() => {
    Geolocation.prototype.watchPosition = (onFix) => {
      Object.assign(window, { onFix })
      return 1
    }
  })
  const hours = 12
  const points = hours * 3600
  const fixes = (from: number, to: number) =>
    page.evaluate(
      ([from, to, start]) => {
        const { onFix } = window as unknown as { onFix: PositionCallback }
        for (let i = from; i < to; i++) {
          const coords = { latitude: 45 + i * 3e-5, longitude: 6.8, altitude: 1000 + (i % 600), accuracy: 5 }
          onFix({ coords, timestamp: start + i * 1000 } as GeolocationPosition)
        }
      },
      [from, to, start],
    )
  const start = Date.now() - points * 1000

  await page.goto('/record')
  await page.getByRole('button', { name: 'Start recording' }).click()
  await fixes(0, points - 1)
  await expect.poll(() => count(page, 'points'), { timeout: 60_000 }).toBe(points - 1)

  // The last point is the only one written.
  await page.evaluate(() => {
    const put = IDBObjectStore.prototype.put
    const written: string[] = []
    Object.assign(window, { written })
    IDBObjectStore.prototype.put = function (...args) {
      written.push(this.name)
      return put.apply(this, args)
    }
  })
  await fixes(points - 1, points)
  await expect.poll(() => count(page, 'points')).toBe(points)
  expect(await page.evaluate(() => (window as unknown as { written: string[] }).written)).toEqual(['recordings', 'points'])

  await page.reload()
  await distance(page, '144.1 km')
  await page.getByRole('button', { name: 'Pause' }).click()
  await page.getByRole('button', { name: 'Save hike' }).click()
  await page.waitForURL(/\/hikes\/.+/, { timeout: 60_000 })
  const hikes = await (await page.request.get('/api/hikes')).json()
  expect(hikes).toHaveLength(1)
  expect(hikes[0].distanceM).toBeGreaterThan(143_000)
  await expect.poll(() => count(page, 'points')).toBe(0)
})
