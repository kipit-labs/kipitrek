// The demo's server: kipitrek's own, built for WebAssembly (make demo), and its PostgreSQL, in a worker so the page stays
// smooth.
import { startDatabase } from './database'
import wasm from './gen/server.bin?url'
import runtime from './gen/wasm_exec.js?url'
import { load, program } from './load'
import type { Answer, Ask, Order } from './protocol'
import { answerServices } from './services'

type Handle = (method: string, url: string, headers: [string, string][], body: Uint8Array) => Promise<Answer>
type Server = { handle: Handle; weather: () => Promise<void> }
type Go = { env: Record<string, string>; importObject: WebAssembly.Imports; run(i: WebAssembly.Instance): Promise<void> }

const scope = self as unknown as {
  Go: new () => Go
  kipitReady: (handle: Handle, weather: Server['weather']) => void
  kipitPostgres: (messages: Uint8Array) => Uint8Array
}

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

async function start(): Promise<Server> {
  const [database] = await Promise.all([startDatabase(), import(/* @vite-ignore */ new URL(runtime, location.origin).href)])
  scope.kipitPostgres = database
  // After the database rather than with it: compiling both at once takes more memory than a phone may give a tab.
  const server = await program(load(wasm))
  answerServices()
  const go = new scope.Go()
  go.env = {
    APP_URL: location.origin,
    DATABASE_URL: 'postgres://postgres@page/postgres?sslmode=disable',
    SETUP_TOKEN: 'demo',
    ADMIN_MFA: 'false', // the admin pages without a second factor to set up
    GOGC: '50', // a smaller heap
  }
  const instance = await WebAssembly.instantiate(server, go.importObject)
  return new Promise((resolve, reject) => {
    scope.kipitReady = (handle, weather) => resolve({ handle, weather })
    go.run(instance).then(() => reject(new Error('the server stopped')), reject)
  })
}

const started = start()
started.then(
  () => self.postMessage('ready'),
  (err: unknown) => self.postMessage(String(err)),
)

self.onmessage = async ({ data, ports: [port] }: MessageEvent<Ask | Order>) => {
  try {
    const server = await started
    if (data === 'weather') port.postMessage((await server.weather(), true))
    else if ('ago' in data) port.postMessage((ago = data.ago, true))
    else {
      const answer = await server.handle(data.method, data.url, data.headers, new Uint8Array(data.body))
      port.postMessage(answer, [answer.body.buffer])
    }
  } catch (err) {
    console.error(err)
    port.postMessage(null)
  }
}
