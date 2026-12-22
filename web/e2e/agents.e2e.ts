import { createHash } from 'node:crypto'

import { oidcURL as agent } from '../playwright.config'
import { expect, importGPX, openNav, PASSWORD, test } from './fixtures'

const verifier = 'a-verifier-of-at-least-forty-three-characters-0123'

test('an AI agent connects by signing in, for what it was allowed, until disconnected', async ({ page, account, baseURL, request, phone }) => {
  const hike = await importGPX(page, 'track.gpx')
  await openNav(page, phone)
  await page.getByRole('button', { name: account.email }).click()
  await page.getByRole('menuitem', { name: 'Log out' }).click()
  await expect(page).toHaveURL(/\/login$/)

  // The agent sends its person to the app, signed out: they sign in and let it only read.
  const ask = new URLSearchParams({
    response_type: 'code',
    client_id: `${agent}/agent.json`,
    redirect_uri: `${agent}/agent`,
    state: 'st',
    scope: 'read write',
    resource: `${baseURL}/mcp`,
    code_challenge: createHash('sha256').update(verifier).digest('base64url'),
    code_challenge_method: 'S256',
  })
  await page.goto(`/connect-agent?${ask}`)
  await page.getByLabel('Email').fill(account.email)
  await page.getByLabel('Password').fill(PASSWORD)
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()

  await expect(page.getByText('Connect Test agent to kipitrek?')).toBeVisible()
  await expect(page.getByRole('checkbox', { name: 'Read your hikes, notes, stats and summits, never the tracks' })).toBeChecked()
  await page.getByRole('checkbox', { name: 'Change the name, notes and labels of your hikes' }).uncheck()
  await page.getByRole('button', { name: 'Allow', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Back at the agent' })).toBeVisible()
  const back = new URL(page.url()).searchParams
  expect(back.get('state')).toBe('st')

  // The agent's own requests, with no session.
  const token = await request.post('/api/auth/agents/token', {
    form: {
      grant_type: 'authorization_code',
      client_id: `${agent}/agent.json`,
      code: back.get('code')!,
      redirect_uri: `${agent}/agent`,
      code_verifier: verifier,
      resource: `${baseURL}/mcp`,
    },
  })
  const { access_token } = await token.json()
  const call = (method: string, params = {}) =>
    request.post('/mcp', {
      headers: { Authorization: `Bearer ${access_token}`, Accept: 'application/json, text/event-stream' },
      data: { jsonrpc: '2.0', id: 1, method, params },
    })
  const { result } = await (await call('tools/list')).json()
  expect(result.tools.map((t: { name: string }) => t.name).sort()).toEqual(['get_hike', 'hike_stats', 'list_hikes', 'list_summits'])
  const listed = await (await call('tools/call', { name: 'list_hikes', arguments: {} })).json()
  expect(listed.result.structuredContent.hikes).toMatchObject([{ id: hike.id, name: hike.name }])

  await page.goto('/settings/security')
  await page.getByRole('button', { name: 'Disconnect Test agent' }).click()
  await expect(page.getByRole('button', { name: 'Disconnect Test agent' })).toBeHidden()
  expect((await call('tools/list')).status()).toBe(401)
})
