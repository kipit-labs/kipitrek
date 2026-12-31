import { readFileSync } from "node:fs";
import path from "node:path";
import { demo } from "@kipit-labs/kipitidy/demo-vite";
import { defineConfig, mergeConfig, type Plugin } from "vite";

import app from "./vite.config.ts";

const licence = (name: string) => readFileSync(path.resolve(import.meta.dirname, "node_modules/@electric-sql", name, "LICENSE"), "utf8");
/** Published beside the database, as PostGIS's licence asks. The source is that of the packages' versions. */
const licences = `The demo of kipitrek (MIT, https://github.com/kipit-labs/kipitrek) runs PostgreSQL and PostGIS in the browser.

postgis-*.bin and database-*.bin hold PostGIS 3.7.0, compiled to WebAssembly: GNU General Public License, version 2 or later.
  Source: https://github.com/postgis/postgis/tree/1fdbb1cbb0e076816be06c401c5a5a2cf2c487f9
  Its build: https://github.com/electric-sql/postgres-pglite/tree/a5f2d6306bee8a585d2fc550925edde5437a7de2/pglite
  Changed here: PROJ's list of coordinate systems is cut down to the ones kipitrek uses, by
  https://github.com/kipit-labs/kipitrek/blob/main/web/scripts/demo-database.mjs
postgres-*.bin and files-*.bin are PGlite, PostgreSQL compiled to WebAssembly: Apache License 2.0 and PostgreSQL License.
  Source: https://github.com/electric-sql/pglite/tree/f3d59c345b25fdd2eb72ad9e802405a3d962d082
The hikes' paths and the summits: © OpenStreetMap contributors, Open Database License, https://www.openstreetmap.org/copyright

======== @electric-sql/pglite-postgis ========

${licence("pglite-postgis")}
======== @electric-sql/pglite ========

${licence("pglite")}`;

const database: Plugin = {
  name: "demo-database",
  generateBundle(_, bundle) {
    this.emitFile({ type: "asset", fileName: "licences.txt", source: licences });
    // What PGlite reads when it isn't given its files: never asked for, and large.
    for (const file of Object.keys(bundle)) if (/(pglite|initdb)-[^/]*\.(wasm|data)$/.test(file)) delete bundle[file];
  },
};

export default mergeConfig(
  app,
  defineConfig({
    worker: { format: "es" },
    plugins: [demo({ id: "kipitrek", icon: "/favicon.svg", light: { ink: "#0a0a0a", bar: "#2f8f6b" }, dark: { ink: "#fafafa", bar: "#4fbf95" } }), database],
  }),
);
