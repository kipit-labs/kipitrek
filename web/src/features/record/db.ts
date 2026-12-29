import type { Fix, Segments } from './track'

/** A hike under way, as the browser keeps it. */
export type Recording = {
  /** When it started, epoch milliseconds: what tells it from another. */
  startedAt: number
  status: 'recording' | 'paused'
  plannedId: string | null
  segments: Segments
}

/** A row of `recordings`; the points are one row each in `points`, keyed by [startedAt, their rank]. */
type Row = Omit<Recording, 'segments'> & {
  /** The rank of each segment's first point. */
  starts: number[]
}

export const countPoints = (segments: Segments) => segments.reduce((n, s) => n + s.length, 0)

export function startsOf(segments: Segments): number[] {
  let n = 0
  return segments.map((s) => (n += s.length) - s.length)
}

export const split = (points: Fix[], starts: number[]): Segments => starts.map((s, i) => points.slice(s, starts[i + 1]))

/** Which of two recordings to go on with: the last one started, or of the same one, the copy that has the most. */
export function latest(a: Recording | null, b: Recording | null): Recording | null {
  if (!a || !b) return a ?? b
  if (a.startedAt === b.startedAt) return countPoints(b.segments) > countPoints(a.segments) ? b : a
  return b.startedAt > a.startedAt ? b : a
}

let connection: Promise<IDBDatabase> | null = null

function connect(): Promise<IDBDatabase> {
  connection ??= new Promise((resolve, reject) => {
    const req = indexedDB.open('recording', 1)
    req.onupgradeneeded = () => {
      req.result.createObjectStore('recordings', { keyPath: 'startedAt' })
      req.result.createObjectStore('points')
      req.result.createObjectStore('follow')
    }
    req.onsuccess = () => {
      // A later version of the app, in another tab, may need to change the tables.
      req.result.onversionchange = () => req.result.close()
      resolve(req.result)
    }
    req.onerror = () => reject(req.error)
  })
  return connection
}

/** Runs work in one transaction; done once the browser says it is on the disk, all of it or nothing. */
async function attempt<T>(mode: IDBTransactionMode, work: (tx: IDBTransaction) => () => T): Promise<T> {
  const db = await connect()
  return new Promise((resolve, reject) => {
    const tx = db.transaction(['recordings', 'points', 'follow'], mode, { durability: 'strict' })
    tx.onabort = () => reject(tx.error)
    const result = work(tx)
    tx.oncomplete = () => resolve(result())
  })
}

async function run<T>(mode: IDBTransactionMode, work: (tx: IDBTransaction) => () => T): Promise<T> {
  try {
    return await attempt(mode, work)
  } catch {
    // iOS drops the connection of an app left in the background: a new one works.
    void connection?.then((db) => db.close()).catch(() => {})
    connection = null
    return attempt(mode, work)
  }
}

const nothing = () => {}
const pointsOf = (startedAt: number) => IDBKeyRange.bound([startedAt], [startedAt, []])

/** The last recording started, and the planned hike picked for the next one. */
export function load(): Promise<{ recording: Recording | null; follow: string | null }> {
  return run('readonly', (tx) => {
    const follow: IDBRequest<string | undefined> = tx.objectStore('follow').get('planned')
    const last = tx.objectStore('recordings').openCursor(null, 'prev')
    let row: Row | undefined
    let points: IDBRequest<Fix[]> | undefined
    last.onsuccess = () => {
      row = last.result?.value
      if (row) points = tx.objectStore('points').getAll(pointsOf(row.startedAt))
    }
    return () => {
      const recording = row && points ? { ...row, segments: split(points.result, row.starts) } : null
      return { recording, follow: follow.result ?? null }
    }
  })
}

/** Adds points to a recording, the first of them at rank from, and keeps how it stands. */
export function append({ startedAt, status, plannedId, segments }: Recording, from: number, points: Fix[]): Promise<void> {
  return run('readwrite', (tx) => {
    const row: Row = { startedAt, status, plannedId, starts: startsOf(segments) }
    tx.objectStore('recordings').put(row)
    points.forEach((p, i) => tx.objectStore('points').put(p, [startedAt, from + i]))
    return nothing
  })
}

export function remove(startedAt: number): Promise<void> {
  return run('readwrite', (tx) => {
    const recordings = tx.objectStore('recordings')
    const points = tx.objectStore('points')
    recordings.delete(startedAt)
    // WebKit takes seconds to delete the points of a long hike one by one: all at once when no other hike has any.
    const left = recordings.count()
    left.onsuccess = () => void (left.result === 0 ? points.clear() : points.delete(pointsOf(startedAt)))
    return nothing
  })
}

export function setFollow(plannedId: string | null): Promise<void> {
  return run('readwrite', (tx) => {
    if (plannedId) tx.objectStore('follow').put(plannedId, 'planned')
    else tx.objectStore('follow').delete('planned')
    return nothing
  })
}
