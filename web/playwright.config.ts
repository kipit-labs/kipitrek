import { defineConfig, devices } from '@playwright/test'

// E2E_PORT moves the app when 8091 is taken (another checkout running its tests); the fake provider follows.
const port = Number(process.env.E2E_PORT ?? 8091)
const oidcPort = port - 5400
export const oidcURL = `http://localhost:${oidcPort}`
// A second app, connected to a fake kipitid (e2e/oidc.mjs kipitid): its friends and profiles are kipitid's.
export const connectedURL = `http://localhost:${port + 1}`
const kipitidPort = port - 5399
export const kipitidURL = `http://localhost:${kipitidPort}`
const routerPort = port - 5398
export const databaseURL = process.env.DATABASE_URL ?? 'postgres://gpx:gpx@localhost:5432/gpx?sslmode=disable'
// The first admin's, on a database with no account yet (e2e/global-setup.ts).
export const SETUP_TOKEN = 'e2e-setup-token'

// UI tests drive the real app (Go binary, embedded build, PostGIS) in a real browser: WebKit at phone size, as on
// the iPhone, and Chromium at desktop size. Run them with `make e2e`, which builds bin/kipitrek first.
export default defineConfig({
  testDir: 'e2e',
  testMatch: '*.e2e.ts',
  globalSetup: './e2e/global-setup.ts',
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  retries: 0, // a flaky test is a bug to fix, not to retry
  reporter: process.env.CI ? [['list'], ['html', { open: 'never' }]] : 'list',
  use: {
    baseURL: `http://localhost:${port}`,
    trace: 'retain-on-failure',
  },
  projects: [
    { name: 'iphone', use: { ...devices['iPhone 13'] } },
    { name: 'desktop', use: { ...devices['Desktop Chrome'] } },
  ],
  webServer: [
    // A fake kipitid (e2e/oidc.mjs) to sign in at, next to passwords.
    { command: `exec node e2e/oidc.mjs ${oidcPort} http://localhost:${port}`, port: oidcPort, reuseExistingServer: false },
    // A fake router, for the route planner; the other app has none.
    { command: `exec node e2e/router.mjs ${routerPort}`, port: routerPort, reuseExistingServer: false },
    app(port, oidcPort, `http://localhost:${routerPort}/brouter`),
    // Started after the first app, which migrated the database they share.
    { command: `exec node e2e/oidc.mjs ${kipitidPort} ${connectedURL} kipitid`, port: kipitidPort, reuseExistingServer: false },
    app(port + 1, kipitidPort),
  ],
})

/** The app on port, signing in at the fake provider on providerPort, planning routes with the router at routerURL. */
function app(port: number, providerPort: number, routerURL = '') {
  return {
    command: '../bin/kipitrek',
    url: `http://localhost:${port}/api/health`,
    reuseExistingServer: !process.env.CI,
    timeout: 120_000,
    // Each test gets its own client IP (fixtures.ts), trusted as from a proxy: rate limits stay on, per test.
    env: {
      PORT: String(port),
      DATABASE_URL: databaseURL,
      WEATHER_URL: '',
      ROUTER_URL: routerURL,
      SMTP_HOST: '',
      REAL_IP_HEADER: 'X-Client-IP',
      TRUSTED_PROXIES: '127.0.0.1/32,::1/128',
      OIDC_ISSUER: `http://localhost:${providerPort}`,
      OIDC_CLIENT_ID: 'kipitrek',
      OIDC_CLIENT_SECRET: 'e2e-oidc-secret-0123456789abcdef',
      // Turns on authenticator apps (TOTP), which admins need for the admin pages.
      SECRET_KEY: 'e2e-secret-key-0123456789abcdef',
      SETUP_TOKEN,
    },
  }
}
