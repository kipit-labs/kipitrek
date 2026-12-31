// The website's demo: the app, its server and its database, all in this tab (@kipit-labs/kipitidy/demo-page). Reloading
// starts it over.
import { accountsNamespace } from '@kipit-labs/accounts'
import { giveFiles, startDemo, takeLanguage } from '@kipit-labs/kipitidy/demo-page'

import i18n, { isLanguage, languages, setLanguage } from '@/i18n'

import { seed } from './seed'

const lang = takeLanguage()
if (isLanguage(lang)) setLanguage(lang)

await startDemo({
  worker: () => new Worker(new URL('./server.ts', import.meta.url), { type: 'module' }),
  base: import.meta.env.BASE_URL,
  texts: {
    starting: i18n.t('demo.starting'),
    unsupported: i18n.t('demo.unsupported'),
    stuck: i18n.t('demo.stuck'),
    failed: (error) => i18n.t('demo.failed', { error }),
  },
  downloaded: 0.5,
  prepare: async (server, progress) => {
    for (const l of languages) i18n.addResourceBundle(l, accountsNamespace, { passkeys: { unavailable: i18n.t('demo.passkeys', { lng: l }) } }, true, true)
    giveFiles()
    // A hike left recording by another visit: its own accounts are gone, and it says where the visitor was.
    await navigator.locks.request('recording', { ifAvailable: true }, (free) => void (free && indexedDB.deleteDatabase('recording')))
    progress(0.2)
    await seed(server.order, (done) => progress(0.2 + 0.8 * done))
  },
  open: () => import('../main'),
})
