import { create } from 'zustand'

import { append, countPoints, latest, load, remove, setFollow, type Recording } from './db'
import { keepFix, type Fix, type Segments } from './track'

export type GpsError = 'unsupported' | 'denied' | 'unavailable'

export type RecordStatus = 'idle' | 'recording' | 'paused'

/** The latest position reported, kept or not. */
export type Here = { lat: number; lon: number; accuracyM: number }

type RecordState = {
  /** Whether what the browser keeps has been read; nothing starts before. */
  ready: boolean
  /** Another tab has the recording: this one goes on with it once that one is closed. */
  elsewhere: boolean
  /** The browser can't keep the recording, which goes on in this page only. */
  storageFailed: boolean
  status: RecordStatus
  segments: Segments
  startedAt: number | null
  /** The planned hike being followed, which the recording completes. */
  plannedId: string | null
  here: Here | null
  /** Why there is no position. */
  gpsError: GpsError | null
  /** Picks the planned hike to follow; only before a recording starts. */
  follow: (plannedId: string | null) => void
  start: () => void
  pause: () => void
  resume: () => void
  reset: () => void
  locate: (fix: Fix, accuracyM: number) => void
  setGpsError: (error: GpsError | null) => void
}

/** The hike being recorded. Each kept fix is added to IndexedDB, so a reload or a crash loses the last one at most. */
export const useRecord = create<RecordState>()((set, get) => ({
  ready: false,
  elsewhere: false,
  storageFailed: false,
  status: 'idle',
  segments: [],
  startedAt: null,
  plannedId: null,
  here: null,
  gpsError: null,
  follow: (plannedId) => {
    if (get().status !== 'idle') return
    set({ plannedId })
    keepFollow(plannedId)
  },
  start: () => {
    if (!get().ready) return
    // At once, whatever the browser's storage does.
    set({ status: 'recording', segments: [[]], startedAt: Date.now() })
    void claim()
  },
  pause: () => {
    set({ status: 'paused' })
    void save()
  },
  resume: () => {
    set((s) => ({ status: 'recording', segments: [...s.segments, []] }))
    void save()
  },
  reset: () => {
    set({ status: 'idle', segments: [], startedAt: null, plannedId: null })
    keepFollow(null)
    void save()
  },
  locate: (fix, accuracyM) => {
    set((s) => {
      const here = { lat: fix.lat, lon: fix.lon, accuracyM }
      if (s.status !== 'recording') return { here, gpsError: null }
      const segments = s.segments.length > 0 ? s.segments : [[]]
      const current = segments[segments.length - 1]
      if (!keepFix(current[current.length - 1], fix, accuracyM)) return { here, gpsError: null }
      return { here, gpsError: null, segments: [...segments.slice(0, -1), [...current, fix]] }
    })
    // Kept or not: what a failed save left behind is tried again.
    void save()
  },
  setGpsError: (gpsError) => set({ gpsError }),
}))

/** Points written at once: only a recording from before IndexedDB, or one whose saves failed, has more to write. */
const BATCH = 1000

/** Where recordings were kept whole before IndexedDB. */
const OLD_KEY = 'recording'

/** What IndexedDB has of the recording; its segments once it has them all. */
let stored: { startedAt: number; status: RecordStatus; points: number; segments: Segments | null } | null = null
/** The recording comes from localStorage, to clear once IndexedDB has it. */
let moving = false
/** Lets other tabs have the recording; null when this one doesn't have it, or hasn't read it yet: a fix may come before. */
let unlock: (() => void) | null = null
let claiming: Promise<void> | null = null
let saving = false

// Losing it to a reload only means picking the route again.
const keepFollow = (plannedId: string | null) => void setFollow(plannedId).catch(() => {})

/** Takes the recording for this tab, until what it gives is called; null when another has it and wait isn't set. */
function lock(wait: boolean): Promise<(() => void) | null> {
  return new Promise((resolve) => {
    const own = () => new Promise<void>((release) => resolve(release))
    // Only over HTTPS, as the GPS.
    if (!navigator.locks) return void own()
    navigator.locks.request('recording', { ifAvailable: !wait }, (l) => (l ? own() : resolve(null))).catch(own)
  })
}

const claim = () => (claiming ??= takeOver().finally(() => (claiming = null)))

/** Makes this tab the one that records, going on with the recording the browser has, if any. */
async function takeOver() {
  if (unlock) return save()
  const { setState: set, getState: get } = useRecord
  let release = await lock(false)
  if (!release) {
    set({ ready: false, elsewhere: true, status: 'idle', segments: [], startedAt: null })
    release = await lock(true)
  }

  let found: Recording | null = null
  let follow: string | null = null
  try {
    ;({ recording: found, follow } = await load())
  } catch {
    set({ storageFailed: true })
  }
  const old = readOld()
  const kept = latest(found, old)
  moving = old !== null && old.startedAt === kept?.startedAt
  if (kept) {
    const { startedAt, status, plannedId, segments } = kept
    stored = kept === found ? { startedAt, status, points: countPoints(segments), segments } : { startedAt, status, points: 0, segments: null }
    set({ startedAt, status, plannedId, segments })
  } else if (get().status === 'idle') {
    set((s) => ({ plannedId: s.plannedId ?? follow }))
  }
  set({ ready: true, elsewhere: false })
  unlock = release
  await save()
}

/** The recording of a version of the app that kept it in localStorage. */
function readOld(): Recording | null {
  try {
    const { status, segments, startedAt, plannedId } = JSON.parse(localStorage.getItem(OLD_KEY) ?? '{}').state ?? {}
    if (status !== 'recording' && status !== 'paused') return null
    return { status, segments, startedAt: startedAt ?? segments[0]?.[0]?.t ?? Date.now(), plannedId: plannedId ?? null }
  } catch {
    return null
  }
}

/** Brings IndexedDB up to the recording in memory, which goes on whatever happens here. */
async function save() {
  // Until this tab has the recording, takeOver saves once it does; during a save, its loop sees what changed.
  if (!unlock || saving) return
  saving = true
  try {
    while (!isStored()) {
      await saveNext()
      if (isStored()) useRecord.setState({ storageFailed: false })
    }
    if (moving) localStorage.removeItem(OLD_KEY)
    moving = false
    if (useRecord.getState().status === 'idle') {
      unlock()
      unlock = null
    }
  } catch {
    useRecord.setState({ storageFailed: true })
  } finally {
    saving = false
  }
}

function isStored() {
  const { startedAt, status, segments } = useRecord.getState()
  if (startedAt === null) return stored === null
  return stored?.startedAt === startedAt && stored.status === status && stored.segments === segments
}

async function saveNext() {
  const { startedAt, status, plannedId, segments } = useRecord.getState()
  if (stored && stored.startedAt !== startedAt) {
    await remove(stored.startedAt)
    stored = null
    return
  }
  if (startedAt === null || status === 'idle') return
  const from = stored?.points ?? 0
  const all = segments.flat()
  const points = all.slice(from, from + BATCH)
  await append({ startedAt, status, plannedId, segments }, from, points)
  const end = from + points.length
  stored = { startedAt, status, points: end, segments: end === all.length ? segments : null }
}

void claim()
