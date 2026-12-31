// The demo's PostgreSQL, in src/demo/gen (make demo): PGlite's program and files, the parts of PostGIS kipitrek uses, and
// a database with PostGIS already in it, which a visitor would otherwise wait seconds for. Each is gzipped: GitHub Pages
// wouldn't.
import { execFileSync } from 'node:child_process'
import { mkdir, mkdtemp, readFile, rm, writeFile } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import path from 'node:path'
import { DatabaseSync } from 'node:sqlite'
import { fileURLToPath } from 'node:url'
import { constants, gzipSync } from 'node:zlib'

import { PGlite } from '@electric-sql/pglite'
import { postgis } from '@electric-sql/pglite-postgis'

const out = path.resolve(import.meta.dirname, '../src/demo/gen')
const dist = (name) => path.dirname(fileURLToPath(import.meta.resolve(name)))
const save = (name, data) => writeFile(path.join(out, name), gzipSync(data, { level: constants.Z_BEST_COMPRESSION }))

await mkdir(out, { recursive: true })
await save('postgres.bin', await readFile(path.join(dist('@electric-sql/pglite'), 'pglite.wasm')))
await save('files.bin', await readFile(path.join(dist('@electric-sql/pglite'), 'pglite.data')))

// PostGIS: its program, and PROJ's coordinate systems cut down to the two kipitrek uses.
const tmp = await mkdtemp(path.join(tmpdir(), 'kipitrek-demo-'))
try {
  const parts = ['lib/postgresql/postgis-3.so', 'share/proj/proj.db']
  execFileSync('tar', ['-xzf', path.join(dist('@electric-sql/pglite-postgis'), 'postgis.tar.gz'), '-C', tmp, ...parts])
  const proj = new DatabaseSync(path.join(tmp, parts[1]), { enableForeignKeyConstraints: false })
  const kept = "auth_name = 'EPSG' AND code IN ('4326', '4978', '4979', '3857', '3856')" // 3856 is how 3857 projects
  for (const table of ['geodetic_crs', 'projected_crs', 'conversion_table']) proj.exec(`DELETE FROM ${table} WHERE NOT (${kept})`)
  for (const table of [
    'vertical_datum', 'vertical_crs', 'compound_crs', 'coordinate_metadata', 'helmert_transformation_table', 'grid_transformation', 'grid_alternatives',
    'other_transformation', 'concatenated_operation', 'concatenated_operation_step', 'geoid_model', 'alias_name', 'supersession', 'deprecation',
  ]) proj.exec(`DELETE FROM ${table}`)
  proj.exec("DELETE FROM usage WHERE object_table_name NOT IN ('geodetic_crs', 'projected_crs', 'conversion') OR object_code NOT IN ('4326', '4978', '4979', '3857', '3856')")
  proj.exec('DELETE FROM extent WHERE NOT EXISTS (SELECT 1 FROM usage WHERE extent_auth_name = extent.auth_name AND extent_code = extent.code)')
  proj.exec('VACUUM')
  proj.close()
  await save('postgis.bin', execFileSync('tar', ['-cf', '-', '--owner=0', '--group=0', '-C', tmp, ...parts], { maxBuffer: 1 << 30 }))
} finally {
  await rm(tmp, { recursive: true })
}

const settings = ['wal_level=minimal', 'max_wal_senders=0', 'wal_recycle=off', 'min_wal_size=2MB', 'max_wal_size=2MB'] // a small log
const db = await PGlite.create({
  extensions: { postgis },
  initDbStartParams: ['--wal-segsize=1'],
  startParams: [...PGlite.defaultStartParams, ...settings.flatMap((s) => ['-c', s])],
})
await db.exec('CREATE EXTENSION postgis')
await db.exec('DELETE FROM spatial_ref_sys WHERE srid NOT IN (4326, 3857)')
// Copies of an empty database, for making others from.
await db.exec("UPDATE pg_database SET datistemplate = false WHERE datname LIKE 'template%'")
for (const name of ['template0', 'template1']) await db.exec(`DROP DATABASE ${name}`)
await db.exec('VACUUM FULL')
await save('database.bin', Buffer.from(await (await db.dumpDataDir('none')).arrayBuffer()))
await db.close()
