// The demo's server: kipitrek's own, built for WebAssembly (make demo), and its PostgreSQL, in a worker so the page stays
// smooth.
import { answerPage, compile, startServer } from '@kipit-labs/kipitidy/demo-worker'

import { startDatabase } from './database'
import program from './gen/server.bin?url'
import runtime from './gen/wasm_exec.js?url'
import type { Order } from './protocol'
import { answerServices } from './services'

const scope = self as unknown as { kipitPostgres: (messages: Uint8Array) => Uint8Array }

/** How long before now the server's and the database's clock is, in ms. */
let ago = 0
const RealDate = Date
self.Date = class extends RealDate {
  constructor(...args: [] | [number]) {
    if (args.length) super(...args)
    else super(RealDate.now() - ago)
  }
  static now() {
    return RealDate.now() - ago
  }
} as DateConstructor

async function start() {
  scope.kipitPostgres = await startDatabase()
  // After the database rather than with it: compiling both at once takes more memory than a phone may give a tab.
  const server = await compile(program)
  answerServices()
  const env = {
    APP_URL: location.origin,
    DATABASE_URL: 'postgres://postgres@page/postgres?sslmode=disable',
    SETUP_TOKEN: 'demo',
    ADMIN_MFA: 'false', // the admin pages without a second factor to set up
    GOGC: '50', // a smaller heap
  }
  return startServer<[weather: () => Promise<void>]>({ program: server, runtime, env })
}

const started = start()
answerPage(
  started.then(([handle]) => handle),
  async (order: Order) => {
    if (order !== 'weather') ago = order.ago
    else await (await started)[1]()
  },
)
