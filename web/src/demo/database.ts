// The demo's PostgreSQL with PostGIS: PGlite, on the database scripts/demo-database.mjs made.
import { PGlite, type Extension } from '@electric-sql/pglite'
import { compile, download, unzip } from '@kipit-labs/kipitidy/demo-worker'

import data from './gen/database.bin?url'
import files from './gen/files.bin?url'
import extension from './gen/postgis.bin?url'
import postgres from './gen/postgres.bin?url'

const blob = async (res: Promise<Response>) => (await res).blob()

/** Starts it, and gives what runs messages of its protocol. */
export async function startDatabase() {
  const [pgliteWasmModule, fsBundle, loadDataDir, archive] = await Promise.all([compile(postgres), blob(unzip(files)), blob(unzip(data)), blob(download(extension))])
  const postgis: Extension = {
    name: 'postgis',
    setup: async (_pg, emscriptenOpts) => {
      emscriptenOpts.PGLITE_ENV.PROJ_DATA = '/pglite/share/proj' // else every geography query finds nothing
      return { emscriptenOpts, bundlePath: new URL(URL.createObjectURL(archive)) }
    },
  }
  const db = await PGlite.create({
    pgliteWasmModule,
    initdbWasmModule: pgliteWasmModule, // unused: the database is made
    fsBundle,
    loadDataDir,
    startParams: [...PGlite.defaultStartParams, '-c', 'shared_buffers=16MB'],
    extensions: { postgis },
  })
  // Loads PostGIS; its file, 17 MB, isn't read again.
  await db.exec('SELECT postgis_lib_version()')
  db.Module.FS.writeFile('/pglite/lib/postgresql/postgis-3.so', '')
  return (messages: Uint8Array) => db.execProtocolRawSync(messages)
}
