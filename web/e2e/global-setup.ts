import { request, type FullConfig } from '@playwright/test'

import { SETUP_TOKEN } from '../playwright.config'
import { PASSWORD } from './fixtures'

// A database with no account yet (CI's) needs its first admin, made with the setup token, before anyone can sign up.
// The dev database has one already: nothing to do.
export default async function globalSetup(config: FullConfig) {
  const api = await request.newContext({ baseURL: config.projects[0].use.baseURL })
  const state = await (await api.get('/api/auth/state')).json()
  if (state.setupRequired) {
    const res = await api.post('/api/auth/setup', {
      data: { setupToken: SETUP_TOKEN, email: 'e2e-admin@test.local', name: 'Admin', password: PASSWORD },
    })
    if (!res.ok()) throw new Error(`setup: ${res.status()} ${await res.text()}`)
  }
  await api.dispose()
}
