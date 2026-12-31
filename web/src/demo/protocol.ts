/** A request handed to the demo's server, and its answer. */
export type Ask = { method: string; url: string; headers: [string, string][]; body: ArrayBuffer }
export type Answer = { status: number; headers: [string, string][]; body: Uint8Array<ArrayBuffer> }

/** What the demo's past is made of: the server's clock set ago ms back, or the weather of the hikes so far. */
export type Order = { ago: number } | 'weather'
